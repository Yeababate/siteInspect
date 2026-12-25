import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ROOT_DIR = path.resolve(__dirname, '..');
const COMMON_JS_PATH = path.join(ROOT_DIR, 'static/js/common.js');
const APP_JS_PATH = path.join(ROOT_DIR, 'static/js/app.js');
const FLOOR_PLANS_JS_PATH = path.join(ROOT_DIR, 'static/js/floor_plans.js');
const SW_JS_PATH = path.join(ROOT_DIR, 'static/sw.js');

const commonSource = fs.readFileSync(COMMON_JS_PATH, 'utf8');
const appSource = fs.readFileSync(APP_JS_PATH, 'utf8');
const floorPlansSource = fs.readFileSync(FLOOR_PLANS_JS_PATH, 'utf8');
const swSource = fs.readFileSync(SW_JS_PATH, 'utf8');

function createMockLocalStorage(options = {}) {
  const store = new Map();
  let quotaError = Boolean(options.quotaError);

  const api = {
    get length() {
      return store.size;
    },
    key(index) {
      const keys = Array.from(store.keys());
      return index >= 0 && index < keys.length ? keys[index] : null;
    },
    getItem(key) {
      return store.has(key) ? store.get(key) : null;
    },
    setItem(key, value) {
      if (quotaError) {
        const err = new Error('QuotaExceededError');
        err.name = 'QuotaExceededError';
        throw err;
      }
      store.set(String(key), String(value));
    },
    removeItem(key) {
      store.delete(String(key));
    },
    clear() {
      store.clear();
    },
  };

  return {
    storage: api,
    store,
    setQuotaError(enabled) {
      quotaError = Boolean(enabled);
    },
  };
}

function createMockIndexedDB(options = {}) {
  const databases = new Map();
  let failTransactions = Boolean(options.failTransactions);

  function scheduleMicrotask(fn) {
    Promise.resolve().then(fn);
  }

  const indexedDB = {
    open(name, version) {
      const request = {
        result: null,
        error: null,
        onupgradeneeded: null,
        onsuccess: null,
        onerror: null,
        onblocked: null,
      };

      scheduleMicrotask(() => {
        if (options.failOpen) {
          request.error = new Error('IDB open failed');
          if (typeof request.onerror === 'function') {
            request.onerror({ target: request });
          }
          return;
        }

        let dbState = databases.get(name);
        const isUpgrade = !dbState || dbState.version < version;
        if (!dbState) {
          dbState = { name, version, stores: new Map() };
          databases.set(name, dbState);
        } else if (isUpgrade) {
          dbState.version = version;
        }

        const db = {
          name,
          version: dbState.version,
          objectStoreNames: {
            contains(storeName) {
              return dbState.stores.has(storeName);
            },
          },
          createObjectStore(storeName, opts = {}) {
            const storeState = {
              keyPath: opts.keyPath || 'id',
              records: new Map(),
            };
            dbState.stores.set(storeName, storeState);
            return storeState;
          },
          close() {},
          transaction(storeName) {
            if (!dbState.stores.has(storeName)) {
              throw new Error(`Object store not found: ${storeName}`);
            }
            const storeState = dbState.stores.get(storeName);
            const tx = {
              error: null,
              oncomplete: null,
              onerror: null,
              onabort: null,
              objectStore() {
                return {
                  put(value) {
                    const req = { result: undefined, error: null, onsuccess: null, onerror: null };
                    scheduleMicrotask(() => {
                      if (failTransactions) {
                        const err = new Error('IDB write failed');
                        req.error = err;
                        tx.error = err;
                        if (typeof req.onerror === 'function') req.onerror({ target: req });
                        if (typeof tx.onerror === 'function') tx.onerror({ target: tx });
                        return;
                      }
                      const key = value[storeState.keyPath];
                      storeState.records.set(key, value);
                      req.result = key;
                      if (typeof req.onsuccess === 'function') req.onsuccess({ target: req });
                      if (typeof tx.oncomplete === 'function') tx.oncomplete({ target: tx });
                    });
                    return req;
                  },
                  get(key) {
                    const req = { result: undefined, error: null, onsuccess: null, onerror: null };
                    scheduleMicrotask(() => {
                      if (failTransactions) {
                        const err = new Error('IDB read failed');
                        req.error = err;
                        tx.error = err;
                        if (typeof req.onerror === 'function') req.onerror({ target: req });
                        if (typeof tx.onerror === 'function') tx.onerror({ target: tx });
                        return;
                      }
                      req.result = storeState.records.get(key);
                      if (typeof req.onsuccess === 'function') req.onsuccess({ target: req });
                      if (typeof tx.oncomplete === 'function') tx.oncomplete({ target: tx });
                    });
                    return req;
                  },
                  delete(key) {
                    const req = { result: undefined, error: null, onsuccess: null, onerror: null };
                    scheduleMicrotask(() => {
                      if (failTransactions) {
                        const err = new Error('IDB delete failed');
                        req.error = err;
                        tx.error = err;
                        if (typeof req.onerror === 'function') req.onerror({ target: req });
                        if (typeof tx.onerror === 'function') tx.onerror({ target: tx });
                        return;
                      }
                      storeState.records.delete(key);
                      if (typeof req.onsuccess === 'function') req.onsuccess({ target: req });
                      if (typeof tx.oncomplete === 'function') tx.oncomplete({ target: tx });
                    });
                    return req;
                  },
                  clear() {
                    const req = { result: undefined, error: null, onsuccess: null, onerror: null };
                    scheduleMicrotask(() => {
                      if (failTransactions) {
                        const err = new Error('IDB clear failed');
                        req.error = err;
                        tx.error = err;
                        if (typeof req.onerror === 'function') req.onerror({ target: req });
                        if (typeof tx.onerror === 'function') tx.onerror({ target: tx });
                        return;
                      }
                      storeState.records.clear();
                      if (typeof req.onsuccess === 'function') req.onsuccess({ target: req });
                      if (typeof tx.oncomplete === 'function') tx.oncomplete({ target: tx });
                    });
                    return req;
                  },
                };
              },
            };
            return tx;
          },
        };

        request.result = db;
        if (isUpgrade && typeof request.onupgradeneeded === 'function') {
          request.onupgradeneeded({ target: request });
        }
        if (typeof request.onsuccess === 'function') {
          request.onsuccess({ target: request });
        }
      });

      return request;
    },
  };

  return {
    indexedDB,
    databases,
    setFailTransactions(enabled) {
      failTransactions = Boolean(enabled);
    },
  };
}

function loadCommon(options = {}) {
  const local = createMockLocalStorage({ quotaError: options.quotaError });
  const idbMock = options.withIndexedDB === false ? null : createMockIndexedDB(options.indexedDBOptions);
  const fetchCalls = [];

  const navigatorMock = {
    onLine: options.onLine !== undefined ? options.onLine : true,
  };

  const documentMock = {
    querySelector(selector) {
      if (selector === 'meta[name="csrf-token"]' && options.csrfToken !== null) {
        const token = options.csrfToken !== undefined ? options.csrfToken : 'csrf-test-token';
        return {
          getAttribute(name) {
            return name === 'content' ? token : null;
          },
        };
      }
      return null;
    },
    getElementById() {
      return null;
    },
  };

  const fetchMock = async (url, init) => {
    fetchCalls.push({ url, init });
    if (typeof options.fetchImpl === 'function') {
      return options.fetchImpl(url, init);
    }
    return {
      ok: true,
      status: 200,
      async json() {
        return { ok: true };
      },
    };
  };

  const windowObj = {
    localStorage: local.storage,
    setTimeout,
    addEventListener() {},
  };
  if (idbMock) {
    windowObj.indexedDB = idbMock.indexedDB;
  }

  const sandbox = {
    window: windowObj,
    document: documentMock,
    navigator: navigatorMock,
    fetch: fetchMock,
    DOMException,
    FormData: options.FormData || class FakeFormData {},
    crypto: options.crypto !== undefined ? options.crypto : { randomUUID: () => '11111111-2222-4333-8444-555555555555' },
    indexedDB: idbMock ? idbMock.indexedDB : undefined,
    Date,
    Math,
    JSON,
    Promise,
    Error,
    Number,
    String,
    Array,
    Object,
  };
  sandbox.window.window = sandbox.window;

  vm.runInNewContext(commonSource, sandbox, { filename: COMMON_JS_PATH });

  return {
    SiteInspect: sandbox.window.SiteInspect,
    local,
    idbMock,
    fetchCalls,
    navigatorMock,
  };
}

function loadServiceWorker(options = {}) {
  const origin = options.origin || 'https://siteinspect.test';
  const cacheStorageMap = new Map(options.initialCaches || []);
  const cachePutCalls = [];
  const fetchCalls = [];
  const listeners = new Map();
  let skipWaitingCalled = false;
  let clientsClaimCalled = false;

  class MockResponse {
    constructor(body = '', init = {}) {
      this._body = String(body);
      this.status = init.status !== undefined ? init.status : 200;
      this.statusText = init.statusText || 'OK';
      this.headers = init.headers || {};
    }
    clone() {
      return new MockResponse(this._body, {
        status: this.status,
        statusText: this.statusText,
        headers: Object.assign({}, this.headers),
      });
    }
    async text() {
      return this._body;
    }
  }

  function makeCacheWrapper(cacheName) {
    if (!cacheStorageMap.has(cacheName)) {
      cacheStorageMap.set(cacheName, new Map());
    }
    const entries = cacheStorageMap.get(cacheName);
    return {
      async addAll(urls) {
        for (const u of urls) {
          const fullUrl = new URL(u, origin).href;
          entries.set(fullUrl, new MockResponse(`cached:${u}`, { status: 200 }));
        }
      },
      async put(req, res) {
        const reqUrl = typeof req === 'string' ? new URL(req, origin).href : new URL(req.url, origin).href;
        cachePutCalls.push({ cacheName, url: reqUrl });
        entries.set(reqUrl, res);
      },
      async match(req) {
        const reqUrl = typeof req === 'string' ? new URL(req, origin).href : new URL(req.url, origin).href;
        return entries.get(reqUrl) || undefined;
      },
    };
  }

  const caches = {
    async open(name) {
      return makeCacheWrapper(name);
    },
    async keys() {
      return Array.from(cacheStorageMap.keys());
    },
    async delete(name) {
      return cacheStorageMap.delete(name);
    },
    async match(req) {
      const reqUrl = typeof req === 'string' ? new URL(req, origin).href : new URL(req.url, origin).href;
      for (const entries of cacheStorageMap.values()) {
        if (entries.has(reqUrl)) {
          return entries.get(reqUrl);
        }
      }
      return undefined;
    },
  };

  const fetchMock = async (req) => {
    const reqUrl = typeof req === 'string' ? req : req.url;
    fetchCalls.push(reqUrl);
    if (typeof options.fetchImpl === 'function') {
      return options.fetchImpl(req);
    }
    return new MockResponse(`network:${reqUrl}`, { status: 200 });
  };

  const selfMock = {
    location: { origin },
    addEventListener(type, fn) {
      listeners.set(type, fn);
    },
    async skipWaiting() {
      skipWaitingCalled = true;
    },
    clients: {
      async claim() {
        clientsClaimCalled = true;
      },
    },
  };

  const sandbox = {
    self: selfMock,
    caches,
    fetch: fetchMock,
    Response: MockResponse,
    URL,
    Promise,
  };

  vm.runInNewContext(swSource, sandbox, { filename: SW_JS_PATH });

  async function dispatchLifecycle(type) {
    const fn = listeners.get(type);
    assert.ok(fn, `expected ${type} listener to be registered`);
    let waited = Promise.resolve();
    fn({
      waitUntil(promise) {
        waited = promise;
      },
    });
    await waited;
  }

  async function dispatchFetch(request) {
    const fn = listeners.get('fetch');
    assert.ok(fn, 'expected fetch listener to be registered');
    let responded = false;
    let responsePromise = null;
    fn({
      request,
      respondWith(promise) {
        responded = true;
        responsePromise = Promise.resolve(promise);
      },
    });
    const response = responded ? await responsePromise : undefined;
    // Allow unawaited cache.put microtasks to flush.
    await new Promise((resolve) => setTimeout(resolve, 0));
    return { responded, response };
  }

  return {
    MockResponse,
    cacheStorageMap,
    cachePutCalls,
    fetchCalls,
    dispatchLifecycle,
    dispatchFetch,
    get skipWaitingCalled() {
      return skipWaitingCalled;
    },
    get clientsClaimCalled() {
      return clientsClaimCalled;
    },
  };
}

test('common.js draftStore save/load/clear and quota failure', () => {
  const { SiteInspect, local } = loadCommon();
  const { draftStore } = SiteInspect;

  assert.equal(draftStore.save('defect:new', { title: 'Crack', priority: 'High' }), true);
  assert.deepEqual(draftStore.load('defect:new'), { title: 'Crack', priority: 'High' });
  assert.equal(draftStore.clear('defect:new'), true);
  assert.equal(draftStore.load('defect:new'), null);

  local.setQuotaError(true);
  assert.equal(draftStore.save('defect:new', { title: 'Overflow' }), false);
});

test('common.js snapshotStore save/load/clearAll', () => {
  const { SiteInspect, local } = loadCommon();
  const { snapshotStore } = SiteInspect;

  local.storage.setItem('unrelated_key', 'keep-me');
  assert.equal(snapshotStore.save('defects:p1', [{ id: 1 }]), true);
  assert.equal(snapshotStore.save('defects:p2', [{ id: 2 }]), true);

  const snap = snapshotStore.load('defects:p1');
  assert.ok(snap);
  assert.equal(typeof snap.savedAt, 'number');
  assert.deepEqual(snap.data, [{ id: 1 }]);

  assert.equal(snapshotStore.clearAll(), true);
  assert.equal(snapshotStore.load('defects:p1'), null);
  assert.equal(snapshotStore.load('defects:p2'), null);
  assert.equal(local.storage.getItem('unrelated_key'), 'keep-me');
});

test('common.js outbox add/update/remove/clear and quota failure', () => {
  const { SiteInspect, local } = loadCommon();
  const { outbox } = SiteInspect;

  const added = outbox.add('project:1', {
    type: 'create_defect',
    payload: { title: 'Leaking pipe' },
  });
  assert.ok(added);
  assert.ok(typeof added.id === 'string' && added.id.length > 0);
  assert.equal(typeof added.createdAt, 'number');
  assert.equal(added.clientRequestId, '11111111-2222-4333-8444-555555555555');
  assert.equal(outbox.count('project:1'), 1);

  const updated = outbox.update('project:1', added.id, { status: 'syncing', attempts: 1 });
  assert.ok(updated);
  assert.equal(updated.id, added.id);
  assert.equal(updated.clientRequestId, added.clientRequestId);
  assert.equal(updated.status, 'syncing');
  assert.equal(updated.attempts, 1);
  assert.deepEqual(
    JSON.parse(JSON.stringify(outbox.list('project:1')[0])),
    JSON.parse(JSON.stringify(updated))
  );

  assert.equal(outbox.update('project:1', 'missing-id', { status: 'failed' }), null);

  local.setQuotaError(true);
  assert.equal(outbox.add('project:1', { type: 'create_note' }), null);
  assert.equal(outbox.update('project:1', added.id, { status: 'failed' }), null);
  local.setQuotaError(false);

  const remaining = outbox.remove('project:1', added.id);
  assert.deepEqual(remaining, []);
  assert.equal(outbox.count('project:1'), 0);

  outbox.add('project:1', { type: 'create_note', body: 'test' });
  assert.equal(outbox.clear('project:1'), true);
  assert.equal(outbox.count('project:1'), 0);

  // Fallback clientRequestId when crypto.randomUUID is unavailable.
  const noCrypto = loadCommon({ crypto: {} });
  const fallbackItem = noCrypto.SiteInspect.outbox.add('project:1', { type: 'create_note' });
  assert.ok(fallbackItem);
  assert.match(fallbackItem.clientRequestId, /^[0-9a-f]+-[0-9a-f]{8}-[0-9a-f]{8}$/);
});

test('common.js mediaStore and clearDeviceData cleanup', async () => {
  const { SiteInspect, local } = loadCommon();
  const { mediaStore, draftStore, snapshotStore, outbox, clearDeviceData } = SiteInspect;

  const saved = await mediaStore.save('media-1', {
    name: 'crack.jpg',
    type: 'image/jpeg',
    blob: { size: 4 },
  });
  assert.equal(saved, true);

  const loaded = await mediaStore.load('media-1');
  assert.ok(loaded);
  assert.equal(loaded.id, 'media-1');
  assert.equal(loaded.name, 'crack.jpg');
  assert.equal(loaded.type, 'image/jpeg');
  assert.deepEqual(loaded.blob, { size: 4 });
  assert.equal(typeof loaded.savedAt, 'number');

  assert.equal(await mediaStore.remove('media-1'), true);
  assert.equal(await mediaStore.load('media-1'), null);

  await mediaStore.save('media-2', { name: 'wall.png', type: 'image/png', blob: { size: 8 } });
  draftStore.save('defect:1', { title: 'Draft' });
  snapshotStore.save('defects:1', [{ id: 1 }]);
  outbox.add('1', { type: 'create_defect' });
  local.storage.setItem('keep_other_pref', '1');

  assert.equal(clearDeviceData(), true);
  // Wait a microtask tick for best-effort async mediaStore.clearAll() inside clearDeviceData().
  await new Promise((resolve) => setTimeout(resolve, 10));

  assert.equal(draftStore.load('defect:1'), null);
  assert.equal(snapshotStore.load('defects:1'), null);
  assert.equal(outbox.count('1'), 0);
  assert.equal(await mediaStore.load('media-2'), null);
  assert.equal(local.storage.getItem('keep_other_pref'), '1');

  // Graceful fallback when IndexedDB is unavailable.
  const noIdb = loadCommon({ withIndexedDB: false });
  assert.equal(await noIdb.SiteInspect.mediaStore.save('m1', { name: 'a.jpg', type: 'image/jpeg', blob: {} }), false);
  assert.equal(await noIdb.SiteInspect.mediaStore.load('m1'), null);
  assert.equal(await noIdb.SiteInspect.mediaStore.remove('m1'), false);
  assert.equal(await noIdb.SiteInspect.mediaStore.clearAll(), false);
  assert.equal(noIdb.SiteInspect.clearDeviceData(), true);
});

test('common.js apiFetch headers, offline errors, and structured API errors', async () => {
  const { SiteInspect, fetchCalls, navigatorMock } = loadCommon({
    csrfToken: 'csrf-abc-123',
    fetchImpl: async (url, init) => {
      if (url === '/api/defects/fail') {
        return {
          ok: false,
          status: 422,
          async json() {
            return {
              error: {
                code: 'validation_error',
                message: 'Title is required',
              },
            };
          },
        };
      }
      return {
        ok: true,
        status: 201,
        async json() {
          return { defect: { id: 42 } };
        },
      };
    },
  });

  const created = await SiteInspect.apiFetch('/api/defects', {
    method: 'POST',
    headers: { 'X-Idempotency-Key': 'req-123' },
    body: { title: 'Broken tile' },
  });
  assert.deepEqual(created, { defect: { id: 42 } });
  assert.equal(fetchCalls.length, 1);
  assert.equal(fetchCalls[0].init.headers['X-CSRF-Token'], 'csrf-abc-123');
  assert.equal(fetchCalls[0].init.headers['X-Idempotency-Key'], 'req-123');
  assert.equal(fetchCalls[0].init.headers['Content-Type'], 'application/json');

  await assert.rejects(
    () => SiteInspect.apiFetch('/api/defects/fail', { method: 'POST', body: {} }),
    (err) => {
      assert.equal(err.status, 422);
      assert.equal(err.code, 'validation_error');
      assert.equal(err.message, 'Title is required');
      return true;
    }
  );

  navigatorMock.onLine = false;
  await assert.rejects(
    () => SiteInspect.apiFetch('/api/defects', { method: 'POST', body: {} }),
    (err) => {
      assert.equal(err.isNetworkError, true);
      assert.equal(SiteInspect.isNetworkError(err), true);
      return true;
    }
  );
});

test('sw.js install caches shell assets including offline.html and common.js', async () => {
  const sw = loadServiceWorker();
  await sw.dispatchLifecycle('install');

  assert.equal(sw.skipWaitingCalled, true);
  const v3Cache = sw.cacheStorageMap.get('siteinspect-shell-v3');
  assert.ok(v3Cache);
  assert.ok(v3Cache.has('https://siteinspect.test/static/offline.html'));
  assert.ok(v3Cache.has('https://siteinspect.test/static/js/common.js'));
  assert.ok(v3Cache.has('https://siteinspect.test/static/css/style.css'));
});

test('sw.js activate deletes old shell caches and keeps siteinspect-shell-v3', async () => {
  const sw = loadServiceWorker({
    initialCaches: [
      ['siteinspect-shell-v1', new Map()],
      ['siteinspect-shell-v2', new Map()],
      ['siteinspect-shell-v3', new Map([['https://siteinspect.test/static/offline.html', 'kept']])],
      ['other-cache', new Map()],
    ],
  });

  await sw.dispatchLifecycle('activate');

  assert.equal(sw.clientsClaimCalled, true);
  assert.equal(sw.cacheStorageMap.has('siteinspect-shell-v1'), false);
  assert.equal(sw.cacheStorageMap.has('siteinspect-shell-v2'), false);
  assert.equal(sw.cacheStorageMap.has('siteinspect-shell-v3'), true);
  assert.equal(sw.cacheStorageMap.has('other-cache'), true);
});

test('sw.js fetch navigation is network-only and falls back to offline.html when offline', async () => {
  let online = true;
  const sw = loadServiceWorker({
    fetchImpl: async (req) => {
      if (!online) {
        throw new TypeError('Failed to fetch');
      }
      return new sw.MockResponse(`html:${req.url}`, { status: 200 });
    },
  });
  await sw.dispatchLifecycle('install');

  for (const route of ['/overview', '/defects', '/reports/print']) {
    online = true;
    const okRes = await sw.dispatchFetch({
      method: 'GET',
      mode: 'navigate',
      url: `https://siteinspect.test${route}`,
    });
    assert.equal(okRes.responded, true);
    assert.equal(await okRes.response.text(), `html:https://siteinspect.test${route}`);
    assert.equal(
      sw.cacheStorageMap.get('siteinspect-shell-v3').has(`https://siteinspect.test${route}`),
      false,
      `navigation route ${route} must not be cached`
    );

    online = false;
    const offlineRes = await sw.dispatchFetch({
      method: 'GET',
      mode: 'navigate',
      url: `https://siteinspect.test${route}`,
    });
    assert.equal(offlineRes.responded, true);
    assert.equal(await offlineRes.response.text(), 'cached:/static/offline.html');
  }
});

test('sw.js fetch static asset uses network-first caching and falls back to cache offline', async () => {
  let online = true;
  const sw = loadServiceWorker({
    fetchImpl: async () => {
      if (!online) {
        throw new TypeError('Failed to fetch');
      }
      return new sw.MockResponse('body { color: #111; }', { status: 200 });
    },
  });
  await sw.dispatchLifecycle('install');

  const cssUrl = 'https://siteinspect.test/static/css/style.css';
  const onlineRes = await sw.dispatchFetch({
    method: 'GET',
    mode: 'no-cors',
    url: cssUrl,
  });
  assert.equal(onlineRes.responded, true);
  assert.equal(await onlineRes.response.text(), 'body { color: #111; }');
  assert.ok(sw.cachePutCalls.some((c) => c.cacheName === 'siteinspect-shell-v3' && c.url === cssUrl));

  online = false;
  const offlineRes = await sw.dispatchFetch({
    method: 'GET',
    mode: 'no-cors',
    url: cssUrl,
  });
  assert.equal(offlineRes.responded, true);
  assert.equal(await offlineRes.response.text(), 'body { color: #111; }');
});

test('sw.js fetch does not intercept /api/defects', async () => {
  const sw = loadServiceWorker();
  await sw.dispatchLifecycle('install');

  const apiRes = await sw.dispatchFetch({
    method: 'GET',
    mode: 'cors',
    url: 'https://siteinspect.test/api/defects',
  });
  assert.equal(apiRes.responded, false);
  assert.equal(sw.fetchCalls.length, 0);
});

async function flushAsyncTasks(ticks = 6) {
  for (let i = 0; i < ticks; i++) {
    await new Promise((resolve) => setTimeout(resolve, 0));
  }
}

async function loadAppRegister(options = {}) {
  const local = options.local || createMockLocalStorage({ quotaError: options.quotaError });
  const idbMock =
    options.idbMock !== undefined
      ? options.idbMock
      : options.withIndexedDB === false
        ? null
        : createMockIndexedDB(options.indexedDBOptions);
  const fetchCalls = [];
  const windowListeners = new Map();
  const documentListeners = new Map();

  const navigatorMock = {
    onLine: options.onLine !== undefined ? options.onLine : true,
  };

  function dataAttrToKey(attr) {
    return attr
      .slice(5)
      .replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
  }

  function makeClassList(initialClasses = []) {
    const set = new Set(initialClasses.filter(Boolean));
    return {
      _set: set,
      add(...classes) {
        for (const c of classes) {
          if (c) set.add(String(c));
        }
      },
      remove(...classes) {
        for (const c of classes) {
          set.delete(String(c));
        }
      },
      toggle(cls, force) {
        const key = String(cls);
        if (force !== undefined) {
          if (force) set.add(key);
          else set.delete(key);
          return Boolean(force);
        }
        if (set.has(key)) {
          set.delete(key);
          return false;
        }
        set.add(key);
        return true;
      },
      contains(cls) {
        return set.has(String(cls));
      },
    };
  }

  function matchesSimpleSelector(el, selector) {
    if (!el || el.nodeType !== 1) return false;
    let rest = selector.trim();
    if (!rest) return false;

    const notParts = [];
    rest = rest.replace(/:not\(([^)]+)\)/g, (_, inner) => {
      notParts.push(inner.trim());
      return '';
    });

    const attrMatches = [];
    rest = rest.replace(/\[([^\]]+)\]/g, (_, expr) => {
      attrMatches.push(expr.trim());
      return '';
    });

    const idMatches = [];
    rest = rest.replace(/#([a-zA-Z0-9_-]+)/g, (_, id) => {
      idMatches.push(id);
      return '';
    });

    const classMatches = [];
    rest = rest.replace(/\.([a-zA-Z0-9_-]+)/g, (_, cls) => {
      classMatches.push(cls);
      return '';
    });

    const tagMatch = rest.trim().toUpperCase();
    if (tagMatch && el.tagName !== tagMatch) return false;

    for (const id of idMatches) {
      if (el.id !== id) return false;
    }
    for (const cls of classMatches) {
      if (!el.classList.contains(cls)) return false;
    }
    for (const expr of attrMatches) {
      const prefixIdx = expr.indexOf('^=');
      const eqIdx = expr.indexOf('=');
      if (prefixIdx !== -1) {
        const attr = expr.slice(0, prefixIdx).trim();
        const val = expr.slice(prefixIdx + 2).trim().replace(/^['"]|['"]$/g, '');
        const actual = el.getAttribute(attr);
        if (typeof actual !== 'string' || !actual.startsWith(val)) return false;
      } else if (eqIdx !== -1) {
        const attr = expr.slice(0, eqIdx).trim();
        const val = expr.slice(eqIdx + 1).trim().replace(/^['"]|['"]$/g, '');
        const actual = el.getAttribute(attr);
        if (actual !== val) return false;
      } else {
        if (!el.hasAttribute(expr)) return false;
      }
    }
    for (const neg of notParts) {
      if (matchesSimpleSelector(el, neg)) return false;
    }
    return true;
  }

  function matchesSelector(el, selector) {
    return selector
      .split(',')
      .some((part) => matchesSimpleSelector(el, part.trim()));
  }

  class FakeDocumentFragment {
    constructor() {
      this.nodeType = 11;
      this.children = [];
    }
    appendChild(node) {
      if (!node) return node;
      if (node.nodeType === 11) {
        for (const child of node.children.slice()) {
          this.appendChild(child);
        }
        node.children = [];
        return node;
      }
      node.parentNode = this;
      node.parentElement = null;
      this.children.push(node);
      return node;
    }
  }

  const elementsById = new Map();

  class FakeElement {
    constructor(tagName = 'div', opts = {}) {
      this.nodeType = 1;
      this.tagName = String(tagName).toUpperCase();
      this.id = opts.id || '';
      this.type = opts.type || '';
      this.name = opts.name || '';
      this._value = opts.value !== undefined ? String(opts.value) : '';
      this.defaultValue = this._value;
      this.checked = Boolean(opts.checked);
      this.indeterminate = false;
      this.disabled = Boolean(opts.disabled);
      this.hidden = Boolean(opts.hidden);
      this.open = Boolean(opts.open);
      this.selected = Boolean(opts.selected);
      this.readOnly = Boolean(opts.readOnly);
      this.colSpan = opts.colSpan || 1;
      this.tabIndex = 0;
      this.isContentEditable = false;
      this._textContent = opts.textContent || '';
      this._href = opts.href || '';
      this.src = opts.src || '';
      this.alt = opts.alt || '';
      this.title = opts.title || '';
      this.files = opts.files || [];
      this.dataset = Object.assign({}, opts.dataset || {});
      this.style = {};
      this.classList = makeClassList(opts.classes || []);
      this._attrs = new Map();
      this._listeners = new Map();
      this.children = [];
      this.parentNode = null;
      this.parentElement = null;

      if (this.id) {
        elementsById.set(this.id, this);
      }
      if (Array.isArray(opts.options)) {
        for (const opt of opts.options) {
          const optEl = new FakeElement('option', {
            value: opt.value,
            textContent: opt.textContent || opt.value,
            selected: Boolean(opt.selected),
          });
          this.appendChild(optEl);
        }
        const selectedOpt = opts.options.find((o) => o.selected);
        if (selectedOpt) {
          this._value = selectedOpt.value;
          this.defaultValue = selectedOpt.value;
        } else if (opts.value === undefined && opts.options.length > 0) {
          this._value = opts.options[0].value;
          this.defaultValue = opts.options[0].value;
        }
      }
    }

    get value() {
      return this._value;
    }

    set value(v) {
      this._value = v === undefined || v === null ? '' : String(v);
    }

    get href() {
      return this._href;
    }

    set href(v) {
      this._href = String(v || '');
    }

    get className() {
      return Array.from(this.classList._set).join(' ');
    }

    set className(v) {
      const classes = String(v || '')
        .trim()
        .split(/\s+/)
        .filter(Boolean);
      this.classList = makeClassList(classes);
    }

    get options() {
      return this.children.filter((c) => c.tagName === 'OPTION');
    }

    get firstElementChild() {
      return this.children[0] || null;
    }

    get textContent() {
      if (this.children.length > 0) {
        return this.children.map((c) => c.textContent).join('');
      }
      return this._textContent;
    }

    set textContent(v) {
      this._textContent = v === undefined || v === null ? '' : String(v);
      this.children = [];
    }

    setAttribute(name, value) {
      const key = String(name);
      const val = String(value);
      if (key === 'id') {
        this.id = val;
        elementsById.set(val, this);
      } else if (key === 'class') {
        this.classList = makeClassList(val.split(/\s+/));
      } else if (key === 'href') {
        this._href = val;
      } else if (key.startsWith('data-')) {
        this.dataset[dataAttrToKey(key)] = val;
      } else if (key === 'open') {
        this.open = true;
      }
      this._attrs.set(key, val);
    }

    getAttribute(name) {
      const key = String(name);
      if (this._attrs.has(key)) return this._attrs.get(key);
      if (key === 'id') return this.id || null;
      if (key === 'class') return Array.from(this.classList._set).join(' ');
      if (key === 'href') return this._href || null;
      if (key === 'open') return this.open ? '' : null;
      if (key.startsWith('data-')) {
        const dsKey = dataAttrToKey(key);
        return Object.prototype.hasOwnProperty.call(this.dataset, dsKey)
          ? String(this.dataset[dsKey])
          : null;
      }
      return null;
    }

    hasAttribute(name) {
      const key = String(name);
      if (key === 'open') return Boolean(this.open);
      return this.getAttribute(key) !== null;
    }

    removeAttribute(name) {
      const key = String(name);
      this._attrs.delete(key);
      if (key === 'src') this.src = '';
      if (key === 'open') this.open = false;
    }

    appendChild(node) {
      if (!node) return node;
      if (node.nodeType === 11) {
        for (const child of node.children.slice()) {
          this.appendChild(child);
        }
        node.children = [];
        return node;
      }
      if (node.parentNode && node.parentNode !== this && Array.isArray(node.parentNode.children)) {
        const oldIdx = node.parentNode.children.indexOf(node);
        if (oldIdx !== -1) node.parentNode.children.splice(oldIdx, 1);
      }
      node.parentNode = this;
      node.parentElement = this;
      this.children.push(node);
      return node;
    }

    prepend(node) {
      if (!node) return;
      if (node.nodeType === 11) {
        const items = node.children.slice();
        node.children = [];
        for (let i = items.length - 1; i >= 0; i--) {
          this.prepend(items[i]);
        }
        return;
      }
      node.parentNode = this;
      node.parentElement = this;
      this.children.unshift(node);
    }

    replaceChildren(...nodes) {
      for (const child of this.children) {
        child.parentNode = null;
        child.parentElement = null;
      }
      this.children = [];
      this._textContent = '';
      for (const n of nodes) {
        this.appendChild(n);
      }
    }

    remove() {
      if (!this.parentNode || !Array.isArray(this.parentNode.children)) return;
      const idx = this.parentNode.children.indexOf(this);
      if (idx !== -1) {
        this.parentNode.children.splice(idx, 1);
      }
      this.parentNode = null;
      this.parentElement = null;
    }

    replaceWith(node) {
      if (!this.parentNode || !Array.isArray(this.parentNode.children)) return;
      const parent = this.parentNode;
      const idx = parent.children.indexOf(this);
      if (idx === -1) return;
      node.parentNode = parent;
      node.parentElement = parent.nodeType === 1 ? parent : null;
      parent.children.splice(idx, 1, node);
      this.parentNode = null;
      this.parentElement = null;
    }

    contains(other) {
      if (!other) return false;
      if (other === this) return true;
      return this.children.some((c) => c.contains(other));
    }

    closest(selector) {
      let cur = this;
      while (cur) {
        if (matchesSelector(cur, selector)) return cur;
        cur = cur.parentElement;
      }
      return null;
    }

    querySelectorAll(selector) {
      const results = [];
      const walk = (node) => {
        for (const child of node.children) {
          if (matchesSelector(child, selector)) {
            results.push(child);
          }
          walk(child);
        }
      };
      walk(this);
      return results;
    }

    querySelector(selector) {
      return this.querySelectorAll(selector)[0] || null;
    }

    addEventListener(type, fn) {
      if (!this._listeners.has(type)) {
        this._listeners.set(type, []);
      }
      this._listeners.get(type).push(fn);
    }

    dispatchEvent(eventOrType) {
      const evt =
        typeof eventOrType === 'string'
          ? { type: eventOrType }
          : Object.assign({}, eventOrType || {});
      evt.target = evt.target || this;
      evt.currentTarget = this;
      evt.defaultPrevented = Boolean(evt.defaultPrevented);
      evt.preventDefault = () => {
        evt.defaultPrevented = true;
      };
      evt.stopPropagation = () => {};
      const listeners = this._listeners.get(evt.type) || [];
      for (const fn of listeners.slice()) {
        fn(evt);
      }
      return evt;
    }

    click() {
      return this.dispatchEvent({ type: 'click' });
    }

    showModal() {
      this.open = true;
    }

    close() {
      this.open = false;
      this.dispatchEvent('close');
    }

    focus() {}
    select() {}
    scrollIntoView() {}

    reset() {
      const walk = (node) => {
        for (const child of node.children) {
          if (child.tagName === 'INPUT') {
            if (child.type === 'checkbox' || child.type === 'radio') {
              child.checked = false;
            } else {
              child.value = child.defaultValue || '';
              if (child.type === 'file') child.files = [];
            }
          } else if (child.tagName === 'TEXTAREA') {
            child.value = child.defaultValue || '';
          } else if (child.tagName === 'SELECT') {
            const selectedOpt = child.options.find((o) => o.selected);
            if (selectedOpt) {
              child.value = selectedOpt.value;
            } else if (child.options.length > 0) {
              child.value = child.options[0].value;
            } else {
              child.value = child.defaultValue || '';
            }
          }
          walk(child);
        }
      };
      walk(this);
    }
  }

  const rootEl = new FakeElement('html');
  const headEl = new FakeElement('head');
  const csrfToken = options.csrfToken !== undefined ? options.csrfToken : 'csrf-test-token';
  if (csrfToken !== null) {
    const metaEl = new FakeElement('meta');
    metaEl.setAttribute('name', 'csrf-token');
    metaEl.setAttribute('content', csrfToken);
    headEl.appendChild(metaEl);
  }
  const bodyEl = new FakeElement('body', {
    dataset: Object.assign(
      {
        userRole: 'inspector',
        userName: 'Alex Admin',
        userUsername: 'alex',
      },
      options.userDataset || {}
    ),
  });
  rootEl.appendChild(headEl);
  rootEl.appendChild(bodyEl);

  const registerMain = new FakeElement('main', { classes: ['register'] });
  bodyEl.appendChild(registerMain);

  const toastRegion = new FakeElement('div', { id: 'toast-region' });
  const statusBanner = new FakeElement('div', {
    id: 'status-banner',
    classes: ['status-banner', 'is-hidden'],
  });
  const offlineOutboxBar = new FakeElement('div', {
    id: 'offline-outbox-bar',
    hidden: true,
    classes: ['is-hidden'],
  });
  const offlineOutboxText = new FakeElement('span', { id: 'offline-outbox-text' });
  const offlineOutboxSync = new FakeElement('button', {
    id: 'offline-outbox-sync',
    type: 'button',
    textContent: 'Sync now',
  });
  const offlineOutboxClear = new FakeElement('button', {
    id: 'offline-outbox-clear',
    type: 'button',
    textContent: 'Discard',
  });
  offlineOutboxBar.appendChild(offlineOutboxText);
  offlineOutboxBar.appendChild(offlineOutboxSync);
  offlineOutboxBar.appendChild(offlineOutboxClear);

  const projectSwitcher = new FakeElement('select', {
    id: 'project-switcher',
    value: options.projectId || 'default',
    options: [{ value: options.projectId || 'default', textContent: 'Default Project', selected: true }],
  });

  const createDefectModal = new FakeElement('dialog', { id: 'create-defect-modal' });
  const reportForm = new FakeElement('form', { id: 'report-form' });
  const titleInput = new FakeElement('input', { id: 'title', type: 'text' });
  const locationInput = new FakeElement('input', { id: 'location', type: 'text' });
  const prioritySelect = new FakeElement('select', {
    id: 'priority',
    options: [
      { value: 'Low', textContent: 'Low' },
      { value: 'Medium', textContent: 'Medium', selected: true },
      { value: 'High', textContent: 'High' },
    ],
  });
  const categorySelect = new FakeElement('select', {
    id: 'category',
    options: [
      { value: 'General', textContent: 'General', selected: true },
      { value: 'Plumbing', textContent: 'Plumbing' },
      { value: 'Electrical', textContent: 'Electrical' },
    ],
  });
  const assigneeSelect = new FakeElement('select', {
    id: 'assignee',
    options: [{ value: '', textContent: 'Unassigned', selected: true }],
  });
  const dueDateInput = new FakeElement('input', { id: 'due_date', type: 'date' });
  const descriptionInput = new FakeElement('textarea', { id: 'description' });
  const reportPhotoInput = new FakeElement('input', { id: 'report-photo-input', type: 'file' });
  const reportPhotoPreviews = new FakeElement('div', { id: 'report-photo-previews' });
  const reportSubmit = new FakeElement('button', { id: 'report-submit', type: 'submit' });
  const formError = new FakeElement('div', {
    id: 'form-error',
    classes: ['form-error', 'is-hidden'],
  });
  reportForm.appendChild(titleInput);
  reportForm.appendChild(locationInput);
  reportForm.appendChild(prioritySelect);
  reportForm.appendChild(categorySelect);
  reportForm.appendChild(assigneeSelect);
  reportForm.appendChild(dueDateInput);
  reportForm.appendChild(descriptionInput);
  reportForm.appendChild(reportPhotoInput);
  reportForm.appendChild(reportPhotoPreviews);
  reportForm.appendChild(reportSubmit);
  createDefectModal.appendChild(formError);
  createDefectModal.appendChild(reportForm);

  const filterForm = new FakeElement('form', { id: 'filter-form' });
  const filterQ = new FakeElement('input', { id: 'filter-q', type: 'search' });
  const filterDrawerToggle = new FakeElement('button', {
    id: 'filter-drawer-toggle',
    type: 'button',
    classes: ['button-secondary', 'filter-drawer-toggle'],
    textContent: 'Filters',
  });
  filterDrawerToggle.setAttribute('aria-expanded', 'false');
  const filterExtraControls = new FakeElement('div', {
    id: 'filter-extra-controls',
    classes: ['filter-extra-controls'],
  });
  const filterStatus = new FakeElement('select', {
    id: 'filter-status',
    options: [
      { value: '', textContent: 'All', selected: true },
      { value: 'Open', textContent: 'Open' },
      { value: 'In progress', textContent: 'In progress' },
      { value: 'Ready for review', textContent: 'Ready for review' },
      { value: 'Resolved', textContent: 'Resolved' },
    ],
  });
  const filterPriority = new FakeElement('select', {
    id: 'filter-priority',
    options: [
      { value: '', textContent: 'All', selected: true },
      { value: 'High', textContent: 'High' },
      { value: 'Medium', textContent: 'Medium' },
      { value: 'Low', textContent: 'Low' },
    ],
  });
  const filterCategory = new FakeElement('select', {
    id: 'filter-category',
    options: [
      { value: '', textContent: 'All', selected: true },
      { value: 'General', textContent: 'General' },
      { value: 'Plumbing', textContent: 'Plumbing' },
    ],
  });
  const filterLocation = new FakeElement('select', {
    id: 'filter-location',
    options: [{ value: '', textContent: 'All locations', selected: true }],
  });
  const filterSort = new FakeElement('select', {
    id: 'filter-sort',
    options: [
      { value: 'newest', textContent: 'Newest', selected: true },
      { value: 'oldest', textContent: 'Oldest' },
      { value: 'due_asc', textContent: 'Due date' },
      { value: 'priority_desc', textContent: 'Priority' },
      { value: 'status', textContent: 'Status' },
    ],
  });
  const filterOverdue = new FakeElement('input', { id: 'filter-overdue', type: 'checkbox' });
  const filterClear = new FakeElement('button', { id: 'filter-clear', type: 'button' });
  filterForm.appendChild(filterQ);
  filterForm.appendChild(filterDrawerToggle);
  filterForm.appendChild(filterStatus);
  filterForm.appendChild(filterOverdue);
  filterExtraControls.appendChild(filterPriority);
  filterExtraControls.appendChild(filterCategory);
  filterExtraControls.appendChild(filterLocation);
  filterExtraControls.appendChild(filterSort);
  filterExtraControls.appendChild(filterClear);
  filterForm.appendChild(filterExtraControls);

  const registerNote = new FakeElement('span', { id: 'register-note' });
  const exportMenu = new FakeElement('details', { id: 'export-menu' });
  const exportSummary = new FakeElement('summary', { textContent: 'Export' });
  const exportPdf = new FakeElement('a', {
    id: 'export-pdf',
    href: '/api/defects/export.pdf',
    classes: ['export-menu-item'],
  });
  const exportCsv = new FakeElement('a', {
    id: 'export-csv',
    href: '/api/defects/export.csv',
    classes: ['export-menu-item'],
  });
  const exportPrint = new FakeElement('a', {
    id: 'export-print',
    href: '/reports/print',
    classes: ['export-menu-item'],
  });
  exportMenu.appendChild(exportSummary);
  exportMenu.appendChild(exportPdf);
  exportMenu.appendChild(exportCsv);
  exportMenu.appendChild(exportPrint);

  const bulkActionBar = new FakeElement('div', {
    id: 'bulk-action-bar',
    hidden: true,
    classes: ['is-hidden'],
  });
  const bulkSelectAll = new FakeElement('input', { id: 'bulk-select-all', type: 'checkbox' });
  const bulkSelectedCount = new FakeElement('span', { id: 'bulk-selected-count' });
  const bulkClearBtn = new FakeElement('button', { id: 'bulk-clear-btn', type: 'button' });
  bulkActionBar.appendChild(bulkSelectAll);
  bulkActionBar.appendChild(bulkSelectedCount);
  bulkActionBar.appendChild(bulkClearBtn);

  const tableView = new FakeElement('div', { id: 'table-view' });
  const table = new FakeElement('table');
  const tbody = new FakeElement('tbody', { id: 'defects-tbody' });
  table.appendChild(tbody);
  tableView.appendChild(table);

  for (const el of [
    toastRegion,
    statusBanner,
    offlineOutboxBar,
    projectSwitcher,
    createDefectModal,
    filterForm,
    registerNote,
    exportMenu,
    bulkActionBar,
    tableView,
  ]) {
    registerMain.appendChild(el);
  }

  const locationMock = {
    origin: 'https://siteinspect.test',
    pathname: '/defects',
    search: options.search || '',
    hash: options.hash || '',
  };

  const windowObj = {
    localStorage: local.storage,
    location: locationMock,
    history: {
      replaceState(_state, _title, nextUrl) {
        if (!nextUrl) return;
        const parsed = new URL(nextUrl, locationMock.origin);
        locationMock.pathname = parsed.pathname;
        locationMock.search = parsed.search;
        locationMock.hash = parsed.hash;
      },
    },
    setTimeout(fn, ms) {
      const timer = setTimeout(fn, ms);
      if (timer && typeof timer.unref === 'function') timer.unref();
      return timer;
    },
    clearTimeout,
    scrollTo() {},
    addEventListener(type, fn) {
      if (!windowListeners.has(type)) {
        windowListeners.set(type, []);
      }
      windowListeners.get(type).push(fn);
    },
  };
  if (idbMock) {
    windowObj.indexedDB = idbMock.indexedDB;
  }

  const documentMock = {
    body: bodyEl,
    activeElement: null,
    getElementById(id) {
      return elementsById.get(id) || null;
    },
    querySelector(selector) {
      return rootEl.querySelector(selector);
    },
    querySelectorAll(selector) {
      return rootEl.querySelectorAll(selector);
    },
    createElement(tag) {
      return new FakeElement(tag);
    },
    createDocumentFragment() {
      return new FakeDocumentFragment();
    },
    addEventListener(type, fn) {
      if (!documentListeners.has(type)) {
        documentListeners.set(type, []);
      }
      documentListeners.get(type).push(fn);
    },
  };

  let currentFetchImpl = options.fetchImpl;
  const fetchMock = async (url, init = {}) => {
    fetchCalls.push({ url, init });
    if (typeof currentFetchImpl === 'function') {
      return currentFetchImpl(url, init);
    }
    if (url === '/api/users') {
      return {
        ok: true,
        status: 200,
        async json() {
          return { users: [] };
        },
      };
    }
    if (url === '/api/summary') {
      return {
        ok: true,
        status: 200,
        async json() {
          return { summary: { total: 0, open: 0 } };
        },
      };
    }
    if (String(url).startsWith('/api/defects?')) {
      return {
        ok: true,
        status: 200,
        async json() {
          return { defects: [], summary: { total: 0, open: 0 }, locations: [], total_count: 0, has_more: false };
        },
      };
    }
    return {
      ok: true,
      status: 200,
      async json() {
        return { ok: true };
      },
    };
  };

  class MockXMLHttpRequest {
    constructor() {
      this._method = 'GET';
      this._url = '';
      this._headers = {};
      this._listeners = new Map();
      this.upload = {
        _listeners: new Map(),
        addEventListener: (type, fn) => {
          if (!this.upload._listeners.has(type)) this.upload._listeners.set(type, []);
          this.upload._listeners.get(type).push(fn);
        },
      };
      this.status = 0;
      this.responseText = '';
      this.withCredentials = false;
      this._aborted = false;
    }
    open(method, url) {
      this._method = String(method || 'GET').toUpperCase();
      this._url = String(url || '');
    }
    setRequestHeader(name, value) {
      this._headers[String(name)] = String(value);
    }
    addEventListener(type, fn) {
      if (!this._listeners.has(type)) this._listeners.set(type, []);
      this._listeners.get(type).push(fn);
    }
    _emit(type, evt = {}) {
      for (const fn of (this._listeners.get(type) || []).slice()) {
        fn(evt);
      }
    }
    abort() {
      this._aborted = true;
      this._emit('abort');
    }
    send(body) {
      Promise.resolve()
        .then(() => fetchMock(this._url, { method: this._method, headers: this._headers, body }))
        .then(async (res) => {
          if (this._aborted) return;
          this.status = res.status !== undefined ? res.status : 200;
          if (typeof res.text === 'function') {
            this.responseText = await res.text();
          } else if (typeof res.json === 'function') {
            const data = await res.json();
            this.responseText = data === null ? '' : JSON.stringify(data);
          } else {
            this.responseText = '';
          }
          this._emit('load');
        })
        .catch((err) => {
          if (this._aborted) return;
          if (err && err.name === 'AbortError') {
            this._emit('abort');
          } else {
            this._emit('error');
          }
        });
    }
  }

  let objectUrlSeq = 0;
  class SandboxURL extends URL {
    static createObjectURL(obj) {
      if (obj instanceof Blob && typeof URL.createObjectURL === 'function') {
        try {
          return URL.createObjectURL(obj);
        } catch (_) {
          // Fall through to mock blob URL.
        }
      }
      return 'blob:mock-' + ++objectUrlSeq;
    }
    static revokeObjectURL(u) {
      if (typeof URL.revokeObjectURL === 'function' && String(u).startsWith('blob:nodedata:')) {
        try {
          URL.revokeObjectURL(u);
        } catch (_) {
          // Ignore invalid URL cleanup.
        }
      }
    }
  }

  let uuidCounter = 0;
  const sandbox = {
    window: windowObj,
    document: documentMock,
    navigator: navigatorMock,
    fetch: fetchMock,
    XMLHttpRequest: MockXMLHttpRequest,
    Element: FakeElement,
    DOMException,
    FormData,
    Blob,
    File,
    AbortController,
    URL: SandboxURL,
    URLSearchParams,
    Intl,
    crypto:
      options.crypto !== undefined
        ? options.crypto
        : {
            randomUUID: () =>
              `00000000-0000-4000-8000-${String(++uuidCounter).padStart(12, '0')}`,
          },
    indexedDB: idbMock ? idbMock.indexedDB : undefined,
    setTimeout: windowObj.setTimeout,
    clearTimeout,
    Date,
    Math,
    JSON,
    Promise,
    Error,
    TypeError,
    Number,
    String,
    Array,
    Object,
    Set,
    Map,
    Uint8Array,
  };
  sandbox.window.window = sandbox.window;

  vm.runInNewContext(commonSource, sandbox, { filename: COMMON_JS_PATH });
  vm.runInNewContext(appSource, sandbox, { filename: APP_JS_PATH });
  await flushAsyncTasks();

  return {
    window: sandbox.window,
    document: documentMock,
    SiteInspect: sandbox.window.SiteInspect,
    local,
    idbMock,
    fetchCalls,
    navigatorMock,
    setFetchImpl(fn) {
      currentFetchImpl = fn;
    },
    outboxScope: `defects:${(options.userDataset && options.userDataset.userUsername) || 'alex'}:${options.projectId || 'default'}`,
    snapshotKey: `defects:${(options.userDataset && options.userDataset.userUsername) || 'alex'}:${options.projectId || 'default'}`,
    elements: {
      tbody,
      toastRegion,
      statusBanner,
      offlineOutboxBar,
      offlineOutboxText,
      offlineOutboxSync,
      offlineOutboxClear,
      createDefectModal,
      reportForm,
      titleInput,
      locationInput,
      prioritySelect,
      categorySelect,
      assigneeSelect,
      dueDateInput,
      descriptionInput,
      reportPhotoInput,
      reportPhotoPreviews,
      reportSubmit,
      formError,
      filterForm,
      filterQ,
      filterDrawerToggle,
      filterExtraControls,
      filterStatus,
      filterPriority,
      filterCategory,
      filterLocation,
      filterSort,
      filterOverdue,
      filterClear,
      registerNote,
      projectSwitcher,
      exportMenu,
      exportPdf,
      exportCsv,
      exportPrint,
      bulkActionBar,
      bulkSelectAll,
      bulkSelectedCount,
      bulkClearBtn,
    },
    dispatchWindowEvent(type, evt = {}) {
      for (const fn of (windowListeners.get(type) || []).slice()) {
        fn(Object.assign({ type }, evt));
      }
    },
    flushAsync: flushAsyncTasks,
  };
}

test('app.js offline snapshot fallback and client-side filtering', async () => {
  const defectsPayload = [
    {
      id: 1,
      title: 'Cracked tile in lobby',
      location: 'Lobby',
      priority: 'High',
      category: 'General',
      status: 'Open',
      assignee: 'Bob',
      due_date: '2026-12-30',
      description: 'Near main entrance',
      photo_count: 2,
      floor_plan_id: 5,
    },
    {
      id: 2,
      title: 'Leaking pipe in basement',
      location: 'Basement',
      priority: 'Low',
      category: 'Plumbing',
      status: 'Resolved',
      assignee: 'Alice',
      due_date: '',
      description: 'Under utility sink',
      photo_count: 0,
      floor_plan_id: 5,
    },
  ];

  const app = await loadAppRegister({
    onLine: true,
    fetchImpl: async (url) => {
      if (url === '/api/users') {
        return { ok: true, status: 200, async json() { return { users: [] }; } };
      }
      if (String(url).startsWith('/api/defects?')) {
        return {
          ok: true,
          status: 200,
          async json() {
            return {
              defects: defectsPayload,
              summary: { total: 2, open: 1, resolved: 1, high_open: 1, overdue: 0 },
              locations: ['Basement', 'Lobby'],
              total_count: 2,
              has_more: false,
            };
          },
        };
      }
      return { ok: true, status: 200, async json() { return {}; } };
    },
  });

  // Online load populates table and saves snapshot.
  assert.equal(app.elements.tbody.children.length, 2);
  const row1 = app.elements.tbody.children[0];
  const row2 = app.elements.tbody.children[1];
  assert.ok(row1.querySelector('.photo-pill'));
  assert.equal(row1.querySelector('.pin-pill'), null);
  assert.equal(row2.querySelector('.photo-pill'), null);
  assert.ok(row2.querySelector('.pin-pill'));
  const savedSnap = app.SiteInspect.snapshotStore.load(app.snapshotKey);
  assert.ok(savedSnap);
  assert.equal(savedSnap.data.defects.length, 2);

  // Go offline and make fetch reject as a network failure.
  app.navigatorMock.onLine = false;
  app.setFetchImpl(async () => {
    throw new TypeError('Failed to fetch');
  });

  // Filter client-side by query and status via filter form submit.
  app.elements.filterQ.value = 'pipe';
  app.elements.filterStatus.value = 'Resolved';
  app.elements.filterForm.dispatchEvent({ type: 'submit' });
  await app.flushAsync();

  assert.equal(app.elements.tbody.children.length, 1);
  assert.equal(app.elements.tbody.children[0].dataset.defectId, '2');
  assert.match(app.elements.tbody.children[0].textContent, /Leaking pipe in basement/);
  assert.equal(app.elements.registerNote.textContent, '1 matching');
  assert.equal(app.elements.statusBanner.dataset.offlineSnapshot, 'true');
  assert.equal(app.elements.statusBanner.classList.contains('is-hidden'), false);
  assert.match(app.elements.statusBanner.textContent, /Offline — showing cached read-only register/);

  // Clear filters offline and confirm both cached rows render again.
  app.elements.filterClear.click();
  await app.flushAsync();
  assert.equal(app.elements.tbody.children.length, 2);
  assert.equal(app.elements.registerNote.textContent, '2 defects');
});

test('app.js offline reportForm queues defect with photo and preserves inputs on quota failure', async () => {
  const app = await loadAppRegister({
    onLine: false,
    fetchImpl: async () => {
      throw new TypeError('Failed to fetch');
    },
  });

  app.elements.titleInput.value = 'Water stain on ceiling';
  app.elements.locationInput.value = 'Room 204';
  app.elements.prioritySelect.value = 'High';
  app.elements.categorySelect.value = 'Plumbing';
  app.elements.descriptionInput.value = 'Visible damp patch';

  const photoFile = new File([new Uint8Array([1, 2, 3, 4])], 'ceiling.jpg', {
    type: 'image/jpeg',
  });
  app.elements.reportPhotoInput.files = [photoFile];
  app.elements.reportPhotoInput.dispatchEvent('change');
  assert.equal(app.elements.reportPhotoPreviews.children.length, 1);

  app.elements.reportForm.dispatchEvent({ type: 'submit' });
  await app.flushAsync(12);

  assert.equal(app.SiteInspect.outbox.count(app.outboxScope), 1);
  const queued = app.SiteInspect.outbox.list(app.outboxScope);
  assert.equal(queued[0].kind, 'defect');
  assert.ok(typeof queued[0].clientRequestId === 'string' && queued[0].clientRequestId.length > 0);
  assert.equal(queued[0].mediaKeys.length, 1);
  assert.equal(queued[0].body.title, 'Water stain on ceiling');
  assert.equal(queued[0].body.location, 'Room 204');

  const storedMedia = await app.SiteInspect.mediaStore.load(queued[0].mediaKeys[0]);
  assert.ok(storedMedia);
  assert.equal(storedMedia.name, 'ceiling.jpg');
  assert.ok(storedMedia.blob);

  assert.equal(app.elements.offlineOutboxBar.hidden, false);
  assert.equal(app.elements.offlineOutboxBar.classList.contains('is-hidden'), false);
  assert.match(app.elements.offlineOutboxText.textContent, /1 offline change queued/);

  // Form resets after successful offline queueing.
  assert.equal(app.elements.titleInput.value, '');
  assert.equal(app.elements.locationInput.value, '');
  assert.equal(app.elements.prioritySelect.value, 'Medium');
  assert.equal(app.elements.categorySelect.value, 'General');
  assert.equal(app.elements.reportPhotoPreviews.children.length, 0);

  // Storage quota failure preserves user inputs and displays inline form error.
  app.elements.titleInput.value = 'Cracked support beam';
  app.elements.locationInput.value = 'Level 3';
  app.local.setQuotaError(true);

  app.elements.reportForm.dispatchEvent({ type: 'submit' });
  await app.flushAsync(10);

  assert.equal(app.elements.titleInput.value, 'Cracked support beam');
  assert.equal(app.elements.locationInput.value, 'Level 3');
  assert.equal(app.elements.formError.classList.contains('is-hidden'), false);
  assert.match(app.elements.formError.textContent, /browser storage is full|unavailable/i);
  app.local.setQuotaError(false);
  assert.equal(app.SiteInspect.outbox.count(app.outboxScope), 1);
});

test('app.js flushOutbox replays with X-Idempotency-Key, handles progressive photo upload, 401 hold, and 422 failure marking', async () => {
  const local = createMockLocalStorage();
  const idbMock = createMockIndexedDB();
  const outboxScope = 'defects:alex:default';

  const app = await loadAppRegister({
    local,
    idbMock,
    onLine: false,
    fetchImpl: async () => {
      throw new TypeError('Failed to fetch');
    },
  });

  // Seed mediaStore and queue a defect item with 1 photo.
  const mediaKey = 'media-replay-1';
  const photoBlob = new File([new Uint8Array([9, 8, 7])], 'wall.jpg', { type: 'image/jpeg' });
  await app.SiteInspect.mediaStore.save(mediaKey, {
    name: 'wall.jpg',
    type: 'image/jpeg',
    blob: photoBlob,
  });

  const seeded = app.SiteInspect.outbox.add(outboxScope, {
    kind: 'defect',
    label: 'New defect "Wall crack"',
    url: '/api/defects',
    method: 'POST',
    body: {
      title: 'Wall crack',
      location: 'Stairwell',
      priority: 'High',
      category: 'General',
    },
    mediaKeys: [mediaKey],
  });
  assert.ok(seeded);

  // Bring online and replay via Sync button.
  app.navigatorMock.onLine = true;
  app.fetchCalls.length = 0;
  app.setFetchImpl(async (url, init) => {
    if (url === '/api/defects' && init.method === 'POST') {
      return {
        ok: true,
        status: 201,
        async json() {
          return {
            defect: {
              id: 77,
              title: 'Wall crack',
              location: 'Stairwell',
              priority: 'High',
              category: 'General',
              status: 'Open',
            },
          };
        },
      };
    }
    if (url === '/api/defects/77/photos' && init.method === 'POST') {
      return {
        ok: true,
        status: 201,
        async json() {
          return {
            photo: { id: 501, filename: 'wall.jpg', size_bytes: 3, url: '/api/defects/77/photos/501' },
          };
        },
      };
    }
    if (String(url).startsWith('/api/defects?')) {
      return {
        ok: true,
        status: 200,
        async json() {
          return {
            defects: [{ id: 77, title: 'Wall crack', location: 'Stairwell', priority: 'High', category: 'General', status: 'Open' }],
            summary: { total: 1, open: 1 },
            locations: ['Stairwell'],
            total_count: 1,
            has_more: false,
          };
        },
      };
    }
    if (url === '/api/summary') {
      return { ok: true, status: 200, async json() { return { summary: { total: 1, open: 1 } }; } };
    }
    return { ok: true, status: 200, async json() { return {}; } };
  });

  app.elements.offlineOutboxSync.click();
  await app.flushAsync(15);

  const createCall = app.fetchCalls.find((c) => c.url === '/api/defects' && c.init.method === 'POST');
  assert.ok(createCall, 'expected POST /api/defects');
  assert.equal(createCall.init.headers['X-Idempotency-Key'], seeded.clientRequestId);

  const photoCall = app.fetchCalls.find(
    (c) => c.url === '/api/defects/77/photos' && c.init.method === 'POST'
  );
  assert.ok(photoCall, 'expected POST /api/defects/77/photos');
  assert.equal(photoCall.init.headers['X-Idempotency-Key'], `${seeded.clientRequestId}:${mediaKey}`);

  assert.equal(await app.SiteInspect.mediaStore.load(mediaKey), null);
  assert.equal(app.SiteInspect.outbox.count(app.outboxScope), 0);
  assert.equal(app.elements.offlineOutboxBar.hidden, true);

  // Verify 401 keeps items in outbox untouched and stops flushing.
  const holdItem1 = app.SiteInspect.outbox.add(outboxScope, {
    kind: 'note',
    label: 'Note on #077',
    url: '/api/defects/77/notes',
    method: 'POST',
    body: { body: 'Check mortar' },
  });
  const holdItem2 = app.SiteInspect.outbox.add(outboxScope, {
    kind: 'status',
    label: '#077 → Resolved',
    url: '/api/defects/77/status',
    method: 'POST',
    body: { status: 'Resolved' },
  });

  app.fetchCalls.length = 0;
  app.setFetchImpl(async () => ({
    ok: false,
    status: 401,
    async json() {
      return { error: { code: 'unauthorized', message: 'Authentication required' } };
    },
  }));

  app.elements.offlineOutboxSync.click();
  await app.flushAsync(12);

  assert.equal(app.fetchCalls.length, 1, 'should stop flushing on 401 without attempting second item');
  const heldItems = app.SiteInspect.outbox.list(outboxScope);
  assert.equal(heldItems.length, 2);
  assert.equal(heldItems[0].id, holdItem1.id);
  assert.equal(heldItems[1].id, holdItem2.id);
  assert.equal(heldItems[0].failed, undefined);

  // Verify 422 marks item failed instead of deleting it and updates outbox bar text.
  app.SiteInspect.outbox.clear(outboxScope);
  const badItem = app.SiteInspect.outbox.add(outboxScope, {
    kind: 'defect',
    label: 'New defect ""',
    url: '/api/defects',
    method: 'POST',
    body: { title: '', location: 'Hall' },
  });

  app.setFetchImpl(async () => ({
    ok: false,
    status: 422,
    async json() {
      return { error: { code: 'validation_error', message: 'Title is required' } };
    },
  }));

  app.elements.offlineOutboxSync.click();
  await app.flushAsync(12);

  const after422 = app.SiteInspect.outbox.list(outboxScope);
  assert.equal(after422.length, 1);
  assert.equal(after422[0].id, badItem.id);
  assert.equal(after422[0].failed, true);
  assert.match(after422[0].error, /Title is required/);
  assert.equal(app.elements.offlineOutboxBar.classList.contains('is-error'), true);
  assert.match(app.elements.offlineOutboxText.textContent, /1 queued change needs attention/);
  assert.match(app.elements.offlineOutboxText.textContent, /Title is required/);
});

test('app.js online defect creation with network-failed photo upload queues kind: photos in outbox and mediaStore', async () => {
  const app = await loadAppRegister({
    onLine: true,
    fetchImpl: async (url, init) => {
      if (url === '/api/defects' && init.method === 'POST') {
        return {
          ok: true,
          status: 201,
          async json() {
            return {
              defect: {
                id: 42,
                title: 'Loose handrail',
                location: 'Stairs',
                priority: 'High',
                category: 'General',
                status: 'Open',
              },
              summary: { total: 1, open: 1 },
            };
          },
        };
      }
      if (url === '/api/defects/42/photos' && init.method === 'POST') {
        throw new TypeError('Failed to fetch');
      }
      if (String(url).startsWith('/api/defects?')) {
        return {
          ok: true,
          status: 200,
          async json() {
            return {
              defects: [
                {
                  id: 42,
                  title: 'Loose handrail',
                  location: 'Stairs',
                  priority: 'High',
                  category: 'General',
                  status: 'Open',
                },
              ],
              summary: { total: 1, open: 1 },
              locations: ['Stairs'],
              total_count: 1,
              has_more: false,
            };
          },
        };
      }
      return { ok: true, status: 200, async json() { return {}; } };
    },
  });

  app.elements.titleInput.value = 'Loose handrail';
  app.elements.locationInput.value = 'Stairs';
  app.elements.prioritySelect.value = 'High';

  const photoFile = new File([new Uint8Array([5, 6, 7, 8])], 'handrail.jpg', {
    type: 'image/jpeg',
  });
  app.elements.reportPhotoInput.files = [photoFile];
  app.elements.reportPhotoInput.dispatchEvent('change');

  app.elements.reportForm.dispatchEvent({ type: 'submit' });
  await app.flushAsync(15);

  assert.equal(app.SiteInspect.outbox.count(app.outboxScope), 1);
  const queued = app.SiteInspect.outbox.list(app.outboxScope)[0];
  assert.equal(queued.kind, 'photos');
  assert.equal(queued.defectId, 42);
  assert.equal(queued.mediaKeys.length, 1);

  const savedMedia = await app.SiteInspect.mediaStore.load(queued.mediaKeys[0]);
  assert.ok(savedMedia);
  assert.equal(savedMedia.name, 'handrail.jpg');
  assert.ok(savedMedia.blob);

  assert.equal(app.elements.offlineOutboxBar.hidden, false);
  assert.equal(app.elements.offlineOutboxBar.classList.contains('is-hidden'), false);
  assert.equal(app.elements.titleInput.value, '');
});

test('app.js flushOutbox resumes partial multi-photo replay on window online without recreating defect', async () => {
  const app = await loadAppRegister({
    onLine: false,
    fetchImpl: async () => {
      throw new TypeError('Failed to fetch');
    },
  });

  await app.SiteInspect.mediaStore.save('m-1', {
    name: 'p1.jpg',
    type: 'image/jpeg',
    blob: new File([new Uint8Array([1])], 'p1.jpg', { type: 'image/jpeg' }),
  });
  await app.SiteInspect.mediaStore.save('m-2', {
    name: 'p2.jpg',
    type: 'image/jpeg',
    blob: new File([new Uint8Array([2])], 'p2.jpg', { type: 'image/jpeg' }),
  });

  const item = app.SiteInspect.outbox.add(app.outboxScope, {
    kind: 'defect',
    label: 'New defect "Multi photo"',
    url: '/api/defects',
    method: 'POST',
    body: { title: 'Multi photo', location: 'Roof', priority: 'Medium', category: 'General' },
    mediaKeys: ['m-1', 'm-2'],
  });

  let photoAttempt = 0;
  app.navigatorMock.onLine = true;
  app.fetchCalls.length = 0;
  app.setFetchImpl(async (url, init) => {
    if (url === '/api/defects' && init.method === 'POST') {
      return {
        ok: true,
        status: 201,
        async json() {
          return { defect: { id: 88, title: 'Multi photo', location: 'Roof', status: 'Open', priority: 'Medium' } };
        },
      };
    }
    if (url === '/api/defects/88/photos' && init.method === 'POST') {
      photoAttempt++;
      if (photoAttempt === 2) {
        throw new TypeError('Failed to fetch');
      }
      return {
        ok: true,
        status: 201,
        async json() {
          return { photo: { id: 600 + photoAttempt, filename: `p${photoAttempt}.jpg`, size_bytes: 1, url: `/api/defects/88/photos/${600 + photoAttempt}` } };
        },
      };
    }
    if (String(url).startsWith('/api/defects?')) {
      return {
        ok: true,
        status: 200,
        async json() {
          return { defects: [], summary: { total: 1, open: 1 }, locations: [], total_count: 1, has_more: false };
        },
      };
    }
    return { ok: true, status: 200, async json() { return { summary: { total: 1, open: 1 } }; } };
  });

  app.dispatchWindowEvent('online');
  await app.flushAsync(15);

  // First photo succeeded and was cleaned up; second photo failed transiently and stayed queued.
  assert.equal(await app.SiteInspect.mediaStore.load('m-1'), null);
  assert.ok(await app.SiteInspect.mediaStore.load('m-2'));
  const midOutbox = app.SiteInspect.outbox.list(app.outboxScope);
  assert.equal(midOutbox.length, 1);
  assert.equal(midOutbox[0].defectCreatedId, 88);
  assert.deepEqual(midOutbox[0].mediaKeys, ['m-2']);

  // Trigger window 'online' again: should upload only m-2 and NOT POST /api/defects again.
  app.fetchCalls.length = 0;
  app.dispatchWindowEvent('online');
  await app.flushAsync(15);

  const defectPosts = app.fetchCalls.filter((c) => c.url === '/api/defects' && c.init.method === 'POST');
  assert.equal(defectPosts.length, 0);
  const resumedPhotoPosts = app.fetchCalls.filter(
    (c) => c.url === '/api/defects/88/photos' && c.init.method === 'POST'
  );
  assert.equal(resumedPhotoPosts.length, 1);
  assert.equal(resumedPhotoPosts[0].init.headers['X-Idempotency-Key'], `${item.clientRequestId}:m-2`);
  assert.equal(await app.SiteInspect.mediaStore.load('m-2'), null);
  assert.equal(app.SiteInspect.outbox.count(app.outboxScope), 0);
});

test('app.js omits duplicate row status badge for inspectors but keeps it for contractors', async () => {
  const sampleDefect = {
    id: 10,
    title: 'Exposed wiring',
    location: 'Basement',
    priority: 'High',
    category: 'General',
    status: 'In progress',
    assignee: 'Bob',
    due_date: '',
    photo_count: 0,
    floor_plan_id: 0,
  };

  const makeFetch = () => async (url) => {
    if (url === '/api/users') {
      return { ok: true, status: 200, async json() { return { users: [] }; } };
    }
    if (String(url).startsWith('/api/defects?')) {
      return {
        ok: true,
        status: 200,
        async json() {
          return {
            defects: [sampleDefect],
            summary: { total: 1, open: 0, in_progress: 1 },
            locations: ['Basement'],
            total_count: 1,
            has_more: false,
          };
        },
      };
    }
    return { ok: true, status: 200, async json() { return {}; } };
  };

  const inspectorApp = await loadAppRegister({
    userDataset: { userRole: 'inspector', userName: 'Alex', userUsername: 'alex' },
    fetchImpl: makeFetch(),
  });
  const inspectorRow = inspectorApp.elements.tbody.children[0];
  assert.equal(inspectorRow.querySelector('.status-badge'), null);
  assert.ok(inspectorRow.querySelector('.status-select'));

  const contractorApp = await loadAppRegister({
    userDataset: { userRole: 'contractor', userName: 'Bob', userUsername: 'bob' },
    fetchImpl: makeFetch(),
  });
  const contractorRow = contractorApp.elements.tbody.children[0];
  const contractorBadge = contractorRow.querySelector('.status-badge');
  assert.ok(contractorBadge);
  assert.equal(contractorBadge.textContent, 'In progress');
  assert.equal(contractorRow.querySelector('.status-select'), null);
});

test('app.js secondary filter drawer tracks active count, resets, and auto-opens on deep links', async () => {
  const defaultApp = await loadAppRegister({ onLine: true });
  const toggle = defaultApp.elements.filterDrawerToggle;
  const drawer = defaultApp.elements.filterExtraControls;

  assert.equal(toggle.textContent, 'Filters');
  assert.equal(toggle.classList.contains('is-active'), false);
  assert.equal(drawer.classList.contains('is-open'), false);
  assert.equal(toggle.getAttribute('aria-expanded'), 'false');

  toggle.click();
  assert.equal(drawer.classList.contains('is-open'), true);
  assert.equal(toggle.classList.contains('is-active'), true);
  assert.equal(toggle.getAttribute('aria-expanded'), 'true');

  defaultApp.elements.filterPriority.value = 'High';
  defaultApp.elements.filterPriority.dispatchEvent('change');
  await defaultApp.flushAsync();
  assert.equal(toggle.textContent, 'Filters (1)');
  assert.equal(toggle.classList.contains('is-active'), true);

  defaultApp.elements.filterSort.value = 'due_asc';
  defaultApp.elements.filterSort.dispatchEvent('change');
  await defaultApp.flushAsync();
  assert.equal(toggle.textContent, 'Filters (2)');

  // Closing the drawer while secondary filters remain active keeps is-active and count.
  toggle.click();
  assert.equal(drawer.classList.contains('is-open'), false);
  assert.equal(toggle.getAttribute('aria-expanded'), 'false');
  assert.equal(toggle.classList.contains('is-active'), true);
  assert.equal(toggle.textContent, 'Filters (2)');

  // Resetting all filters clears the active count and inactive state when closed.
  defaultApp.elements.filterClear.click();
  await defaultApp.flushAsync();
  assert.equal(toggle.textContent, 'Filters');
  assert.equal(toggle.classList.contains('is-active'), false);

  // Deep links with secondary filters auto-open the drawer and display the count.
  const deepLinkedApp = await loadAppRegister({
    onLine: true,
    search: '?category=Plumbing&sort=due_asc',
  });
  assert.equal(deepLinkedApp.elements.filterExtraControls.classList.contains('is-open'), true);
  assert.equal(deepLinkedApp.elements.filterDrawerToggle.textContent, 'Filters (2)');
  assert.equal(deepLinkedApp.elements.filterDrawerToggle.classList.contains('is-active'), true);
  assert.equal(deepLinkedApp.elements.filterDrawerToggle.getAttribute('aria-expanded'), 'true');
});

async function loadFloorPlans(options = {}) {
  const local = createMockLocalStorage();
  const documentListeners = new Map();
  const windowListeners = new Map();
  const elementsById = new Map();

  function makeClassList(initial = []) {
    const set = new Set(initial);
    return {
      add(...cls) {
        for (const c of cls) if (c) set.add(String(c));
      },
      remove(...cls) {
        for (const c of cls) set.delete(String(c));
      },
      toggle(c, force) {
        const key = String(c);
        if (force !== undefined) {
          if (force) set.add(key);
          else set.delete(key);
          return Boolean(force);
        }
        if (set.has(key)) {
          set.delete(key);
          return false;
        }
        set.add(key);
        return true;
      },
      contains(c) {
        return set.has(String(c));
      },
    };
  }

  class MockElement {
    constructor(tagName = 'div', opts = {}) {
      this.nodeType = 1;
      this.tagName = String(tagName).toUpperCase();
      this.id = opts.id || '';
      this.type = opts.type || '';
      this.value = opts.value || '';
      this.disabled = Boolean(opts.disabled);
      this.open = false;
      this.textContent = '';
      this.alt = '';
      this.src = '';
      this.title = '';
      this.naturalWidth = opts.naturalWidth || 0;
      this.naturalHeight = opts.naturalHeight || 0;
      this.offsetWidth = opts.offsetWidth || 0;
      this.offsetHeight = opts.offsetHeight || 0;
      this.dataset = {};
      this.children = [];
      this.classList = makeClassList(opts.classes || []);
      this._attrs = new Map();
      this._listeners = new Map();
      this._rect = opts.rect || { left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0 };
      const styleMap = new Map();
      this.style = {
        transform: '',
        left: '',
        top: '',
        setProperty(k, v) {
          styleMap.set(k, String(v));
        },
        getPropertyValue(k) {
          return styleMap.get(k) || '';
        },
      };
      if (this.id) {
        elementsById.set(this.id, this);
      }
    }

    getBoundingClientRect() {
      return this._rect;
    }

    setAttribute(name, val) {
      this._attrs.set(name, String(val));
      if (name === 'src') this.src = String(val);
    }

    getAttribute(name) {
      if (name === 'src') return this.src || null;
      return this._attrs.has(name) ? this._attrs.get(name) : null;
    }

    removeAttribute(name) {
      this._attrs.delete(name);
      if (name === 'src') this.src = '';
    }

    appendChild(node) {
      if (node && node.nodeType === 11) {
        for (const child of node.children.slice()) {
          this.appendChild(child);
        }
        node.children = [];
        return node;
      }
      this.children.push(node);
      return node;
    }

    replaceChildren(...nodes) {
      this.children = [];
      for (const n of nodes) {
        if (n) this.appendChild(n);
      }
    }

    remove() {}

    closest() {
      return null;
    }

    addEventListener(type, fn) {
      if (!this._listeners.has(type)) this._listeners.set(type, []);
      this._listeners.get(type).push(fn);
    }

    dispatchEvent(eventOrType) {
      const evt = typeof eventOrType === 'string' ? { type: eventOrType } : Object.assign({}, eventOrType);
      if (!evt.target) evt.target = this;
      if (typeof evt.preventDefault !== 'function') evt.preventDefault = () => {};
      if (typeof evt.stopPropagation !== 'function') evt.stopPropagation = () => {};
      const list = this._listeners.get(evt.type) || [];
      for (const fn of list) {
        fn.call(this, evt);
      }
    }

    click() {
      if (this.disabled) return;
      this.dispatchEvent('click');
    }
  }

  const viewportRect = options.viewportRect || { left: 0, top: 0, right: 800, bottom: 600, width: 800, height: 600 };

  const planList = new MockElement('div', { id: 'fp-plan-list' });
  const canvasViewport = new MockElement('div', { id: 'fp-canvas-viewport', rect: viewportRect });
  const canvasStage = new MockElement('div', { id: 'fp-canvas-stage', classes: ['is-hidden'] });
  const canvasEmpty = new MockElement('div', { id: 'fp-canvas-empty' });
  const canvasMeta = new MockElement('div', { id: 'fp-canvas-meta', classes: ['is-hidden'] });
  const imageWrapper = new MockElement('div', { id: 'fp-image-wrapper' });
  const planImage = new MockElement('img', { id: 'fp-plan-image' });
  const pinsLayer = new MockElement('div', { id: 'fp-pins-layer' });
  const zoomOutBtn = new MockElement('button', { id: 'fp-zoom-out' });
  const zoomInBtn = new MockElement('button', { id: 'fp-zoom-in' });
  const zoomResetBtn = new MockElement('button', { id: 'fp-zoom-reset' });
  const zoomLevelEl = new MockElement('span', { id: 'fp-zoom-level' });
  const plansCountEl = new MockElement('span', { id: 'fp-plans-count' });
  const activePlanNameEl = new MockElement('span', { id: 'fp-active-plan-name' });
  const activePlanStatsEl = new MockElement('span', { id: 'fp-active-plan-stats' });
  const unpinnedSelect = new MockElement('select', { id: 'fp-unpinned-select' });

  const documentMock = {
    body: { dataset: { userRole: 'inspector', userUsername: 'alex' } },
    getElementById(id) {
      return elementsById.get(id) || null;
    },
    querySelector(selector) {
      if (selector === 'meta[name="csrf-token"]') {
        return { getAttribute: (name) => (name === 'content' ? 'csrf-test-token' : null) };
      }
      return null;
    },
    createElement(tag) {
      return new MockElement(tag);
    },
    createDocumentFragment() {
      return {
        nodeType: 11,
        children: [],
        appendChild(node) {
          this.children.push(node);
          return node;
        },
      };
    },
    addEventListener(type, fn) {
      if (!documentListeners.has(type)) documentListeners.set(type, []);
      documentListeners.get(type).push(fn);
    },
  };

  const windowObj = {
    localStorage: local.storage,
    setTimeout,
    location: { href: 'https://siteinspect.test/floor-plans', search: '' },
    history: { replaceState() {} },
    addEventListener(type, fn) {
      if (!windowListeners.has(type)) windowListeners.set(type, []);
      windowListeners.get(type).push(fn);
    },
  };
  windowObj.window = windowObj;

  const plansPayload = options.plans || [
    {
      id: 1,
      name: 'Architectural Sheet A1',
      level: 'Level 1',
      source_type: 'image',
      image_url: '/api/floor-plans/1/image',
    },
  ];
  const defectsPayload = options.defects || [];

  const fetchMock = async (url) => {
    if (url === '/api/users') {
      return { ok: true, status: 200, async json() { return { users: [] }; } };
    }
    if (url === '/api/floor-plans') {
      return { ok: true, status: 200, async json() { return { floor_plans: plansPayload }; } };
    }
    if (String(url).startsWith('/api/defects')) {
      return { ok: true, status: 200, async json() { return { defects: defectsPayload }; } };
    }
    return { ok: true, status: 200, async json() { return {}; } };
  };

  const sandbox = {
    window: windowObj,
    document: documentMock,
    navigator: { onLine: true },
    fetch: fetchMock,
    FormData: class FakeFormData {},
    URL,
    URLSearchParams,
    Date,
    Math,
    JSON,
    Promise,
    Error,
    Number,
    String,
    Array,
    Object,
    Set,
    Map,
  };

  vm.runInNewContext(floorPlansSource, sandbox, { filename: FLOOR_PLANS_JS_PATH });
  await flushAsyncTasks(8);

  return {
    elements: {
      planList,
      canvasViewport,
      canvasStage,
      canvasEmpty,
      canvasMeta,
      imageWrapper,
      planImage,
      pinsLayer,
      zoomOutBtn,
      zoomInBtn,
      zoomResetBtn,
      zoomLevelEl,
      plansCountEl,
      activePlanNameEl,
      activePlanStatsEl,
      unpinnedSelect,
    },
    triggerImageLoad(width, height) {
      planImage.naturalWidth = width;
      planImage.naturalHeight = height;
      planImage.offsetWidth = width;
      planImage.offsetHeight = height;
      planImage.dispatchEvent('load');
    },
  };
}

test('floor_plans.js Fit and zoom-out allow large drawings below 40% down to dynamic min zoom', async () => {
  const fp = await loadFloorPlans({
    viewportRect: { left: 0, top: 0, right: 800, bottom: 600, width: 800, height: 600 },
  });
  const {
    canvasViewport,
    canvasStage,
    pinsLayer,
    zoomOutBtn,
    zoomInBtn,
    zoomResetBtn,
    zoomLevelEl,
  } = fp.elements;

  // Simulate a large 4000x3000 floor plan loading in an 800x600 viewport.
  // Available area is (800 - 64) x (600 - 64) = 736 x 536 -> fitScale = 536 / 3000 ≈ 0.1787 (~18%).
  fp.triggerImageLoad(4000, 3000);

  assert.equal(zoomLevelEl.textContent, '18%');
  assert.match(canvasStage.style.transform, /scale\(0\.1787\)/);
  assert.equal(zoomOutBtn.disabled, false);
  assert.equal(zoomInBtn.disabled, false);
  // Pin inverse scale should exceed the old 1.3 cap so pins remain legible when zoomed far out.
  const pinScale = Number(pinsLayer.style.getPropertyValue('--pin-scale'));
  assert.ok(pinScale > 1.3 && pinScale <= 3.5, `expected --pin-scale in (1.3, 3.5], got ${pinScale}`);

  // Clicking zoom-out steps smoothly below 40% down toward getMinZoom() (0.1787 * 0.5 ≈ 0.0893 -> 9%).
  zoomOutBtn.click();
  assert.equal(zoomLevelEl.textContent, '14%');
  assert.equal(zoomOutBtn.disabled, false);

  for (let i = 0; i < 6; i++) {
    zoomOutBtn.click();
  }
  assert.equal(zoomLevelEl.textContent, '9%');
  assert.equal(zoomOutBtn.disabled, true);
  assert.equal(zoomInBtn.disabled, false);

  // Clicking zoom-in restores zoom upward and re-enables zoom-out.
  zoomInBtn.click();
  assert.equal(zoomLevelEl.textContent, '11%');
  assert.equal(zoomOutBtn.disabled, false);

  // Wheel and keyboard '-' also zoom below 40% without clamping to 40%.
  zoomResetBtn.click();
  assert.equal(zoomLevelEl.textContent, '18%');

  canvasViewport.dispatchEvent({
    type: 'wheel',
    deltaY: 120,
    clientX: 400,
    clientY: 300,
  });
  assert.equal(zoomLevelEl.textContent, '16%');

  canvasViewport.dispatchEvent({ type: 'keydown', key: '-' });
  assert.equal(zoomLevelEl.textContent, '12%');

  canvasViewport.dispatchEvent({ type: 'keydown', key: '0' });
  assert.equal(zoomLevelEl.textContent, '18%');
});
