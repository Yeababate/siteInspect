(() => {
  'use strict';

  const TOAST_DURATION_MS = 3500;
  const MAX_TOASTS = 4;
  const DRAFT_PREFIX = 'siteinspect_draft:';
  const SNAPSHOT_PREFIX = 'siteinspect_snapshot:';
  const OUTBOX_PREFIX = 'siteinspect_outbox:';
  const MEDIA_DB_NAME = 'siteinspect_offline';
  const MEDIA_DB_VERSION = 1;
  const MEDIA_STORE_NAME = 'media';
  const OFFLINE_ERROR_MSG =
    'You are offline — your draft is saved locally on this device. Reconnect and tap Save again to sync.';
  const NETWORK_BANNER_MSG =
    'Offline — drafts are saved locally; reconnect to sync changes';

  let networkBannerInitialized = false;

  function getCSRFToken() {
    if (typeof document === 'undefined') return '';
    const meta = document.querySelector('meta[name="csrf-token"]');
    return meta ? meta.getAttribute('content') || '' : '';
  }

  function showToast(message, tone) {
    if (typeof document === 'undefined' || !message) return;
    const toastRegion = document.getElementById('toast-region');
    if (!toastRegion) return;

    const safeTone = tone === 'success' || tone === 'error' ? tone : 'info';

    while (toastRegion.children.length >= MAX_TOASTS) {
      toastRegion.firstElementChild.remove();
    }

    const toast = document.createElement('div');
    toast.className = 'toast toast-' + safeTone;
    toast.setAttribute('role', safeTone === 'error' ? 'alert' : 'status');
    toast.textContent = String(message);
    toastRegion.appendChild(toast);

    window.setTimeout(() => {
      if (toast.parentNode) {
        toast.remove();
      }
    }, TOAST_DURATION_MS);
  }

  function formatRef(id) {
    return '#' + String(id).padStart(3, '0');
  }

  function formatBytes(bytes) {
    const n = Number(bytes) || 0;
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / (1024 * 1024)).toFixed(1) + ' MB';
  }

  function escapeText(value) {
    if (value === null || value === undefined) return '';
    return String(value)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function createAbortError() {
    if (typeof DOMException === 'function') {
      return new DOMException('The operation was aborted.', 'AbortError');
    }
    const err = new Error('The operation was aborted.');
    err.name = 'AbortError';
    return err;
  }

  function createOfflineError(cause) {
    const err = new Error(OFFLINE_ERROR_MSG);
    err.isNetworkError = true;
    if (cause !== undefined) {
      err.cause = cause;
    }
    return err;
  }

  function extractErrorMessage(payload, status, fallbackVerb) {
    if (payload && payload.error && typeof payload.error.message === 'string' && payload.error.message) {
      return payload.error.message;
    }
    if (payload && typeof payload.message === 'string' && payload.message) {
      return payload.message;
    }
    return (fallbackVerb || 'Request') + ' failed (' + status + '). Please try again.';
  }

  function buildAPIError(payload, status, fallbackVerb) {
    const err = new Error(extractErrorMessage(payload, status, fallbackVerb));
    err.status = status;
    err.code = payload && payload.error && payload.error.code ? payload.error.code : 'unknown_error';
    if (payload) {
      err.payload = payload;
    }
    return err;
  }

  function isNetworkError(err) {
    if (err && err.name === 'AbortError') {
      return false;
    }
    if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      return true;
    }
    if (!err) return false;
    if (err.isNetworkError) return true;
    if (err.status) return false;
    if (err.name === 'TypeError') return true;
    const msg = String(err.message || '').toLowerCase();
    return (
      msg.includes('failed to fetch') ||
      msg.includes('networkerror') ||
      msg.includes('load failed') ||
      msg.includes('network request failed')
    );
  }

  async function apiFetch(url, options) {
    const opts = options || {};
    const method = (opts.method || 'GET').toUpperCase();
    const isFormData = typeof FormData !== 'undefined' && opts.body instanceof FormData;
    const headers = Object.assign({ Accept: 'application/json' }, opts.headers || {});
    const csrfToken = getCSRFToken();

    if (method === 'POST' || method === 'PATCH' || method === 'PUT') {
      if (!isFormData && !headers['Content-Type']) {
        headers['Content-Type'] = 'application/json';
      }
      if (csrfToken && !headers['X-CSRF-Token']) {
        headers['X-CSRF-Token'] = csrfToken;
      }
    } else if (method === 'DELETE') {
      if (csrfToken && !headers['X-CSRF-Token']) {
        headers['X-CSRF-Token'] = csrfToken;
      }
    }

    const fetchOpts = {
      method,
      headers,
      credentials: 'same-origin',
      signal: opts.signal,
    };

    if (opts.body !== undefined) {
      fetchOpts.body = isFormData ? opts.body : JSON.stringify(opts.body);
    }

    if (opts.signal && opts.signal.aborted) {
      throw createAbortError();
    }

    if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      throw createOfflineError();
    }

    let response;
    try {
      response = await fetch(url, fetchOpts);
    } catch (fetchErr) {
      if (fetchErr && fetchErr.name === 'AbortError') {
        throw fetchErr;
      }
      throw createOfflineError(fetchErr);
    }

    if (response.status === 204) {
      return null;
    }

    let payload = null;
    try {
      payload = await response.json();
    } catch (_) {
      payload = null;
    }

    if (!response.ok) {
      throw buildAPIError(payload, response.status, 'Request');
    }

    return payload;
  }

  function uploadWithProgress(url, formData, options) {
    const opts = options || {};
    const onProgress = typeof opts.onProgress === 'function' ? opts.onProgress : null;
    const signal = opts.signal || null;

    if (signal && signal.aborted) {
      return Promise.reject(createAbortError());
    }

    if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      return Promise.reject(createOfflineError());
    }

    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      let settled = false;

      const cleanup = () => {
        if (signal) {
          signal.removeEventListener('abort', onAbort);
        }
      };

      const fail = (err) => {
        if (settled) return;
        settled = true;
        cleanup();
        reject(err);
      };

      const succeed = (data) => {
        if (settled) return;
        settled = true;
        cleanup();
        resolve(data);
      };

      const onAbort = () => {
        xhr.abort();
        fail(createAbortError());
      };

      if (signal) {
        signal.addEventListener('abort', onAbort, { once: true });
      }

      xhr.open('POST', url, true);
      // XHR withCredentials=false matches fetch credentials:'same-origin'.
      xhr.withCredentials = false;
      xhr.setRequestHeader('Accept', 'application/json');

      const csrfToken = getCSRFToken();
      if (csrfToken) {
        xhr.setRequestHeader('X-CSRF-Token', csrfToken);
      }

      if (onProgress && xhr.upload) {
        xhr.upload.addEventListener('progress', (event) => {
          const loaded = typeof event.loaded === 'number' ? event.loaded : 0;
          const total = event.lengthComputable && event.total > 0 ? event.total : 0;
          const percent = total > 0 ? Math.min(100, Math.max(0, Math.round((loaded / total) * 100))) : 0;
          onProgress({
            percent,
            loaded,
            total,
            lengthComputable: Boolean(event.lengthComputable),
          });
        });
      }

      xhr.addEventListener('load', () => {
        if (xhr.status === 204) {
          succeed(null);
          return;
        }

        let payload = null;
        if (xhr.responseText) {
          try {
            payload = JSON.parse(xhr.responseText);
          } catch (_) {
            payload = null;
          }
        }

        if (xhr.status >= 200 && xhr.status < 300) {
          succeed(payload);
          return;
        }

        fail(buildAPIError(payload, xhr.status, 'Upload'));
      });

      xhr.addEventListener('error', () => {
        fail(createOfflineError());
      });

      xhr.addEventListener('timeout', () => {
        fail(createOfflineError());
      });

      xhr.addEventListener('abort', () => {
        fail(createAbortError());
      });

      try {
        xhr.send(formData);
      } catch (sendErr) {
        fail(createOfflineError(sendErr));
      }
    });
  }

  const draftStore = {
    save(key, data) {
      if (!key || typeof window === 'undefined') return false;
      try {
        window.localStorage.setItem(DRAFT_PREFIX + key, JSON.stringify(data));
        return true;
      } catch (_) {
        return false;
      }
    },

    load(key) {
      if (!key || typeof window === 'undefined') return null;
      try {
        const raw = window.localStorage.getItem(DRAFT_PREFIX + key);
        if (raw === null) return null;
        return JSON.parse(raw);
      } catch (_) {
        return null;
      }
    },

    clear(key) {
      if (!key || typeof window === 'undefined') return false;
      try {
        window.localStorage.removeItem(DRAFT_PREFIX + key);
        return true;
      } catch (_) {
        return false;
      }
    },
  };

  function removeKeysByPrefix(prefixes) {
    if (typeof window === 'undefined' || !window.localStorage) return false;
    try {
      const keysToRemove = [];
      for (let i = 0; i < window.localStorage.length; i++) {
        const k = window.localStorage.key(i);
        if (k && prefixes.some((prefix) => k.startsWith(prefix))) {
          keysToRemove.push(k);
        }
      }
      for (let i = 0; i < keysToRemove.length; i++) {
        window.localStorage.removeItem(keysToRemove[i]);
      }
      return true;
    } catch (_) {
      return false;
    }
  }

  const snapshotStore = {
    save(key, data) {
      if (!key || typeof window === 'undefined') return false;
      try {
        window.localStorage.setItem(
          SNAPSHOT_PREFIX + key,
          JSON.stringify({ savedAt: Date.now(), data })
        );
        return true;
      } catch (_) {
        return false;
      }
    },

    load(key) {
      if (!key || typeof window === 'undefined') return null;
      try {
        const raw = window.localStorage.getItem(SNAPSHOT_PREFIX + key);
        if (raw === null) return null;
        const parsed = JSON.parse(raw);
        if (!parsed || typeof parsed !== 'object' || !('data' in parsed)) {
          return null;
        }
        return {
          savedAt: Number(parsed.savedAt) || 0,
          data: parsed.data,
        };
      } catch (_) {
        return null;
      }
    },

    clear(key) {
      if (!key || typeof window === 'undefined') return false;
      try {
        window.localStorage.removeItem(SNAPSHOT_PREFIX + key);
        return true;
      } catch (_) {
        return false;
      }
    },

    clearAll() {
      return removeKeysByPrefix([SNAPSHOT_PREFIX]);
    },
  };

  function generateOutboxId() {
    return Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 7);
  }

  function generateClientRequestId() {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
      try {
        return crypto.randomUUID();
      } catch (_) {
        // Fall through to timestamp + random hex fallback.
      }
    }
    return (
      Date.now().toString(16) +
      '-' +
      Math.floor(Math.random() * 0xffffffff)
        .toString(16)
        .padStart(8, '0') +
      '-' +
      Math.floor(Math.random() * 0xffffffff)
        .toString(16)
        .padStart(8, '0')
    );
  }

  const outbox = {
    list(scope) {
      if (!scope || typeof window === 'undefined') return [];
      try {
        const raw = window.localStorage.getItem(OUTBOX_PREFIX + scope);
        if (raw === null) return [];
        const parsed = JSON.parse(raw);
        return Array.isArray(parsed) ? parsed : [];
      } catch (_) {
        return [];
      }
    },

    add(scope, item) {
      if (!scope || !item || typeof item !== 'object' || typeof window === 'undefined') {
        return null;
      }
      try {
        const items = outbox.list(scope);
        const entry = Object.assign({}, item);
        if (!entry.id) {
          entry.id = generateOutboxId();
        }
        if (entry.createdAt === undefined || entry.createdAt === null) {
          entry.createdAt = Date.now();
        }
        if (!entry.clientRequestId) {
          entry.clientRequestId = generateClientRequestId();
        }
        items.push(entry);
        window.localStorage.setItem(OUTBOX_PREFIX + scope, JSON.stringify(items));
        return entry;
      } catch (_) {
        return null;
      }
    },

    update(scope, id, patch) {
      if (!scope || !id || !patch || typeof patch !== 'object' || typeof window === 'undefined') {
        return null;
      }
      try {
        const items = outbox.list(scope);
        const index = items.findIndex((entry) => entry && entry.id === id);
        if (index === -1) {
          return null;
        }
        const updated = Object.assign({}, items[index], patch);
        items[index] = updated;
        window.localStorage.setItem(OUTBOX_PREFIX + scope, JSON.stringify(items));
        return updated;
      } catch (_) {
        return null;
      }
    },

    remove(scope, id) {
      if (!scope || typeof window === 'undefined') return [];
      try {
        const items = outbox.list(scope);
        const next = items.filter((entry) => entry && entry.id !== id);
        if (next.length === 0) {
          window.localStorage.removeItem(OUTBOX_PREFIX + scope);
        } else {
          window.localStorage.setItem(OUTBOX_PREFIX + scope, JSON.stringify(next));
        }
        return next;
      } catch (_) {
        return [];
      }
    },

    clear(scope) {
      if (!scope || typeof window === 'undefined') return false;
      try {
        window.localStorage.removeItem(OUTBOX_PREFIX + scope);
        return true;
      } catch (_) {
        return false;
      }
    },

    clearAll() {
      return removeKeysByPrefix([OUTBOX_PREFIX]);
    },

    count(scope) {
      return outbox.list(scope).length;
    },
  };

  function getIndexedDB() {
    if (typeof window !== 'undefined' && window.indexedDB) {
      return window.indexedDB;
    }
    if (typeof indexedDB !== 'undefined' && indexedDB) {
      return indexedDB;
    }
    return null;
  }

  function openMediaDB() {
    return new Promise((resolve, reject) => {
      const idb = getIndexedDB();
      if (!idb) {
        reject(new Error('IndexedDB unavailable'));
        return;
      }
      let request;
      try {
        request = idb.open(MEDIA_DB_NAME, MEDIA_DB_VERSION);
      } catch (err) {
        reject(err);
        return;
      }
      request.onupgradeneeded = (event) => {
        const db = event && event.target ? event.target.result : request.result;
        if (db && !db.objectStoreNames.contains(MEDIA_STORE_NAME)) {
          db.createObjectStore(MEDIA_STORE_NAME, { keyPath: 'id' });
        }
      };
      request.onsuccess = () => resolve(request.result);
      request.onerror = () => reject(request.error || new Error('IndexedDB open failed'));
      request.onblocked = () => reject(new Error('IndexedDB blocked'));
    });
  }

  function runMediaTransaction(mode, executor) {
    return openMediaDB().then(
      (db) =>
        new Promise((resolve, reject) => {
          let settled = false;
          const finish = (fn, value) => {
            if (settled) return;
            settled = true;
            try {
              if (db && typeof db.close === 'function') {
                db.close();
              }
            } catch (_) {
              // Ignore close errors.
            }
            fn(value);
          };

          let tx;
          try {
            tx = db.transaction(MEDIA_STORE_NAME, mode);
          } catch (err) {
            finish(reject, err);
            return;
          }

          let resultValue;
          let hasResult = false;
          tx.oncomplete = () => finish(resolve, hasResult ? resultValue : true);
          tx.onerror = () => finish(reject, tx.error || new Error('IndexedDB transaction failed'));
          tx.onabort = () => finish(reject, tx.error || new Error('IndexedDB transaction aborted'));

          try {
            const store = tx.objectStore(MEDIA_STORE_NAME);
            const request = executor(store);
            if (request) {
              request.onsuccess = () => {
                resultValue = request.result;
                hasResult = true;
              };
              request.onerror = () => finish(reject, request.error || new Error('IndexedDB request failed'));
            }
          } catch (err) {
            finish(reject, err);
          }
        })
    );
  }

  const mediaStore = {
    async save(id, record) {
      if (!id || !record || typeof record !== 'object') {
        return false;
      }
      try {
        await runMediaTransaction('readwrite', (store) =>
          store.put({
            id,
            name: record.name || '',
            type: record.type || '',
            blob: record.blob !== undefined ? record.blob : null,
            savedAt: Date.now(),
          })
        );
        return true;
      } catch (_) {
        return false;
      }
    },

    async load(id) {
      if (!id) {
        return null;
      }
      try {
        const result = await runMediaTransaction('readonly', (store) => store.get(id));
        return result || null;
      } catch (_) {
        return null;
      }
    },

    async remove(id) {
      if (!id) {
        return false;
      }
      try {
        await runMediaTransaction('readwrite', (store) => store.delete(id));
        return true;
      } catch (_) {
        return false;
      }
    },

    async clearAll() {
      try {
        await runMediaTransaction('readwrite', (store) => store.clear());
        return true;
      } catch (_) {
        return false;
      }
    },
  };

  function clearDeviceData() {
    const cleared = removeKeysByPrefix([SNAPSHOT_PREFIX, OUTBOX_PREFIX, DRAFT_PREFIX]);
    try {
      Promise.resolve(mediaStore.clearAll()).catch(() => {});
    } catch (_) {
      // Ignore best-effort mediaStore cleanup errors.
    }
    return cleared;
  }

  function formatShortTime(ts) {
    const n = Number(ts);
    if (!Number.isFinite(n)) return '';
    const date = new Date(n);
    if (Number.isNaN(date.getTime())) return '';
    try {
      return date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    } catch (_) {
      return (
        String(date.getHours()).padStart(2, '0') +
        ':' +
        String(date.getMinutes()).padStart(2, '0')
      );
    }
  }

  function ensureNetworkBannerElement() {
    if (typeof document === 'undefined') return null;
    let banner = document.getElementById('network-status-banner');
    if (banner) return banner;

    const appMain = document.querySelector('.app-main');
    if (!appMain) return null;

    banner = document.createElement('div');
    banner.id = 'network-status-banner';
    banner.className = 'status-banner is-error';
    banner.setAttribute('role', 'status');
    banner.setAttribute('aria-live', 'polite');
    banner.hidden = true;

    const topbar = appMain.querySelector('.app-topbar');
    if (topbar && topbar.parentNode === appMain) {
      topbar.insertAdjacentElement('afterend', banner);
    } else {
      appMain.prepend(banner);
    }
    return banner;
  }

  function initNetworkBanner() {
    if (typeof window === 'undefined' || typeof document === 'undefined') {
      return null;
    }

    const banner = ensureNetworkBannerElement();
    let wasOffline = typeof navigator !== 'undefined' && navigator.onLine === false;

    const renderBanner = (offline) => {
      if (!banner) return;
      if (offline) {
        banner.textContent = NETWORK_BANNER_MSG;
        banner.hidden = false;
        banner.classList.remove('is-hidden');
      } else {
        banner.hidden = true;
        banner.classList.add('is-hidden');
        banner.textContent = '';
      }
    };

    renderBanner(wasOffline);

    if (!networkBannerInitialized) {
      networkBannerInitialized = true;

      window.addEventListener('offline', () => {
        wasOffline = true;
        const el = ensureNetworkBannerElement();
        if (el) {
          el.textContent = NETWORK_BANNER_MSG;
          el.hidden = false;
          el.classList.remove('is-hidden');
        }
      });

      window.addEventListener('online', () => {
        const el = ensureNetworkBannerElement();
        if (el) {
          el.hidden = true;
          el.classList.add('is-hidden');
          el.textContent = '';
        }
        if (wasOffline) {
          wasOffline = false;
          showToast('Back online', 'success');
        }
      });
    }

    return banner;
  }

  window.SiteInspect = {
    OFFLINE_ERROR_MSG,
    getCSRFToken,
    showToast,
    formatRef,
    formatBytes,
    escapeText,
    formatShortTime,
    isNetworkError,
    apiFetch,
    uploadWithProgress,
    draftStore,
    snapshotStore,
    outbox,
    mediaStore,
    generateClientRequestId,
    clearDeviceData,
    initNetworkBanner,
  };
})();
