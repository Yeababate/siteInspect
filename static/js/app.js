(() => {
  'use strict';

  const STATUSES = ['Open', 'In progress', 'Ready for review', 'Resolved'];
  const MAX_PHOTO_BYTES = 20 * 1024 * 1024;
  const ALLOWED_PHOTO_TYPES = new Set(['image/jpeg', 'image/png', 'image/webp']);
  const TOAST_DURATION_MS = 3500;
  const MAX_TOASTS = 4;

  // ---------------------------------------------------------------------------
  // 1. Overview Completion Progress (index.html)
  // ---------------------------------------------------------------------------
  const overviewProgress = document.getElementById('overview-progress');
  const overviewCompletionLabel = document.getElementById('overview-completion-label');

  if (overviewProgress) {
    const total = Number(overviewProgress.dataset.total || 0);
    const resolved = Number(overviewProgress.dataset.resolved || 0);
    const pct = total > 0 ? Math.min(100, Math.max(0, Math.round((resolved / total) * 100))) : 0;
    overviewProgress.value = pct;
    if (overviewCompletionLabel) {
      overviewCompletionLabel.textContent =
        total > 0
          ? pct + '% resolved (' + resolved + ' of ' + total + ')'
          : 'No defects recorded yet';
    }
  }

  // ---------------------------------------------------------------------------
  // 7. Toast Notifications (available on both pages)
  // ---------------------------------------------------------------------------
  const toastRegion = document.getElementById('toast-region');

  function getSharedHelpers() {
    return typeof window !== 'undefined' && window.SiteInspect ? window.SiteInspect : null;
  }

  function showToast(message, tone) {
    const sharedHelpers = getSharedHelpers();
    if (sharedHelpers && typeof sharedHelpers.showToast === 'function') {
      sharedHelpers.showToast(message, tone);
      return;
    }
    if (!toastRegion || !message) return;
    const safeTone = tone === 'success' || tone === 'error' ? tone : 'info';

    while (toastRegion.children.length >= MAX_TOASTS) {
      toastRegion.firstElementChild.remove();
    }

    const toast = document.createElement('div');
    toast.className = 'toast toast-' + safeTone;
    toast.setAttribute('role', safeTone === 'error' ? 'alert' : 'status');
    toast.textContent = message;
    toastRegion.appendChild(toast);

    window.setTimeout(() => {
      if (toast.parentNode) {
        toast.remove();
      }
    }, TOAST_DURATION_MS);
  }

  function getBrowserTimeZone() {
    try {
      const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
      return typeof tz === 'string' && tz.trim() ? tz.trim() : '';
    } catch (_) {
      return '';
    }
  }

  const browserTimeZone = getBrowserTimeZone();
  if (browserTimeZone) {
    const overviewExportLinks = document.querySelectorAll('a[href^="/api/defects/export.pdf"]');
    for (const link of overviewExportLinks) {
      if (link.id === 'export-pdf') continue;
      try {
        const url = new URL(link.getAttribute('href'), window.location.origin);
        url.searchParams.set('tz', browserTimeZone);
        link.setAttribute('href', url.pathname + url.search);
      } catch (_) {
        // Keep original href if URL parsing fails.
      }
    }
  }

  // ---------------------------------------------------------------------------
  // Defect Register Page (defects.html)
  // ---------------------------------------------------------------------------
  const tbody = document.getElementById('defects-tbody');
  if (!tbody) {
    return;
  }

  const shared = getSharedHelpers();
  const csrfMeta = document.querySelector('meta[name="csrf-token"]');
  const csrfToken = csrfMeta ? csrfMeta.getAttribute('content') || '' : '';

  const userRole = ((document.body && document.body.dataset.userRole) || 'inspector').toLowerCase();
  const userDisplayName = (document.body && document.body.dataset.userName) || '';
  const userUsername = (document.body && document.body.dataset.userUsername) || '';
  const isInspector = userRole === 'admin' || userRole === 'inspector';
  const isContractor = userRole === 'contractor';
  const isViewer = userRole === 'viewer';

  const registerMain = document.querySelector('main.register');
  const registerHeading = document.getElementById('register-heading');
  const registerContent = document.getElementById('register-content');
  const createDefectModal = document.getElementById('create-defect-modal');
  const reportPanel = document.getElementById('report-panel');
  const toggleReportBtn = document.getElementById('toggle-report');
  const reportBackBtn = document.getElementById('report-back');
  const reportCancelBtn = document.getElementById('report-cancel');
  const filterDrawerToggle = document.getElementById('filter-drawer-toggle');
  const filterExtraControls = document.getElementById('filter-extra-controls');
  const reportForm =
    document.getElementById('report-form') || document.getElementById('defect-form');
  const reportSubmit = document.getElementById('report-submit');
  const reportPhotoDropzone = document.getElementById('report-photo-dropzone');
  const reportPhotoInput = document.getElementById('report-photo-input');
  const reportCameraInput = document.getElementById('report-camera-input');
  const reportPhotoPreviews = document.getElementById('report-photo-previews');
  const reportUploadProgressWrap = document.getElementById('report-upload-progress-wrap');
  const reportUploadProgressLabel = document.getElementById('report-upload-progress-label');
  const reportUploadProgressPct = document.getElementById('report-upload-progress-pct');
  const reportUploadProgress = document.getElementById('report-upload-progress');
  const reportDraftBanner = document.getElementById('report-draft-banner');
  const reportDraftDiscard = document.getElementById('report-draft-discard');
  const formError = document.getElementById('form-error');
  const statusBanner =
    document.getElementById('status-banner') || document.getElementById('feedback-banner');
  const offlineOutboxBar = document.getElementById('offline-outbox-bar');
  const offlineOutboxText = document.getElementById('offline-outbox-text');
  const offlineOutboxSync = document.getElementById('offline-outbox-sync');
  const offlineOutboxClear = document.getElementById('offline-outbox-clear');

  const statusTabs = Array.from(document.querySelectorAll('.status-tab[data-status-filter]'));
  const tableView = document.getElementById('table-view');
  const bulkActionBar = document.getElementById('bulk-action-bar');
  const bulkSelectAll = document.getElementById('bulk-select-all');
  const bulkSelectedCount = document.getElementById('bulk-selected-count');
  const bulkClearBtn = document.getElementById('bulk-clear-btn');
  const bulkStatusBtns = Array.from(document.querySelectorAll('.bulk-status-btn[data-bulk-status]'));
  const registerPagination = document.getElementById('register-pagination');
  const registerPaginationStatus = document.getElementById('register-pagination-status');
  const registerLoadMore = document.getElementById('register-load-more');

  const filterForm = document.getElementById('filter-form');
  const filterQ = document.getElementById('filter-q');
  const filterStatus = document.getElementById('filter-status');
  const filterPriority = document.getElementById('filter-priority');
  const filterCategory = document.getElementById('filter-category');
  const filterLocation = document.getElementById('filter-location');
  const filterSort = document.getElementById('filter-sort');
  const filterOverdue = document.getElementById('filter-overdue');
  const filterAssignedMe = document.getElementById('filter-assigned-me');
  const filterClear = document.getElementById('filter-clear');
  const exportMenu = document.getElementById('export-menu');
  const exportPdfLink = document.getElementById('export-pdf');
  const exportCsvLink = document.getElementById('export-csv');
  const exportPrintLink = document.getElementById('export-print');
  const registerNote = document.getElementById('register-note');
  const reportAssignee = document.getElementById('assignee');

  const summaryTotal =
    document.querySelector('[data-summary-total]') || document.getElementById('stat-total');
  const summaryOpen =
    document.querySelector('[data-summary-open]') || document.getElementById('stat-open');
  const summaryInProgress =
    document.querySelector('[data-summary-in-progress]') ||
    document.getElementById('stat-in-progress');
  const summaryReadyForReview =
    document.querySelector('[data-summary-ready-for-review]') ||
    document.getElementById('stat-ready-for-review');
  const summaryResolved =
    document.querySelector('[data-summary-resolved]') || document.getElementById('stat-resolved');
  const summaryHighOpen =
    document.querySelector('[data-summary-high-open]') || document.getElementById('stat-high-open');
  const summaryOverdue =
    document.querySelector('[data-summary-overdue]') || document.getElementById('stat-overdue');
  const summaryHighOpenCard = document.querySelector('[data-summary-high-open-card]');
  const summaryOverdueCard = document.querySelector('[data-summary-overdue-card]');

  const editDialog = document.getElementById('edit-dialog');
  const editForm = document.getElementById('edit-form');
  const editRef = document.getElementById('edit-ref');
  const editOverdueBadge = document.getElementById('edit-overdue-badge');
  const editTitle = document.getElementById('edit-title');
  const editLocation = document.getElementById('edit-location');
  const editCategory = document.getElementById('edit-category');
  const editPriority = document.getElementById('edit-priority');
  const editStatus = document.getElementById('edit-status');
  const editAssignee = document.getElementById('edit-assignee');
  const editDueDate = document.getElementById('edit-due-date');
  const editDescription = document.getElementById('edit-description');
  const editError = document.getElementById('edit-error');
  const editSave = document.getElementById('edit-save');
  const editCancel = document.getElementById('edit-cancel');
  const editClose = document.getElementById('edit-close');

  const modalRoleActions = document.getElementById('modal-role-actions');
  const roleActionStatus = document.getElementById('role-action-status');
  const roleActionHint = document.getElementById('role-action-hint');
  const roleActionNote = document.getElementById('role-action-note');
  const actionStartWork = document.getElementById('action-start-work');
  const actionSubmitReview = document.getElementById('action-submit-review');
  const actionVerifyResolve = document.getElementById('action-verify-resolve');
  const actionReopenReject = document.getElementById('action-reopen-reject');

  const photosCount = document.getElementById('photos-count');
  const modalTabs = Array.from(document.querySelectorAll('.modal-tab[data-modal-tab]'));
  const modalTabPanels = Array.from(document.querySelectorAll('.modal-tab-panel[data-modal-panel]'));
  const modalTabPhotosCount = document.getElementById('modal-tab-photos-count');
  const modalTabActivityCount = document.getElementById('modal-tab-activity-count');
  const photosError = document.getElementById('photos-error');
  const photoUploadForm =
    document.getElementById('photo-upload-form') || document.getElementById('photo-form');
  const photoDropzone = document.getElementById('photo-dropzone');
  const photoSelectedName = document.getElementById('photo-selected-name');
  const photoInput = document.getElementById('photo-input');
  const editCameraLabel = document.getElementById('edit-camera-label');
  const editCameraInput = document.getElementById('edit-camera-input');
  const photoUploadBtn = document.getElementById('photo-upload-btn');
  const photoUploadProgressWrap = document.getElementById('photo-upload-progress-wrap');
  const photoUploadProgressLabel = document.getElementById('photo-upload-progress-label');
  const photoUploadProgressPct = document.getElementById('photo-upload-progress-pct');
  const photoUploadProgress = document.getElementById('photo-upload-progress');
  const photosGallery =
    document.getElementById('photos-gallery') || document.getElementById('photo-list');

  const lightboxDialog = document.getElementById('lightbox-dialog');
  const lightboxImg = document.getElementById('lightbox-img');
  const lightboxCaption = document.getElementById('lightbox-caption');
  const lightboxClose = document.getElementById('lightbox-close');

  const notesError = document.getElementById('notes-error');
  const notesTimeline =
    document.getElementById('notes-timeline') || document.getElementById('notes-list');
  const noteForm = document.getElementById('note-form');
  const noteAuthor = document.getElementById('note-author');
  const noteBody = document.getElementById('note-body');
  const noteSubmit = document.getElementById('note-submit');

  const pinCardError = document.getElementById('pin-card-error');
  const pinCardUnpinned = document.getElementById('pin-card-unpinned');
  const pinOnPlanLink = document.getElementById('pin-on-plan-link');
  const pinCardPinned = document.getElementById('pin-card-pinned');
  const pinMiniPreviewImg = document.getElementById('pin-mini-preview-img');
  const pinMiniDot = document.getElementById('pin-mini-dot');
  const pinCardPlanName = document.getElementById('pin-card-plan-name');
  const pinCardPlanLevel = document.getElementById('pin-card-plan-level');
  const viewOnPlanLink = document.getElementById('view-on-plan-link');
  const unpinDefectBtn = document.getElementById('unpin-defect-btn');

  const deleteDialog = document.getElementById('delete-dialog');
  const deleteTarget = document.getElementById('delete-target');
  const deleteError = document.getElementById('delete-error');
  const deleteConfirm = document.getElementById('delete-confirm');
  const deleteCancel = document.getElementById('delete-cancel');
  const deleteClose = document.getElementById('delete-close');

  const defectsById = new Map();
  const floorPlansById = new Map();
  const selectedDefectIds = new Set();
  let pendingPhotoRetryDefectId = null;
  const pageLimit = 100;
  const CREATE_DRAFT_KEY = 'defect_create';
  const FALLBACK_DRAFT_PREFIX = 'siteinspect_draft:';
  const projectSwitcherEl = document.getElementById('project-switcher');
  const offlineScope =
    (userUsername || 'anon') +
    ':' +
    ((projectSwitcherEl && projectSwitcherEl.value) || 'default');
  const SNAPSHOT_KEY = 'defects:' + offlineScope;
  const OUTBOX_SCOPE = 'defects:' + offlineScope;
  let teamUsers = [];
  let allLoadedDefects = [];
  let currentOffset = 0;
  let totalMatchingCount = 0;
  let hasMoreDefects = false;
  let isLoadingMore = false;
  let isFlushingOutbox = false;
  let assignedToMeOnly = false;
  let floorPlansLoaded = false;
  let reportPhotoQueue = [];
  let reportPhotoSeq = 0;
  let mediaKeySeq = 0;
  const STORAGE_FULL_ERROR_MSG =
    'Unable to queue offline change — browser storage is full or unavailable.';
  const PHOTO_QUEUE_UNAVAILABLE_MSG =
    'Offline photo queue is unavailable or full. Keep this dialog open or remove photos before saving offline.';
  let bannerTimer = null;
  let searchTimer = null;
  let activeController = null;
  let loadSeq = 0;
  let modalLoadSeq = 0;
  let editingId = null;
  let deletingId = null;
  let handledInitialHash = false;

  function formatRef(id) {
    if (shared && typeof shared.formatRef === 'function') {
      return shared.formatRef(id);
    }
    return '#' + String(id).padStart(3, '0');
  }

  function formatBytes(bytes) {
    if (shared && typeof shared.formatBytes === 'function') {
      return shared.formatBytes(bytes);
    }
    const n = Number(bytes) || 0;
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / (1024 * 1024)).toFixed(1) + ' MB';
  }

  function photoCountLabel(count) {
    const n = Number(count) || 0;
    return n === 1 ? '1 photo' : n + ' photos';
  }

  function isSafePhotoURL(url) {
    return typeof url === 'string' && url.startsWith('/api/defects/');
  }

  const OFFLINE_ERROR_MSG =
    (shared && shared.OFFLINE_ERROR_MSG) ||
    'Connection lost — your notes are still here. Check your signal and tap again to retry.';

  function isNetworkError(err) {
    if (shared && typeof shared.isNetworkError === 'function') {
      return shared.isNetworkError(err);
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

  const draftStore =
    shared && shared.draftStore
      ? shared.draftStore
      : {
          save(key, data) {
            if (!key || typeof window === 'undefined') return false;
            try {
              window.localStorage.setItem(FALLBACK_DRAFT_PREFIX + key, JSON.stringify(data));
              return true;
            } catch (_) {
              return false;
            }
          },
          load(key) {
            if (!key || typeof window === 'undefined') return null;
            try {
              const raw = window.localStorage.getItem(FALLBACK_DRAFT_PREFIX + key);
              return raw === null ? null : JSON.parse(raw);
            } catch (_) {
              return null;
            }
          },
          clear(key) {
            if (!key || typeof window === 'undefined') return false;
            try {
              window.localStorage.removeItem(FALLBACK_DRAFT_PREFIX + key);
              return true;
            } catch (_) {
              return false;
            }
          },
        };

  function uploadWithProgress(url, formData, options) {
    if (shared && typeof shared.uploadWithProgress === 'function') {
      return shared.uploadWithProgress(url, formData, options);
    }
    return apiFetch(url, {
      method: 'POST',
      body: formData,
      signal: options && options.signal,
    });
  }

  function setUploadProgressState(ui, visible, labelText, percent) {
    if (!ui || !ui.wrap) return;
    ui.wrap.classList.toggle('is-hidden', !visible);
    if (!visible) {
      if (ui.label) ui.label.textContent = ui.defaultLabel;
      if (ui.pct) ui.pct.textContent = '0%';
      if (ui.bar) ui.bar.value = 0;
      return;
    }
    const clamped = Math.min(100, Math.max(0, Math.round(Number(percent) || 0)));
    if (ui.label && labelText) ui.label.textContent = labelText;
    if (ui.pct) ui.pct.textContent = clamped + '%';
    if (ui.bar) ui.bar.value = clamped;
  }

  const reportProgressUI = {
    wrap: reportUploadProgressWrap,
    label: reportUploadProgressLabel,
    pct: reportUploadProgressPct,
    bar: reportUploadProgress,
    defaultLabel: 'Uploading photos…',
  };

  const photoProgressUI = {
    wrap: photoUploadProgressWrap,
    label: photoUploadProgressLabel,
    pct: photoUploadProgressPct,
    bar: photoUploadProgress,
    defaultLabel: 'Uploading photo…',
  };

  function decodeImageElement(file) {
    return new Promise((resolve, reject) => {
      const url = URL.createObjectURL(file);
      const img = new Image();
      img.onload = () => {
        resolve({
          source: img,
          width: img.naturalWidth || img.width,
          height: img.naturalHeight || img.height,
          cleanup: () => URL.revokeObjectURL(url),
        });
      };
      img.onerror = () => {
        URL.revokeObjectURL(url);
        reject(new Error('Image decode failed'));
      };
      img.src = url;
    });
  }

  async function compressImageFile(file, maxDim = 1600, quality = 0.82) {
    if (!file || !(file instanceof Blob) || typeof document === 'undefined') {
      return file;
    }
    const mime = (file.type || '').toLowerCase();
    if (!ALLOWED_PHOTO_TYPES.has(mime)) {
      return file;
    }

    let decoded = null;
    try {
      if (typeof createImageBitmap === 'function') {
        try {
          const bitmap = await createImageBitmap(file);
          decoded = {
            source: bitmap,
            width: bitmap.width,
            height: bitmap.height,
            cleanup: () => {
              if (typeof bitmap.close === 'function') bitmap.close();
            },
          };
        } catch (_) {
          decoded = await decodeImageElement(file);
        }
      } else {
        decoded = await decodeImageElement(file);
      }

      if (!decoded || !decoded.width || !decoded.height) {
        return file;
      }

      const longest = Math.max(decoded.width, decoded.height);
      if (longest <= maxDim && file.size <= 400 * 1024) {
        return file;
      }

      const scale = longest > maxDim ? maxDim / longest : 1;
      const targetW = Math.max(1, Math.round(decoded.width * scale));
      const targetH = Math.max(1, Math.round(decoded.height * scale));

      const canvas = document.createElement('canvas');
      canvas.width = targetW;
      canvas.height = targetH;
      const ctx = canvas.getContext('2d');
      if (!ctx || typeof canvas.toBlob !== 'function') {
        return file;
      }

      ctx.fillStyle = '#ffffff';
      ctx.fillRect(0, 0, targetW, targetH);
      ctx.drawImage(decoded.source, 0, 0, targetW, targetH);

      const blob = await new Promise((resolve) => {
        canvas.toBlob((result) => resolve(result), 'image/jpeg', quality);
      });

      if (!blob || blob.size === 0 || blob.size >= file.size) {
        return file;
      }

      const baseName = (file.name || 'photo').replace(/\.[^.]+$/, '');
      const outName = baseName + '.jpg';
      if (typeof File === 'function') {
        return new File([blob], outName, {
          type: 'image/jpeg',
          lastModified: file.lastModified || Date.now(),
        });
      }
      blob.name = outName;
      return blob;
    } catch (_) {
      return file;
    } finally {
      if (decoded && typeof decoded.cleanup === 'function') {
        decoded.cleanup();
      }
    }
  }

  function validatePhotoFile(file) {
    if (!file) {
      return 'Select a JPEG, PNG, or WebP image to upload.';
    }
    if (!ALLOWED_PHOTO_TYPES.has(file.type)) {
      return (file.name || 'File') + ': only JPEG, PNG, or WebP images are allowed.';
    }
    if (file.size <= 0) {
      return (file.name || 'File') + ' is empty.';
    }
    if (file.size > MAX_PHOTO_BYTES) {
      return (file.name || 'File') + ' exceeds the 20 MiB size limit.';
    }
    return null;
  }

  function showInlineError(el, message) {
    if (!el) return;
    if (!message) {
      el.textContent = '';
      el.classList.add('is-hidden');
      return;
    }
    el.textContent = message;
    el.classList.remove('is-hidden');
  }

  function showBanner(message, variant, options) {
    if (!statusBanner) return;
    const opts = options || {};
    if (bannerTimer) {
      window.clearTimeout(bannerTimer);
      bannerTimer = null;
    }
    statusBanner.textContent = message;
    statusBanner.classList.remove('is-hidden', 'is-error', 'is-success');
    if (variant === 'error') {
      statusBanner.classList.add('is-error');
    } else if (variant === 'success') {
      statusBanner.classList.add('is-success');
    }
    if (variant !== 'error' && !opts.persistent) {
      bannerTimer = window.setTimeout(() => {
        statusBanner.classList.add('is-hidden');
        statusBanner.textContent = '';
      }, 4000);
    }
  }

  function getSnapshotStore() {
    return shared && shared.snapshotStore ? shared.snapshotStore : null;
  }

  function getOutboxStore() {
    return shared && shared.outbox ? shared.outbox : null;
  }

  function formatShortTime(ts) {
    if (shared && typeof shared.formatShortTime === 'function') {
      return shared.formatShortTime(ts);
    }
    if (!ts) return '';
    try {
      return new Date(ts).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    } catch (_) {
      return '';
    }
  }

  function getOutboxItems() {
    const store = getOutboxStore();
    if (!store) return [];
    if (typeof store.list === 'function') return store.list(OUTBOX_SCOPE) || [];
    if (typeof store.load === 'function') return store.load(OUTBOX_SCOPE) || [];
    if (typeof store.getAll === 'function') return store.getAll(OUTBOX_SCOPE) || [];
    return [];
  }

  function getOutboxCount() {
    const store = getOutboxStore();
    if (!store) return 0;
    if (typeof store.count === 'function') return Number(store.count(OUTBOX_SCOPE)) || 0;
    return getOutboxItems().length;
  }

  function getMediaStore() {
    return shared && shared.mediaStore ? shared.mediaStore : null;
  }

  function createClientRequestId() {
    if (shared && typeof shared.clientRequestId === 'function') {
      const id = shared.clientRequestId();
      if (id) return id;
    }
    if (shared && typeof shared.createClientRequestId === 'function') {
      const id = shared.createClientRequestId();
      if (id) return id;
    }
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
      return crypto.randomUUID();
    }
    return 'req-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 10);
  }

  function generateMediaKey() {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
      return 'media-' + crypto.randomUUID();
    }
    return (
      'media-' +
      Date.now().toString(36) +
      '-' +
      ++mediaKeySeq +
      '-' +
      Math.random().toString(36).slice(2, 7)
    );
  }

  async function getMediaRecord(mediaKey) {
    const mediaStore = getMediaStore();
    if (!mediaStore || !mediaKey) return null;
    try {
      if (typeof mediaStore.get === 'function') {
        return await mediaStore.get(mediaKey);
      }
      if (typeof mediaStore.load === 'function') {
        return await mediaStore.load(mediaKey);
      }
    } catch (_) {
      return null;
    }
    return null;
  }

  async function removeMediaRecord(mediaKey) {
    const mediaStore = getMediaStore();
    if (!mediaStore || !mediaKey) return false;
    try {
      if (typeof mediaStore.remove === 'function') {
        return await mediaStore.remove(mediaKey);
      }
      if (typeof mediaStore.delete === 'function') {
        return await mediaStore.delete(mediaKey);
      }
      if (typeof mediaStore.del === 'function') {
        return await mediaStore.del(mediaKey);
      }
    } catch (_) {
      return false;
    }
    return false;
  }

  async function cleanupMediaKeys(mediaKeys) {
    if (!Array.isArray(mediaKeys) || mediaKeys.length === 0) return;
    await Promise.all(mediaKeys.map((key) => removeMediaRecord(key)));
  }

  async function persistQueuedPhotos(files) {
    const list = Array.from(files || []).filter(Boolean);
    const mediaStore = getMediaStore();
    if (!mediaStore || typeof mediaStore.save !== 'function') {
      return { mediaKeys: [], failedToPersist: list.length };
    }

    const mediaKeys = [];
    let failedToPersist = 0;

    for (const file of list) {
      let uploadFile = file;
      try {
        uploadFile = await compressImageFile(file);
      } catch (_) {
        uploadFile = file;
      }
      const mediaKey = generateMediaKey();
      const record = {
        id: mediaKey,
        name: (uploadFile && uploadFile.name) || (file && file.name) || 'photo.jpg',
        type: (uploadFile && uploadFile.type) || (file && file.type) || 'image/jpeg',
        blob: uploadFile,
      };
      let saved = false;
      try {
        const res = await mediaStore.save(mediaKey, record);
        saved = res !== false;
      } catch (_) {
        saved = false;
      }
      if (saved) {
        mediaKeys.push(mediaKey);
      } else {
        failedToPersist++;
      }
    }

    return { mediaKeys, failedToPersist };
  }

  function addOutboxItem(item) {
    const store = getOutboxStore();
    if (!store || !item || typeof item !== 'object') return null;
    const entry = Object.assign({}, item);
    if (!entry.clientRequestId) {
      entry.clientRequestId = createClientRequestId();
    }
    let saved = null;
    if (typeof store.add === 'function') {
      saved = store.add(OUTBOX_SCOPE, entry);
    } else if (typeof store.enqueue === 'function') {
      saved = store.enqueue(OUTBOX_SCOPE, entry);
    }
    return saved || null;
  }

  function updateOutboxItem(id, patch) {
    const store = getOutboxStore();
    if (!store || id === undefined || id === null || !patch || typeof patch !== 'object') {
      return null;
    }
    if (typeof store.update === 'function') {
      return store.update(OUTBOX_SCOPE, id, patch) || null;
    }
    const items = getOutboxItems();
    const existing = items.find((entry) => entry && entry.id === id);
    if (!existing) return null;
    const updated = Object.assign({}, existing, patch);
    if (typeof store.remove !== 'function' || typeof store.add !== 'function') {
      return null;
    }
    store.remove(OUTBOX_SCOPE, id);
    const readded = store.add(OUTBOX_SCOPE, updated);
    if (!readded) {
      store.add(OUTBOX_SCOPE, existing);
      return null;
    }
    return readded;
  }

  function removeOutboxItem(item) {
    const store = getOutboxStore();
    if (!store) return false;
    if (typeof store.remove === 'function' && item && item.id !== undefined) {
      return store.remove(OUTBOX_SCOPE, item.id);
    }
    if (typeof store.shift === 'function') {
      return store.shift(OUTBOX_SCOPE);
    }
    return false;
  }

  function clearOutboxItems() {
    const store = getOutboxStore();
    if (!store) return false;
    if (typeof store.clear === 'function') return store.clear(OUTBOX_SCOPE);
    return false;
  }

  function renderOutboxBar() {
    if (!offlineOutboxBar) return;
    const items = getOutboxItems();
    const count = items.length;
    if (count <= 0) {
      offlineOutboxBar.hidden = true;
      offlineOutboxBar.classList.add('is-hidden');
      offlineOutboxBar.classList.remove('is-error');
      if (offlineOutboxText) offlineOutboxText.textContent = '';
      return;
    }

    const failedItems = items.filter((item) => item && item.failed);
    if (failedItems.length > 0) {
      const failedSummary =
        failedItems.length === 1
          ? '1 queued change needs attention'
          : failedItems.length + ' queued changes need attention';
      const detail = failedItems
        .slice(0, 2)
        .map((item) =>
          item && item.error
            ? String(item.error)
            : item && item.label
              ? String(item.label)
              : ''
        )
        .filter(Boolean)
        .join('; ');
      const extraFailed =
        failedItems.length > 2 ? ' (+' + (failedItems.length - 2) + ' more)' : '';
      const pendingCount = count - failedItems.length;
      const pendingNote = pendingCount > 0 ? ' · ' + pendingCount + ' pending sync' : '';
      if (offlineOutboxText) {
        offlineOutboxText.textContent = detail
          ? failedSummary + ': ' + detail + extraFailed + pendingNote
          : failedSummary + pendingNote;
      }
      offlineOutboxBar.classList.add('is-error');
    } else {
      const summary = count === 1 ? '1 offline change queued' : count + ' offline changes queued';
      const preview = items
        .slice(0, 2)
        .map((item) => (item && item.label ? String(item.label) : ''))
        .filter(Boolean)
        .join(', ');
      const extra = items.length > 2 ? ' (+' + (items.length - 2) + ' more)' : '';
      if (offlineOutboxText) {
        offlineOutboxText.textContent = preview ? summary + ': ' + preview + extra : summary;
      }
      offlineOutboxBar.classList.remove('is-error');
    }

    offlineOutboxBar.hidden = false;
    offlineOutboxBar.classList.remove('is-hidden');
  }

  async function flushOutboxPhotos(item, defectId) {
    const remainingKeys = Array.isArray(item.mediaKeys) ? item.mediaKeys.slice() : [];
    if (remainingKeys.length === 0) return false;

    let uploadedAny = false;
    for (let i = 0; i < remainingKeys.length; i++) {
      const mediaKey = remainingKeys[i];
      const record = await getMediaRecord(mediaKey);
      if (!record || !record.blob) {
        const missingErr = new Error('Queued photo data is missing from local storage.');
        missingErr.status = 422;
        throw missingErr;
      }

      const formData = new FormData();
      formData.append('photo', record.blob, record.name || 'photo.jpg');
      const photoHeaders = item.clientRequestId
        ? { 'X-Idempotency-Key': item.clientRequestId + ':' + mediaKey }
        : {};

      await apiFetch('/api/defects/' + defectId + '/photos', {
        method: 'POST',
        body: formData,
        headers: photoHeaders,
      });

      uploadedAny = true;
      await removeMediaRecord(mediaKey);
      const nextKeys = remainingKeys.slice(i + 1);
      item.mediaKeys = nextKeys;
      updateOutboxItem(item.id, { mediaKeys: nextKeys });
    }

    return uploadedAny;
  }

  async function flushOutbox(options) {
    const opts = options || {};
    const manual = Boolean(opts.manual);
    const store = getOutboxStore();
    if (!store || isFlushingOutbox) return;
    const allItems = getOutboxItems().slice();
    if (allItems.length === 0) {
      renderOutboxBar();
      return;
    }

    const itemsToProcess = manual
      ? allItems
      : allItems.filter((item) => item && !item.failed);
    if (itemsToProcess.length === 0) {
      renderOutboxBar();
      return;
    }

    isFlushingOutbox = true;
    if (offlineOutboxSync) {
      offlineOutboxSync.disabled = true;
      offlineOutboxSync.textContent = 'Syncing…';
    }
    if (offlineOutboxClear) {
      offlineOutboxClear.disabled = true;
    }

    let syncedCount = 0;
    let mutatedServer = false;
    try {
      for (let idx = 0; idx < itemsToProcess.length; idx++) {
        let item = itemsToProcess[idx];
        if (!item) continue;

        if (manual && item.failed) {
          const cleared = updateOutboxItem(item.id, { failed: false, error: '' });
          if (cleared) {
            item = cleared;
          } else {
            item = Object.assign({}, item, { failed: false, error: '' });
          }
          renderOutboxBar();
        }

        const headers = item.clientRequestId
          ? { 'X-Idempotency-Key': item.clientRequestId }
          : {};

        try {
          if (item.kind === 'defect') {
            let defectId = item.defectCreatedId;
            if (!defectId) {
              const res = await apiFetch(item.url || '/api/defects', {
                method: item.method || 'POST',
                body: item.body,
                headers,
              });
              defectId = res && res.defect && res.defect.id ? res.defect.id : null;
              if (!defectId) {
                const invalidErr = new Error('Server did not return a defect ID.');
                invalidErr.status = 500;
                throw invalidErr;
              }
              mutatedServer = true;
              item.defectCreatedId = defectId;
              updateOutboxItem(item.id, { defectCreatedId: defectId });
            }
            if (Array.isArray(item.mediaKeys) && item.mediaKeys.length > 0) {
              if (await flushOutboxPhotos(item, defectId)) {
                mutatedServer = true;
              }
            }
          } else if (item.kind === 'photos') {
            if (!item.defectId) {
              const invalidErr = new Error('Queued photo item is missing a target defect ID.');
              invalidErr.status = 422;
              throw invalidErr;
            }
            if (await flushOutboxPhotos(item, item.defectId)) {
              mutatedServer = true;
            }
          } else {
            await apiFetch(item.url, {
              method: item.method || 'POST',
              body: item.body,
              headers,
            });
            mutatedServer = true;
          }

          removeOutboxItem(item);
          syncedCount++;
          renderOutboxBar();
        } catch (err) {
          if (isNetworkError(err)) {
            showToast('Still offline — remaining changes will sync when reconnected.', 'info');
            break;
          }
          if (err && (err.status === 401 || err.status === 403)) {
            showToast(
              'Session expired or unauthorized — sign in again to sync queued changes.',
              'error'
            );
            break;
          }
          if (err && err.status >= 400 && err.status < 500) {
            const rejectMsg =
              (item && item.label ? item.label + ': ' : '') +
              ((err && err.message) || 'Rejected by server (' + err.status + ').');
            updateOutboxItem(item.id, { failed: true, error: rejectMsg });
            renderOutboxBar();
            showToast(rejectMsg, 'error');
            continue;
          }
          const errMsg = (err && err.message) || 'Sync interrupted — please retry.';
          showToast(errMsg, 'error');
          break;
        }
      }
    } finally {
      if (offlineOutboxSync) {
        offlineOutboxSync.disabled = false;
        offlineOutboxSync.textContent = 'Sync now';
      }
      if (offlineOutboxClear) {
        offlineOutboxClear.disabled = false;
      }
      isFlushingOutbox = false;
      renderOutboxBar();
    }

    if (syncedCount > 0 || mutatedServer) {
      await loadDefects();
      await refreshSummary();
    }
    if (syncedCount > 0) {
      showToast(
        'Synced ' + syncedCount + ' offline ' + (syncedCount === 1 ? 'change' : 'changes') + '.',
        'success'
      );
    }
  }

  // ---------------------------------------------------------------------------
  // 3. New Defect Modal (and Mobile Filters Drawer) + Local Draft Preservation
  // ---------------------------------------------------------------------------
  function getReportFormInputs() {
    return {
      titleInput: document.getElementById('title'),
      locationInput: document.getElementById('location'),
      priorityInput: document.getElementById('priority'),
      categoryInput: document.getElementById('category'),
      assigneeInput: document.getElementById('assignee'),
      dueDateInput: document.getElementById('due_date'),
      descriptionInput: document.getElementById('description'),
    };
  }

  function readCreateFormDraft() {
    const {
      titleInput,
      locationInput,
      priorityInput,
      categoryInput,
      assigneeInput,
      dueDateInput,
      descriptionInput,
    } = getReportFormInputs();
    return {
      title: titleInput ? titleInput.value : '',
      location: locationInput ? locationInput.value : '',
      priority: priorityInput ? priorityInput.value : 'Medium',
      category: categoryInput ? categoryInput.value : 'General',
      assignee: assigneeInput ? assigneeInput.value : '',
      due_date: dueDateInput ? dueDateInput.value : '',
      description: descriptionInput ? descriptionInput.value : '',
    };
  }

  function isCreateDraftNonEmpty(draft) {
    if (!draft || typeof draft !== 'object') return false;
    return Boolean(
      (draft.title && String(draft.title).trim()) ||
        (draft.location && String(draft.location).trim()) ||
        (draft.description && String(draft.description).trim()) ||
        (draft.due_date && String(draft.due_date).trim()) ||
        (draft.assignee && String(draft.assignee).trim()) ||
        (draft.category && draft.category !== 'General')
    );
  }

  function hasReportFormValues() {
    const {
      titleInput,
      locationInput,
      assigneeInput,
      dueDateInput,
      descriptionInput,
    } = getReportFormInputs();
    return Boolean(
      (titleInput && titleInput.value.trim()) ||
        (locationInput && locationInput.value.trim()) ||
        (descriptionInput && descriptionInput.value.trim()) ||
        (dueDateInput && dueDateInput.value.trim()) ||
        (assigneeInput && assigneeInput.value.trim())
    );
  }

  function setCreateDraftBannerVisible(visible) {
    if (!reportDraftBanner) return;
    reportDraftBanner.classList.toggle('is-hidden', !visible);
  }

  function saveCreateDraft() {
    if (!reportForm) return;
    const draft = readCreateFormDraft();
    if (isCreateDraftNonEmpty(draft)) {
      draftStore.save(CREATE_DRAFT_KEY, draft);
    } else {
      draftStore.clear(CREATE_DRAFT_KEY);
      setCreateDraftBannerVisible(false);
    }
  }

  function clearCreateDraft() {
    draftStore.clear(CREATE_DRAFT_KEY);
    setCreateDraftBannerVisible(false);
  }

  function restoreCreateDraft() {
    if (!reportForm || hasReportFormValues()) return;
    const draft = draftStore.load(CREATE_DRAFT_KEY);
    if (!isCreateDraftNonEmpty(draft)) return;

    const {
      titleInput,
      locationInput,
      priorityInput,
      categoryInput,
      assigneeInput,
      dueDateInput,
      descriptionInput,
    } = getReportFormInputs();

    if (titleInput && typeof draft.title === 'string') titleInput.value = draft.title;
    if (locationInput && typeof draft.location === 'string') locationInput.value = draft.location;
    if (priorityInput && typeof draft.priority === 'string') {
      const hasPrio = Array.from(priorityInput.options).some((o) => o.value === draft.priority);
      if (hasPrio) priorityInput.value = draft.priority;
    }
    if (categoryInput && typeof draft.category === 'string') {
      const hasCat = Array.from(categoryInput.options).some((o) => o.value === draft.category);
      if (hasCat) categoryInput.value = draft.category;
    }
    if (assigneeInput && typeof draft.assignee === 'string') {
      assigneeInput.dataset.initialValue = draft.assignee;
      if (teamUsers.length > 0) {
        populateAssigneeSelect(assigneeInput, teamUsers, draft.assignee);
      } else if (draft.assignee) {
        const hasOpt = Array.from(assigneeInput.options).some((o) => o.value === draft.assignee);
        if (!hasOpt) {
          const opt = document.createElement('option');
          opt.value = draft.assignee;
          opt.textContent = draft.assignee;
          assigneeInput.appendChild(opt);
        }
        assigneeInput.value = draft.assignee;
      } else {
        assigneeInput.value = '';
      }
    }
    if (dueDateInput && typeof draft.due_date === 'string') dueDateInput.value = draft.due_date;
    if (descriptionInput && typeof draft.description === 'string') {
      descriptionInput.value = draft.description;
    }

    setCreateDraftBannerVisible(true);
  }

  function discardCreateDraft() {
    clearCreateDraft();
    if (!reportForm) return;
    reportForm.reset();
    const { priorityInput, categoryInput, assigneeInput, titleInput } = getReportFormInputs();
    if (priorityInput) priorityInput.value = 'Medium';
    if (categoryInput) categoryInput.value = 'General';
    if (assigneeInput) {
      assigneeInput.value = '';
      delete assigneeInput.dataset.initialValue;
    }
    if (titleInput && createDefectModal && createDefectModal.open) {
      titleInput.focus();
    }
  }

  function clearReportHash() {
    if (
      window.location.hash === '#report-heading' &&
      window.history &&
      typeof window.history.replaceState === 'function'
    ) {
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
    }
  }

  function setReportPanelOpen(isOpen, shouldFocus) {
    if (createDefectModal) {
      if (isOpen) {
        restoreCreateDraft();
        if (!createDefectModal.open) {
          createDefectModal.showModal();
        }
        if (shouldFocus) {
          const titleInput = document.getElementById('title');
          if (titleInput) {
            titleInput.focus();
          }
        }
      } else {
        if (createDefectModal.open) {
          createDefectModal.close();
        }
        clearReportHash();
      }
      return;
    }

    if (!reportPanel) return;
    if (isOpen) {
      restoreCreateDraft();
    }
    reportPanel.classList.toggle('is-collapsed', !isOpen);
    if (registerMain) {
      registerMain.classList.toggle('is-reporting', isOpen);
    }
    if (registerHeading) {
      registerHeading.hidden = isOpen;
    }
    if (registerContent) {
      registerContent.hidden = isOpen;
    }
    if (toggleReportBtn) {
      toggleReportBtn.setAttribute('aria-expanded', isOpen ? 'true' : 'false');
    }
    if (!isOpen) {
      clearReportHash();
    }
    if (isOpen) {
      window.scrollTo({ top: 0 });
      if (shouldFocus) {
        const titleInput = document.getElementById('title');
        if (titleInput) {
          titleInput.focus();
        }
      }
    }
  }

  if (createDefectModal) {
    const hasServerError = createDefectModal.dataset.openOnLoad === 'true';
    const visibleFormError = createDefectModal.querySelector('.form-error:not(.is-hidden)');
    const hasFormError =
      hasServerError || Boolean(visibleFormError && visibleFormError.textContent.trim().length > 0);
    const openByHash = window.location.hash === '#report-heading';
    if (hasFormError || openByHash) {
      setReportPanelOpen(true, openByHash);
    }
    createDefectModal.addEventListener('click', (e) => {
      if (e.target === createDefectModal) {
        setReportPanelOpen(false, false);
      }
    });
    createDefectModal.addEventListener('close', () => {
      clearReportHash();
    });
  } else if (reportPanel) {
    const visibleFormError = reportPanel.querySelector('.form-error:not(.is-hidden)');
    const hasFormError = Boolean(
      visibleFormError && visibleFormError.textContent.trim().length > 0
    );
    const openByHash = window.location.hash === '#report-heading';
    if (!hasFormError && !openByHash) {
      setReportPanelOpen(false, false);
    } else {
      setReportPanelOpen(true, openByHash);
    }
  }

  if (toggleReportBtn && (createDefectModal || reportPanel)) {
    toggleReportBtn.addEventListener('click', () => {
      if (createDefectModal) {
        setReportPanelOpen(!createDefectModal.open, true);
      } else {
        const willOpen = reportPanel.classList.contains('is-collapsed');
        setReportPanelOpen(willOpen, willOpen);
      }
    });
  }

  if (filterDrawerToggle && filterExtraControls) {
    filterDrawerToggle.addEventListener('click', () => {
      const nextOpen = !filterExtraControls.classList.contains('is-open');
      filterExtraControls.classList.toggle('is-open', nextOpen);
      syncFilterDrawerButton();
    });
  }

  if (reportBackBtn) {
    reportBackBtn.addEventListener('click', () => {
      setReportPanelOpen(false, false);
    });
  }

  if (reportCancelBtn) {
    reportCancelBtn.addEventListener('click', () => {
      setReportPanelOpen(false, false);
    });
  }

  if (reportDraftDiscard) {
    reportDraftDiscard.addEventListener('click', () => {
      discardCreateDraft();
    });
  }

  if (reportForm) {
    const handleDraftChange = (e) => {
      if (e.target && e.target.type === 'file') return;
      saveCreateDraft();
    };
    reportForm.addEventListener('input', handleDraftChange);
    reportForm.addEventListener('change', handleDraftChange);
  }

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      if (exportMenu && exportMenu.open) {
        e.preventDefault();
        exportMenu.open = false;
        const trigger = exportMenu.querySelector('summary');
        if (trigger) trigger.focus();
        return;
      }
      if (!reportPanel || reportPanel.classList.contains('is-collapsed')) return;
      if (document.querySelector('dialog[open]')) return;
      e.preventDefault();
      setReportPanelOpen(false, false);
      if (toggleReportBtn) {
        toggleReportBtn.focus();
      }
      return;
    }

    if (e.defaultPrevented) return;
    if (document.querySelector('dialog[open]')) return;
    if (reportPanel && !reportPanel.classList.contains('is-collapsed')) return;

    const active = document.activeElement;
    if (active) {
      const tag = (active.tagName || '').toUpperCase();
      if (
        tag === 'INPUT' ||
        tag === 'TEXTAREA' ||
        tag === 'SELECT' ||
        active.isContentEditable
      ) {
        return;
      }
    }

    if (e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey) {
      if (filterQ) {
        e.preventDefault();
        filterQ.focus();
        if (typeof filterQ.select === 'function') {
          filterQ.select();
        }
      }
      return;
    }

    if (e.key === 'n' && !e.metaKey && !e.ctrlKey && !e.altKey) {
      if (isInspector && (createDefectModal || reportPanel)) {
        e.preventDefault();
        setReportPanelOpen(true, true);
      }
    }
  });

  window.addEventListener('hashchange', () => {
    if (window.location.hash === '#report-heading') {
      setReportPanelOpen(true, true);
    }
  });

  // ---------------------------------------------------------------------------
  // 4. Quick Status Pill Tabs
  // ---------------------------------------------------------------------------
  function syncStatusTabs(activeStatus) {
    const current = activeStatus || '';
    for (const tab of statusTabs) {
      const isActive = (tab.dataset.statusFilter || '') === current;
      tab.classList.toggle('is-active', isActive);
      tab.setAttribute('aria-pressed', isActive ? 'true' : 'false');
    }
  }

  for (const tab of statusTabs) {
    tab.addEventListener('click', () => {
      const nextStatus = tab.dataset.statusFilter || '';
      if (filterStatus) {
        filterStatus.value = nextStatus;
      }
      syncStatusTabs(nextStatus);
      updateExportLink();
      loadDefects();
    });
  }

  if (tableView) {
    tableView.hidden = false;
  }

  // ---------------------------------------------------------------------------
  // Summary & Filter Helpers
  // ---------------------------------------------------------------------------
  function renderSummary(summary) {
    if (!summary) return;
    if (summaryTotal) summaryTotal.textContent = String(summary.total ?? 0);
    if (summaryOpen) summaryOpen.textContent = String(summary.open ?? 0);
    if (summaryInProgress) summaryInProgress.textContent = String(summary.in_progress ?? 0);
    if (summaryReadyForReview) {
      summaryReadyForReview.textContent = String(summary.ready_for_review ?? 0);
    }
    if (summaryResolved) summaryResolved.textContent = String(summary.resolved ?? 0);

    const highOpen = Number(summary.high_open ?? 0);
    const overdue = Number(summary.overdue ?? 0);
    if (summaryHighOpen) summaryHighOpen.textContent = String(highOpen);
    if (summaryOverdue) summaryOverdue.textContent = String(overdue);
    if (summaryHighOpenCard) {
      summaryHighOpenCard.classList.toggle('stat-card-warn', highOpen > 0);
      summaryHighOpenCard.classList.toggle('is-alert', highOpen > 0);
    }
    if (summaryOverdueCard) {
      summaryOverdueCard.classList.toggle('stat-card-danger', overdue > 0);
      summaryOverdueCard.classList.toggle('is-alert', overdue > 0);
    }
  }

  function matchesCurrentUser(assignee) {
    const val = (assignee || '').trim().toLowerCase();
    if (!val) return false;
    const display = userDisplayName.trim().toLowerCase();
    const uname = userUsername.trim().toLowerCase();
    if (display && (val === display || val.includes(display))) return true;
    if (uname && (val === uname || val.includes(uname))) return true;
    return false;
  }

  function getVisibleDefects(list) {
    const items = Array.isArray(list) ? list : [];
    if (!assignedToMeOnly) return items;
    return items.filter((d) => matchesCurrentUser(d && d.assignee));
  }

  function syncAssignedMeButton() {
    if (!filterAssignedMe) return;
    filterAssignedMe.classList.toggle('is-active', assignedToMeOnly);
    filterAssignedMe.setAttribute('aria-pressed', assignedToMeOnly ? 'true' : 'false');
  }

  function hasActiveFilters() {
    const q = filterQ ? filterQ.value.trim() : '';
    const status = filterStatus ? filterStatus.value : '';
    const priority = filterPriority ? filterPriority.value : '';
    const category = filterCategory ? filterCategory.value : '';
    const location = filterLocation ? filterLocation.value : '';
    const sort = filterSort && filterSort.value && filterSort.value !== 'newest' ? filterSort.value : '';
    const overdue = filterOverdue ? filterOverdue.checked : false;
    return Boolean(q || status || priority || category || location || sort || overdue || assignedToMeOnly);
  }

  function buildFilterParams() {
    const params = new URLSearchParams();
    if (filterQ && filterQ.value.trim()) {
      params.set('q', filterQ.value.trim());
    }
    if (filterStatus && filterStatus.value) {
      params.set('status', filterStatus.value);
    }
    if (filterPriority && filterPriority.value) {
      params.set('priority', filterPriority.value);
    }
    if (filterCategory && filterCategory.value) {
      params.set('category', filterCategory.value);
    }
    if (filterLocation && filterLocation.value) {
      params.set('location', filterLocation.value);
    }
    if (filterSort && filterSort.value && filterSort.value !== 'newest') {
      params.set('sort', filterSort.value);
    }
    if (filterOverdue && filterOverdue.checked) {
      params.set('overdue', 'true');
    }
    if (assignedToMeOnly && userDisplayName.trim()) {
      params.set('assignee', userDisplayName.trim());
    }
    return params;
  }

  function syncFilterURLParams() {
    if (!window.history || typeof window.history.replaceState !== 'function') return;
    const params = buildFilterParams();
    if (assignedToMeOnly) {
      params.set('assigned_to_me', 'true');
    }
    const qs = params.toString();
    const hash = window.location.hash || '';
    const nextUrl = window.location.pathname + (qs ? '?' + qs : '') + hash;
    const currentUrl = window.location.pathname + window.location.search + hash;
    if (nextUrl !== currentUrl) {
      window.history.replaceState(null, '', nextUrl);
    }
  }

  function countActiveSecondaryFilters() {
    let count = 0;
    if (filterPriority && filterPriority.value) count++;
    if (filterCategory && filterCategory.value) count++;
    if (filterLocation && filterLocation.value) count++;
    if (filterSort && filterSort.value && filterSort.value !== 'newest') count++;
    return count;
  }

  function syncFilterDrawerButton() {
    if (!filterDrawerToggle) return;
    const count = countActiveSecondaryFilters();
    const isOpen = Boolean(
      filterExtraControls && filterExtraControls.classList.contains('is-open')
    );
    filterDrawerToggle.textContent = count > 0 ? 'Filters (' + count + ')' : 'Filters';
    filterDrawerToggle.classList.toggle('is-active', isOpen || count > 0);
    filterDrawerToggle.setAttribute('aria-expanded', isOpen ? 'true' : 'false');
  }

  function applyInitialFilterURLParams() {
    const params = new URLSearchParams(window.location.search);
    if (filterQ && params.has('q')) {
      filterQ.value = params.get('q') || '';
    }
    if (filterStatus && params.has('status')) {
      filterStatus.value = params.get('status') || '';
    }
    if (filterPriority && params.has('priority')) {
      filterPriority.value = params.get('priority') || '';
    }
    if (filterCategory && params.has('category')) {
      filterCategory.value = params.get('category') || '';
    }
    if (filterLocation && params.has('location')) {
      const initialLocation = (params.get('location') || '').trim();
      if (initialLocation) {
        const opt = document.createElement('option');
        opt.value = initialLocation;
        opt.textContent = initialLocation;
        filterLocation.appendChild(opt);
        filterLocation.value = initialLocation;
      }
    }
    if (filterSort && params.has('sort')) {
      const sortVal = params.get('sort') || 'newest';
      const hasSortOpt = Array.from(filterSort.options).some((opt) => opt.value === sortVal);
      filterSort.value = hasSortOpt ? sortVal : 'newest';
    }
    if (filterOverdue && params.has('overdue')) {
      filterOverdue.checked = params.get('overdue') === 'true';
    }
    if (params.get('assigned_to_me') === 'true') {
      assignedToMeOnly = true;
      syncAssignedMeButton();
    } else if (params.has('assignee') && matchesCurrentUser(params.get('assignee'))) {
      assignedToMeOnly = true;
      syncAssignedMeButton();
    }
    if (filterExtraControls && countActiveSecondaryFilters() > 0) {
      filterExtraControls.classList.add('is-open');
    }
    syncFilterDrawerButton();
  }

  function populateLocationOptions(locations, defects) {
    if (!filterLocation) return;
    const selected = filterLocation.value || '';
    const seen = new Set();
    let list = [];

    if (Array.isArray(locations)) {
      for (const raw of locations) {
        if (typeof raw !== 'string') continue;
        const loc = raw.trim();
        if (loc && !seen.has(loc)) {
          seen.add(loc);
          list.push(loc);
        }
      }
    } else if (Array.isArray(defects)) {
      for (const defect of defects) {
        if (!defect || typeof defect.location !== 'string') continue;
        const loc = defect.location.trim();
        if (loc && !seen.has(loc)) {
          seen.add(loc);
          list.push(loc);
        }
      }
      list.sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' }));
    }

    if (selected && !seen.has(selected)) {
      list.push(selected);
    }

    const fragment = document.createDocumentFragment();
    const allOpt = document.createElement('option');
    allOpt.value = '';
    allOpt.textContent = 'All locations';
    fragment.appendChild(allOpt);

    for (const loc of list) {
      const opt = document.createElement('option');
      opt.value = loc;
      opt.textContent = loc;
      fragment.appendChild(opt);
    }

    filterLocation.replaceChildren(fragment);
    filterLocation.value = selected;
  }

  function applyLocationFilter(location) {
    if (!filterLocation) return;
    const target = typeof location === 'string' ? location.trim() : '';
    if (!target) return;
    const nextValue = filterLocation.value === target ? '' : target;
    if (nextValue) {
      const hasOption = Array.from(filterLocation.options).some((opt) => opt.value === nextValue);
      if (!hasOption) {
        const opt = document.createElement('option');
        opt.value = nextValue;
        opt.textContent = nextValue;
        filterLocation.appendChild(opt);
      }
    }
    filterLocation.value = nextValue;
    syncFilterDrawerButton();
    loadDefects();
  }

  function buildFilterURL(offset) {
    const params = buildFilterParams();
    params.set('limit', String(pageLimit));
    params.set('offset', String(Math.max(0, Number(offset) || 0)));
    return '/api/defects?' + params.toString();
  }

  function updateExportLink() {
    const filterParams = buildFilterParams();
    const filterQs = filterParams.toString();

    if (exportPdfLink) {
      const pdfParams = buildFilterParams();
      const browserTZ = getBrowserTimeZone();
      if (browserTZ) {
        pdfParams.set('tz', browserTZ);
      }
      const pdfQs = pdfParams.toString();
      exportPdfLink.href = pdfQs ? '/api/defects/export.pdf?' + pdfQs : '/api/defects/export.pdf';
    }
    if (exportCsvLink) {
      exportCsvLink.href = filterQs ? '/api/defects/export.csv?' + filterQs : '/api/defects/export.csv';
    }
    if (exportPrintLink) {
      exportPrintLink.href = filterQs ? '/reports/print?' + filterQs : '/reports/print';
    }
  }

  if (exportMenu) {
    document.addEventListener('click', (e) => {
      if (exportMenu.open && !exportMenu.contains(e.target)) {
        exportMenu.open = false;
      }
    });
    const exportMenuItems = exportMenu.querySelectorAll('.export-menu-item');
    for (const item of exportMenuItems) {
      item.addEventListener('click', () => {
        exportMenu.open = false;
      });
    }
  }

  function formatTeamUserLabel(user) {
    const name = (user && user.display_name ? String(user.display_name) : '').trim();
    if (!name) return '';
    const trade = (user && user.trade ? String(user.trade) : '').trim();
    const rawRole = (user && user.role ? String(user.role) : '').trim();
    const roleLabel = rawRole ? rawRole.charAt(0).toUpperCase() + rawRole.slice(1) : '';
    const hint = trade ? (roleLabel ? trade + ' · ' + roleLabel : trade) : roleLabel;
    return hint ? name + ' (' + hint + ')' : name;
  }

  function populateAssigneeSelect(selectEl, users, desiredValue) {
    if (!selectEl || selectEl.tagName !== 'SELECT') return;
    const current = desiredValue !== undefined ? String(desiredValue || '') : String(selectEl.value || '');
    const seen = new Set();
    const fragment = document.createDocumentFragment();

    const unassignedOpt = document.createElement('option');
    unassignedOpt.value = '';
    unassignedOpt.textContent = 'Unassigned';
    fragment.appendChild(unassignedOpt);

    for (const user of Array.isArray(users) ? users : []) {
      if (!user || user.active === false) continue;
      const val = (user.display_name || '').trim();
      if (!val || seen.has(val)) continue;
      seen.add(val);
      const opt = document.createElement('option');
      opt.value = val;
      opt.textContent = formatTeamUserLabel(user);
      fragment.appendChild(opt);
    }

    if (current && !seen.has(current)) {
      const legacyOpt = document.createElement('option');
      legacyOpt.value = current;
      legacyOpt.textContent = current;
      fragment.appendChild(legacyOpt);
    }

    selectEl.replaceChildren(fragment);
    selectEl.value = current;
  }

  async function loadTeamUsers() {
    try {
      const data = await apiFetch('/api/users');
      teamUsers = (data && Array.isArray(data.users) ? data.users : []).filter(
        (u) => u && u.active !== false && u.display_name
      );
      if (reportAssignee) {
        const initialVal = reportAssignee.value || reportAssignee.dataset.initialValue || '';
        populateAssigneeSelect(reportAssignee, teamUsers, initialVal);
      }
      if (editAssignee) {
        const activeDefect = editingId !== null ? defectsById.get(editingId) : null;
        const currentVal = activeDefect ? activeDefect.assignee || '' : editAssignee.value || '';
        populateAssigneeSelect(editAssignee, teamUsers, currentVal);
      }
    } catch (_) {
      // Non-fatal: assignee selects keep Unassigned and any existing values.
    }
  }

  function updateRegisterNote(count) {
    if (!registerNote) return;
    const noun = count === 1 ? 'defect' : 'defects';
    if (hasActiveFilters()) {
      registerNote.textContent = count + ' matching';
    } else {
      registerNote.textContent = count + ' ' + noun;
    }
  }

  async function apiFetch(url, options) {
    if (shared && typeof shared.apiFetch === 'function') {
      return shared.apiFetch(url, options);
    }
    const opts = options || {};
    const method = (opts.method || 'GET').toUpperCase();
    const isFormData = typeof FormData !== 'undefined' && opts.body instanceof FormData;
    const headers = Object.assign({ Accept: 'application/json' }, opts.headers || {});

    if (method === 'POST' || method === 'PATCH' || method === 'PUT') {
      if (!isFormData) {
        headers['Content-Type'] = 'application/json';
      }
      if (csrfToken) {
        headers['X-CSRF-Token'] = csrfToken;
      }
    } else if (method === 'DELETE') {
      if (csrfToken) {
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

    if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      const offlineErr = new Error(OFFLINE_ERROR_MSG);
      offlineErr.isNetworkError = true;
      throw offlineErr;
    }

    let response;
    try {
      response = await fetch(url, fetchOpts);
    } catch (fetchErr) {
      if (fetchErr && fetchErr.name === 'AbortError') {
        throw fetchErr;
      }
      const netErr = new Error(OFFLINE_ERROR_MSG);
      netErr.isNetworkError = true;
      netErr.cause = fetchErr;
      throw netErr;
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
      const msg =
        (payload && payload.error && payload.error.message) ||
        'Request failed (' + response.status + '). Please try again.';
      const err = new Error(msg);
      err.status = response.status;
      err.code = payload && payload.error ? payload.error.code : 'unknown_error';
      throw err;
    }

    return payload;
  }

  // ---------------------------------------------------------------------------
  // Table & Kanban Board Rendering
  // ---------------------------------------------------------------------------
  function syncBulkActionBar() {
    if (!isInspector || !bulkActionBar) return;

    const visibleCheckboxes = Array.from(tbody.querySelectorAll('.defect-select-cb'));
    let visibleChecked = 0;

    for (const cb of visibleCheckboxes) {
      const idNum = Number(cb.dataset.selectDefectId);
      const isChecked = Number.isInteger(idNum) && selectedDefectIds.has(idNum);
      cb.checked = isChecked;
      const row = cb.closest('tr');
      if (row) {
        row.classList.toggle('is-selected', isChecked);
      }
      if (isChecked) {
        visibleChecked++;
      }
    }

    const count = selectedDefectIds.size;
    const hasSelection = count > 0;
    bulkActionBar.hidden = !hasSelection;
    bulkActionBar.classList.toggle('is-hidden', !hasSelection);

    if (bulkSelectedCount) {
      bulkSelectedCount.textContent = count + ' selected';
    }

    if (bulkSelectAll) {
      const visibleTotal = visibleCheckboxes.length;
      if (visibleTotal === 0 || visibleChecked === 0) {
        bulkSelectAll.checked = false;
        bulkSelectAll.indeterminate = false;
      } else if (visibleChecked === visibleTotal) {
        bulkSelectAll.checked = true;
        bulkSelectAll.indeterminate = false;
      } else {
        bulkSelectAll.checked = false;
        bulkSelectAll.indeterminate = true;
      }
    }
  }

  function resetAllFilters() {
    if (searchTimer) {
      window.clearTimeout(searchTimer);
      searchTimer = null;
    }
    if (filterQ) filterQ.value = '';
    if (filterStatus) filterStatus.value = '';
    if (filterPriority) filterPriority.value = '';
    if (filterCategory) filterCategory.value = '';
    if (filterLocation) filterLocation.value = '';
    if (filterSort) filterSort.value = 'newest';
    if (filterOverdue) filterOverdue.checked = false;
    assignedToMeOnly = false;
    syncAssignedMeButton();
    syncStatusTabs('');
    syncFilterDrawerButton();
    loadDefects();
  }

  function createEmptyRow(filtered) {
    const tr = document.createElement('tr');
    const td = document.createElement('td');
    td.colSpan = 2;
    td.className = 'empty-cell';
    if (filtered) {
      const wrap = document.createElement('div');
      wrap.className = 'empty-state-inline';

      const msg = document.createElement('p');
      msg.className = 'empty-state-message';
      msg.textContent = 'No defects match your current filters.';
      wrap.appendChild(msg);

      const resetBtn = document.createElement('button');
      resetBtn.type = 'button';
      resetBtn.className = 'button-secondary action-btn empty-reset-btn';
      resetBtn.textContent = 'Clear all filters';
      resetBtn.addEventListener('click', () => {
        resetAllFilters();
      });
      wrap.appendChild(resetBtn);

      td.appendChild(wrap);
    } else {
      td.textContent = isInspector
        ? 'No defects yet. Select Report defect to add your first observation.'
        : 'No defects recorded yet.';
    }
    tr.appendChild(td);
    return tr;
  }

  function appendMetaSep(parent) {
    const sep = document.createElement('span');
    sep.className = 'meta-sep';
    sep.setAttribute('aria-hidden', 'true');
    sep.textContent = '·';
    parent.appendChild(sep);
  }

  function createDefectRow(defect) {
    const tr = document.createElement('tr');
    tr.id = 'defect-' + defect.id;
    tr.className = 'defect-row is-clickable';
    tr.dataset.defectId = String(defect.id);
    tr.addEventListener('click', (e) => {
      const targetEl = e.target instanceof Element ? e.target : e.target && e.target.parentElement;
      if (targetEl && targetEl.closest('button, a, select, input, textarea, label')) {
        return;
      }
      openEditDialog(defect.id);
    });

    const defectTd = document.createElement('td');
    defectTd.className = 'cell-defect';

    // Line 1: Select checkbox (inspector) + Reference + Title + Status pill + Priority badge + Overdue pill
    const line1 = document.createElement('div');
    line1.className = 'defect-row-line1';

    if (isInspector) {
      const idNum = Number(defect.id);
      const selectCb = document.createElement('input');
      selectCb.type = 'checkbox';
      selectCb.className = 'defect-select-cb';
      selectCb.dataset.selectDefectId = String(defect.id);
      selectCb.checked = selectedDefectIds.has(idNum);
      selectCb.setAttribute('aria-label', 'Select defect ' + formatRef(defect.id));
      selectCb.addEventListener('click', (e) => {
        e.stopPropagation();
      });
      selectCb.addEventListener('change', () => {
        if (selectCb.checked) {
          selectedDefectIds.add(idNum);
        } else {
          selectedDefectIds.delete(idNum);
        }
        tr.classList.toggle('is-selected', selectCb.checked);
        syncBulkActionBar();
      });
      tr.classList.toggle('is-selected', selectCb.checked);
      line1.appendChild(selectCb);
    }

    const refSpan = document.createElement('span');
    refSpan.className = 'reference';
    refSpan.textContent = formatRef(defect.id);
    line1.appendChild(refSpan);

    const titleBtn = document.createElement('button');
    titleBtn.type = 'button';
    titleBtn.className = 'obs-title obs-title-btn';
    titleBtn.textContent = defect.title;
    titleBtn.addEventListener('click', () => {
      openEditDialog(defect.id);
    });
    line1.appendChild(titleBtn);

    if (!isInspector) {
      const statusBadge = document.createElement('span');
      statusBadge.className = 'status-badge';
      statusBadge.dataset.status = defect.status || 'Open';
      statusBadge.textContent = defect.status || 'Open';
      line1.appendChild(statusBadge);
    }

    const prioBadge = document.createElement('span');
    prioBadge.className = 'badge';
    prioBadge.dataset.priority = defect.priority;
    prioBadge.textContent = defect.priority;
    line1.appendChild(prioBadge);

    if (defect.overdue) {
      const overduePill = document.createElement('span');
      overduePill.className = 'overdue-pill overdue-badge';
      overduePill.textContent = 'Overdue';
      line1.appendChild(overduePill);
    }

    defectTd.appendChild(line1);

    // Line 2: Compact muted metadata (Trade · Location · Assignee · Due date · Photos · Pin)
    const metaRow = document.createElement('div');
    metaRow.className = 'defect-row-meta';

    const category = defect.category || 'General';
    const tradeSpan = document.createElement('span');
    tradeSpan.className = 'meta-trade';
    tradeSpan.dataset.category = category;
    tradeSpan.textContent = category;
    metaRow.appendChild(tradeSpan);

    if (defect.location) {
      appendMetaSep(metaRow);
      const locBtn = document.createElement('button');
      locBtn.type = 'button';
      const isLocActive = Boolean(filterLocation && filterLocation.value === defect.location);
      locBtn.className = isLocActive ? 'location-filter-btn is-active' : 'location-filter-btn';
      locBtn.textContent = defect.location;
      locBtn.title = isLocActive
        ? 'Clear location filter (' + defect.location + ')'
        : 'Filter by ' + defect.location;
      locBtn.setAttribute(
        'aria-label',
        isLocActive
          ? 'Clear location filter for ' + defect.location
          : 'Filter defects by location ' + defect.location
      );
      locBtn.setAttribute('aria-pressed', isLocActive ? 'true' : 'false');
      locBtn.addEventListener('click', () => {
        applyLocationFilter(defect.location);
      });
      metaRow.appendChild(locBtn);
    }

    if (defect.assignee) {
      appendMetaSep(metaRow);
      const assigneeSpan = document.createElement('span');
      assigneeSpan.className = 'meta-assignee';
      assigneeSpan.textContent = defect.assignee;
      metaRow.appendChild(assigneeSpan);
    }

    if (defect.due_date) {
      appendMetaSep(metaRow);
      const dueSpan = document.createElement('span');
      dueSpan.className = 'meta-due';
      dueSpan.textContent = 'Due ' + defect.due_date;
      metaRow.appendChild(dueSpan);
    }

    const photoCount = Number(defect.photo_count || 0);
    if (photoCount > 0) {
      appendMetaSep(metaRow);
      const photoPill = document.createElement('button');
      photoPill.type = 'button';
      photoPill.className = 'photo-pill photo-pill-btn';
      photoPill.dataset.photoCount = String(photoCount);
      photoPill.textContent = photoCountLabel(photoCount);
      photoPill.setAttribute(
        'aria-label',
        'View ' + photoCountLabel(photoCount) + ' for defect ' + formatRef(defect.id)
      );
      photoPill.addEventListener('click', () => {
        openEditDialog(defect.id, { focusPhotos: true });
      });
      metaRow.appendChild(photoPill);
    }

    if (photoCount === 0 && Number(defect.floor_plan_id) > 0) {
      appendMetaSep(metaRow);
      const pinPill = document.createElement('a');
      pinPill.className = 'pin-pill';
      pinPill.href = '/floor-plans?plan=' + defect.floor_plan_id + '&defect=' + defect.id;
      pinPill.textContent = 'Pinned';
      pinPill.setAttribute('aria-label', 'View defect ' + formatRef(defect.id) + ' on floor plan');
      metaRow.appendChild(pinPill);
    }

    defectTd.appendChild(metaRow);
    tr.appendChild(defectTd);

    // Compact actions column
    const actionsTd = document.createElement('td');
    actionsTd.className = 'cell-actions';
    const actionGroup = document.createElement('div');
    actionGroup.className = 'row-actions';

    if (isInspector) {
      const statusSelect = document.createElement('select');
      statusSelect.className = 'status-select';
      statusSelect.dataset.status = defect.status;
      statusSelect.setAttribute('aria-label', 'Status for defect ' + formatRef(defect.id));
      for (const s of STATUSES) {
        const opt = document.createElement('option');
        opt.value = s;
        opt.textContent = s;
        if (s === defect.status) {
          opt.selected = true;
        }
        statusSelect.appendChild(opt);
      }
      statusSelect.addEventListener('change', () => {
        handleStatusChange(defect.id, statusSelect);
      });
      actionGroup.appendChild(statusSelect);
    }

    const editBtn = document.createElement('button');
    editBtn.type = 'button';
    editBtn.className = 'action-btn action-edit';
    editBtn.textContent = isInspector ? 'Details' : isContractor ? 'Fix' : 'View';
    editBtn.setAttribute('aria-label', 'Open details for defect ' + formatRef(defect.id));
    editBtn.addEventListener('click', () => {
      openEditDialog(defect.id);
    });
    actionGroup.appendChild(editBtn);

    if (isInspector) {
      const deleteBtn = document.createElement('button');
      deleteBtn.type = 'button';
      deleteBtn.className = 'action-btn action-delete';
      deleteBtn.textContent = 'Delete';
      deleteBtn.setAttribute('aria-label', 'Delete defect ' + formatRef(defect.id));
      deleteBtn.addEventListener('click', () => {
        openDeleteDialog(defect.id);
      });
      actionGroup.appendChild(deleteBtn);
    }

    actionsTd.appendChild(actionGroup);
    tr.appendChild(actionsTd);

    return tr;
  }

  function replaceDefectRow(defect) {
    defectsById.set(defect.id, defect);
    const idx = allLoadedDefects.findIndex((d) => Number(d.id) === Number(defect.id));
    if (idx >= 0) {
      allLoadedDefects[idx] = defect;
    }
    const existing = tbody.querySelector('tr[data-defect-id="' + defect.id + '"]');
    if (existing) {
      existing.replaceWith(createDefectRow(defect));
    }
    syncBulkActionBar();
  }

  function renderTable(defects) {
    defectsById.clear();
    const list = getVisibleDefects(defects);
    const visibleIds = new Set();
    const fragment = document.createDocumentFragment();
    if (list.length === 0) {
      fragment.appendChild(createEmptyRow(hasActiveFilters()));
    } else {
      for (const defect of list) {
        defectsById.set(defect.id, defect);
        visibleIds.add(Number(defect.id));
        fragment.appendChild(createDefectRow(defect));
      }
    }
    for (const defect of Array.isArray(defects) ? defects : []) {
      if (!defectsById.has(defect.id)) {
        defectsById.set(defect.id, defect);
      }
    }
    for (const id of Array.from(selectedDefectIds)) {
      if (!visibleIds.has(id)) {
        selectedDefectIds.delete(id);
      }
    }
    tbody.replaceChildren(fragment);
    syncBulkActionBar();
  }

  function appendTableRows(defects) {
    const list = getVisibleDefects(defects);
    if (list.length === 0) return;
    const emptyCell = tbody.querySelector('.empty-cell');
    if (emptyCell && emptyCell.parentElement) {
      emptyCell.parentElement.remove();
    }
    const fragment = document.createDocumentFragment();
    for (const defect of list) {
      fragment.appendChild(createDefectRow(defect));
    }
    tbody.appendChild(fragment);
    syncBulkActionBar();
  }

  function updatePaginationUI() {
    if (!registerPagination) return;
    const loadedCount = allLoadedDefects.length;
    const total = totalMatchingCount;
    const shouldShow = total > 0 && (hasMoreDefects || loadedCount > pageLimit || currentOffset > 0);
    registerPagination.classList.toggle('is-hidden', !shouldShow);
    if (!shouldShow) {
      if (registerPaginationStatus) registerPaginationStatus.textContent = '';
      if (registerLoadMore) registerLoadMore.classList.add('is-hidden');
      return;
    }
    if (registerPaginationStatus) {
      const noun = total === 1 ? 'defect' : 'defects';
      registerPaginationStatus.textContent = 'Showing ' + loadedCount + ' of ' + total + ' ' + noun;
    }
    if (registerLoadMore) {
      registerLoadMore.classList.toggle('is-hidden', !hasMoreDefects);
      registerLoadMore.disabled = isLoadingMore;
      registerLoadMore.textContent = isLoadingMore ? 'Loading…' : 'Load more defects';
    }
  }

  async function maybeHandleInitialHash() {
    if (handledInitialHash) return;
    handledInitialHash = true;
    const match = /^#defect-(\d+)$/.exec(window.location.hash || '');
    if (!match) return;
    const id = Number(match[1]);
    if (!Number.isInteger(id) || id <= 0) return;
    if (!defectsById.has(id)) {
      try {
        const data = await apiFetch('/api/defects/' + id);
        if (!data || !data.defect) return;
        defectsById.set(id, data.defect);
      } catch (_) {
        return;
      }
    }
    const row = document.getElementById('defect-' + id);
    if (row && tableView && !tableView.hidden) {
      row.scrollIntoView({ behavior: 'smooth', block: 'center' });
    }
    openEditDialog(id);
  }

  function filterAndSortCachedDefects(defects) {
    const list = Array.isArray(defects) ? defects.slice() : [];
    const q = filterQ ? filterQ.value.trim().toLowerCase() : '';
    const status = filterStatus ? filterStatus.value : '';
    const priority = filterPriority ? filterPriority.value : '';
    const category = filterCategory ? filterCategory.value : '';
    const location = filterLocation ? filterLocation.value : '';
    const overdueOnly = filterOverdue ? filterOverdue.checked : false;
    const sortKey = filterSort ? filterSort.value : 'newest';

    const filtered = list.filter((d) => {
      if (!d) return false;
      if (status && d.status !== status) return false;
      if (priority && d.priority !== priority) return false;
      if (category && (d.category || 'General') !== category) return false;
      if (location && (d.location || '') !== location) return false;
      if (overdueOnly && !d.overdue) return false;
      if (assignedToMeOnly && !matchesCurrentUser(d.assignee)) return false;
      if (q) {
        const haystack = [
          formatRef(d.id),
          d.title || '',
          d.location || '',
          d.assignee || '',
          d.description || '',
          d.category || '',
        ]
          .join(' ')
          .toLowerCase();
        if (!haystack.includes(q)) return false;
      }
      return true;
    });

    const priorityRank = { High: 3, Medium: 2, Low: 1 };
    const statusRank = { Open: 1, 'In progress': 2, 'Ready for review': 3, Resolved: 4 };

    filtered.sort((a, b) => {
      if (sortKey === 'oldest') {
        return Number(a.id || 0) - Number(b.id || 0);
      }
      if (sortKey === 'due_asc') {
        const ad = a.due_date || '';
        const bd = b.due_date || '';
        if (ad && bd && ad !== bd) return ad.localeCompare(bd);
        if (ad && !bd) return -1;
        if (!ad && bd) return 1;
        return Number(b.id || 0) - Number(a.id || 0);
      }
      if (sortKey === 'priority_desc') {
        const diff = (priorityRank[b.priority] || 0) - (priorityRank[a.priority] || 0);
        if (diff !== 0) return diff;
        return Number(b.id || 0) - Number(a.id || 0);
      }
      if (sortKey === 'status') {
        const diff = (statusRank[a.status] || 99) - (statusRank[b.status] || 99);
        if (diff !== 0) return diff;
        return Number(b.id || 0) - Number(a.id || 0);
      }
      return Number(b.id || 0) - Number(a.id || 0);
    });

    return filtered;
  }

  async function loadDefects(options) {
    const opts = options || {};
    const append = Boolean(opts.append);
    if (append && (isLoadingMore || !hasMoreDefects)) return;

    const seq = ++loadSeq;
    const requestOffset = append ? allLoadedDefects.length : 0;

    if (!append) {
      updateExportLink();
      syncFilterURLParams();
    } else {
      isLoadingMore = true;
      updatePaginationUI();
    }

    if (activeController) {
      activeController.abort();
    }
    activeController = new AbortController();

    try {
      const data = await apiFetch(buildFilterURL(requestOffset), {
        signal: activeController.signal,
      });
      if (seq !== loadSeq) return;
      const defects = Array.isArray(data && data.defects) ? data.defects : [];
      totalMatchingCount =
        typeof (data && data.total_count) === 'number'
          ? data.total_count
          : append
            ? requestOffset + defects.length
            : defects.length;
      hasMoreDefects = typeof (data && data.has_more) === 'boolean' ? data.has_more : false;

      if (append) {
        currentOffset = requestOffset;
        const newDefects = [];
        for (const defect of defects) {
          if (!defectsById.has(defect.id)) {
            defectsById.set(defect.id, defect);
            allLoadedDefects.push(defect);
            newDefects.push(defect);
          }
        }
        appendTableRows(newDefects);
      } else {
        currentOffset = 0;
        allLoadedDefects = defects.slice();
        populateLocationOptions(data && data.locations, defects);
        renderTable(defects);

        if (statusBanner && statusBanner.dataset.offlineSnapshot === 'true') {
          statusBanner.classList.add('is-hidden');
          statusBanner.textContent = '';
          delete statusBanner.dataset.offlineSnapshot;
        }

        const snapshotStore = getSnapshotStore();
        if (snapshotStore && (!hasActiveFilters() || !snapshotStore.load(SNAPSHOT_KEY))) {
          snapshotStore.save(SNAPSHOT_KEY, {
            defects: allLoadedDefects,
            summary: data && data.summary,
            locations: data && data.locations,
            total_count: totalMatchingCount,
            has_more: hasMoreDefects,
          });
        }
      }

      updateRegisterNote(totalMatchingCount);
      renderSummary(data && data.summary);
      updatePaginationUI();
      maybeHandleInitialHash();
    } catch (err) {
      if (err && err.name === 'AbortError') return;
      if (!append && isNetworkError(err)) {
        const snapshotStore = getSnapshotStore();
        const snap = snapshotStore ? snapshotStore.load(SNAPSHOT_KEY) : null;
        if (snap && snap.data && Array.isArray(snap.data.defects)) {
          const filtered = filterAndSortCachedDefects(snap.data.defects);
          currentOffset = 0;
          allLoadedDefects = filtered.slice();
          totalMatchingCount = filtered.length;
          hasMoreDefects = false;
          populateLocationOptions(snap.data.locations, snap.data.defects);
          renderTable(filtered);
          updateRegisterNote(totalMatchingCount);
          renderSummary(snap.data.summary);
          updatePaginationUI();
          const timeLabel = formatShortTime(snap.savedAt);
          const offlineMsg =
            'Offline — showing cached read-only register' +
            (timeLabel ? ' from ' + timeLabel : '') +
            '. Reconnect to load live updates.';
          if (statusBanner) {
            statusBanner.dataset.offlineSnapshot = 'true';
          }
          showBanner(offlineMsg, 'info', { persistent: true });
          return;
        }
      }
      const msg = (err && err.message) || 'Unable to load defects.';
      showBanner(msg, 'error');
      showToast(msg, 'error');
    } finally {
      if (append) {
        isLoadingMore = false;
        updatePaginationUI();
      }
    }
  }

  async function refreshSummary() {
    try {
      const data = await apiFetch('/api/summary');
      if (data && data.summary) {
        renderSummary(data.summary);
      }
    } catch (_) {
      // Non-fatal: summary will refresh on next list load.
    }
  }

  async function handleStatusChange(id, selectEl) {
    if (!isInspector) return;
    const current = defectsById.get(id);
    const previousStatus = current ? current.status : selectEl.dataset.status || 'Open';
    const nextStatus = selectEl.value;
    selectEl.disabled = true;

    try {
      const data = await apiFetch('/api/defects/' + id + '/status', {
        method: 'POST',
        body: { status: nextStatus },
      });
      if (data && data.defect) {
        replaceDefectRow(data.defect);
      }
      if (data && data.summary) {
        renderSummary(data.summary);
      } else {
        refreshSummary();
      }
      const msg = 'Defect ' + formatRef(id) + ' marked as ' + nextStatus + '.';
      showBanner(msg, 'success');
      showToast(msg, 'success');

      const statusFilteredOut =
        filterStatus && filterStatus.value && filterStatus.value !== nextStatus;
      const overdueFilteredOut =
        filterOverdue && filterOverdue.checked && data && data.defect && !data.defect.overdue;
      if (statusFilteredOut || overdueFilteredOut) {
        loadDefects();
      }
    } catch (err) {
      if (isNetworkError(err)) {
        const queued = addOutboxItem({
          kind: 'status',
          label: formatRef(id) + ' → ' + nextStatus,
          url: '/api/defects/' + id + '/status',
          method: 'POST',
          body: { status: nextStatus },
        });
        if (!queued) {
          selectEl.value = previousStatus;
          selectEl.dataset.status = previousStatus;
          showBanner(STORAGE_FULL_ERROR_MSG, 'error');
          showToast(STORAGE_FULL_ERROR_MSG, 'error');
        } else {
          selectEl.value = nextStatus;
          selectEl.dataset.status = nextStatus;
          if (current) {
            replaceDefectRow(Object.assign({}, current, { status: nextStatus }));
          }
          renderOutboxBar();
          showToast('Status change queued offline — will sync when back online.', 'info');
        }
      } else {
        selectEl.value = previousStatus;
        selectEl.dataset.status = previousStatus;
        const msg = (err && err.message) || 'Unable to update status.';
        showBanner(msg, 'error');
        showToast(msg, 'error');
      }
    } finally {
      selectEl.disabled = false;
    }
  }

  async function handleQuickStatusMove(id, nextStatus, btn) {
    if (isViewer) return;
    if (btn) btn.disabled = true;
    try {
      const data = await apiFetch('/api/defects/' + id + '/status', {
        method: 'POST',
        body: { status: nextStatus },
      });
      if (data && data.defect) {
        replaceDefectRow(data.defect);
      }
      if (data && data.summary) {
        renderSummary(data.summary);
      } else {
        refreshSummary();
      }
      const msg = 'Defect ' + formatRef(id) + ' moved to ' + nextStatus + '.';
      showBanner(msg, 'success');
      showToast(msg, 'success');

      const statusFilteredOut =
        filterStatus && filterStatus.value && filterStatus.value !== nextStatus;
      const overdueFilteredOut =
        filterOverdue && filterOverdue.checked && data && data.defect && !data.defect.overdue;
      if (statusFilteredOut || overdueFilteredOut) {
        loadDefects();
      }
    } catch (err) {
      if (btn) btn.disabled = false;
      const msg = (err && err.message) || 'Unable to update status.';
      showBanner(msg, 'error');
      showToast(msg, 'error');
    }
  }

  // ---------------------------------------------------------------------------
  // 6. Report Form Photo Queue & Previews
  // ---------------------------------------------------------------------------
  function renderReportPhotoPreviews() {
    if (!reportPhotoPreviews) return;
    const fragment = document.createDocumentFragment();
    for (const item of reportPhotoQueue) {
      const card = document.createElement('div');
      card.className = 'preview-item';
      card.dataset.previewId = String(item.id);

      const thumb = document.createElement('img');
      thumb.className = 'preview-thumb';
      thumb.src = item.objectUrl;
      thumb.alt = item.file.name || 'Queued site photo';

      const meta = document.createElement('div');
      meta.className = 'preview-meta';

      const nameEl = document.createElement('span');
      nameEl.className = 'preview-name';
      nameEl.textContent = item.file.name || 'photo';
      nameEl.title = item.file.name || '';

      const sizeEl = document.createElement('span');
      sizeEl.className = 'preview-size';
      sizeEl.textContent = formatBytes(item.file.size);

      meta.appendChild(nameEl);
      meta.appendChild(sizeEl);

      const removeBtn = document.createElement('button');
      removeBtn.type = 'button';
      removeBtn.className = 'preview-remove';
      removeBtn.textContent = '×';
      removeBtn.setAttribute('aria-label', 'Remove ' + (item.file.name || 'photo'));
      removeBtn.addEventListener('click', () => {
        removeReportPhoto(item.id);
      });

      card.appendChild(thumb);
      card.appendChild(meta);
      card.appendChild(removeBtn);
      fragment.appendChild(card);
    }
    reportPhotoPreviews.replaceChildren(fragment);
  }

  function addReportPhotos(fileList) {
    const files = Array.from(fileList || []);
    if (files.length === 0) return;

    const errors = [];
    for (const file of files) {
      const errMsg = validatePhotoFile(file);
      if (errMsg) {
        errors.push(errMsg);
        continue;
      }
      const objectUrl = URL.createObjectURL(file);
      reportPhotoQueue.push({
        id: ++reportPhotoSeq,
        file,
        objectUrl,
      });
    }

    renderReportPhotoPreviews();

    if (errors.length > 0) {
      const combined = errors.join(' ');
      showInlineError(formError, combined);
      showToast(combined, 'error');
    } else {
      showInlineError(formError, '');
    }
  }

  function removeReportPhoto(previewId) {
    const idx = reportPhotoQueue.findIndex((item) => item.id === previewId);
    if (idx === -1) return;
    const [removed] = reportPhotoQueue.splice(idx, 1);
    if (removed && removed.objectUrl) {
      URL.revokeObjectURL(removed.objectUrl);
    }
    renderReportPhotoPreviews();
  }

  function clearReportPhotoQueue() {
    for (const item of reportPhotoQueue) {
      if (item && item.objectUrl) {
        URL.revokeObjectURL(item.objectUrl);
      }
    }
    reportPhotoQueue = [];
    if (reportPhotoInput) {
      reportPhotoInput.value = '';
    }
    renderReportPhotoPreviews();
  }

  if (reportPhotoInput) {
    reportPhotoInput.addEventListener('change', () => {
      addReportPhotos(reportPhotoInput.files);
      reportPhotoInput.value = '';
    });
  }

  if (reportCameraInput) {
    reportCameraInput.addEventListener('change', () => {
      addReportPhotos(reportCameraInput.files);
      reportCameraInput.value = '';
    });
  }

  if (reportPhotoDropzone) {
    reportPhotoDropzone.addEventListener('dragenter', (e) => {
      e.preventDefault();
      reportPhotoDropzone.classList.add('is-dragover');
    });

    reportPhotoDropzone.addEventListener('dragover', (e) => {
      e.preventDefault();
      reportPhotoDropzone.classList.add('is-dragover');
    });

    reportPhotoDropzone.addEventListener('dragleave', (e) => {
      if (e.relatedTarget && reportPhotoDropzone.contains(e.relatedTarget)) {
        return;
      }
      reportPhotoDropzone.classList.remove('is-dragover');
    });

    reportPhotoDropzone.addEventListener('drop', (e) => {
      e.preventDefault();
      reportPhotoDropzone.classList.remove('is-dragover');
      addReportPhotos(e.dataTransfer && e.dataTransfer.files);
    });
  }

  // ---------------------------------------------------------------------------
  // 6b. Photo Upload (with Drag-and-Drop) & Lightbox
  // ---------------------------------------------------------------------------
  function openLightbox(url, filename) {
    if (!lightboxDialog || !lightboxImg || !isSafePhotoURL(url)) return false;
    const caption = filename || 'Site inspection photo';
    lightboxImg.src = url;
    lightboxImg.alt = caption;
    if (lightboxCaption) {
      lightboxCaption.textContent = caption;
    }
    if (!lightboxDialog.open) {
      lightboxDialog.showModal();
    }
    if (lightboxClose) {
      lightboxClose.focus();
    }
    return true;
  }

  function closeLightbox() {
    if (lightboxDialog && lightboxDialog.open) {
      lightboxDialog.close();
    }
    if (lightboxImg) {
      lightboxImg.removeAttribute('src');
      lightboxImg.alt = '';
    }
    if (lightboxCaption) {
      lightboxCaption.textContent = '';
    }
  }

  if (lightboxClose) {
    lightboxClose.addEventListener('click', closeLightbox);
  }

  if (lightboxDialog) {
    lightboxDialog.addEventListener('click', (e) => {
      if (e.target === lightboxDialog) {
        closeLightbox();
      }
    });
  }

  function updateSelectedPhotoName(fileList) {
    if (!photoSelectedName) return;
    const files = Array.from(fileList || []);
    if (files.length === 0) {
      photoSelectedName.textContent = '';
      return;
    }
    if (files.length === 1) {
      photoSelectedName.textContent = files[0].name + ' (' + formatBytes(files[0].size) + ')';
      return;
    }
    let totalBytes = 0;
    for (const file of files) {
      totalBytes += Number(file.size) || 0;
    }
    photoSelectedName.textContent =
      photoCountLabel(files.length) + ' selected (' + formatBytes(totalBytes) + ')';
  }

  function createPhotoCard(defectId, photo) {
    const card = document.createElement('figure');
    card.className = 'photo-card';
    card.dataset.photoId = String(photo.id);

    const safeUrl = isSafePhotoURL(photo.url)
      ? photo.url
      : '/api/defects/' + defectId + '/photos/' + photo.id;

    const link = document.createElement('a');
    link.className = 'photo-thumb-link';
    link.href = safeUrl;
    link.target = '_blank';
    link.rel = 'noopener noreferrer';
    link.setAttribute('aria-label', 'Preview full image ' + (photo.filename || 'site photo'));
    link.addEventListener('click', (e) => {
      if (lightboxDialog && lightboxImg) {
        e.preventDefault();
        openLightbox(safeUrl, photo.filename || 'Site inspection photo');
      }
    });

    const img = document.createElement('img');
    img.className = 'photo-thumb';
    img.src = safeUrl;
    img.alt = photo.filename || 'Site inspection photo';
    img.loading = 'lazy';
    link.appendChild(img);
    card.appendChild(link);

    const caption = document.createElement('figcaption');
    caption.className = 'photo-caption';

    const meta = document.createElement('div');
    meta.className = 'photo-meta';
    const nameEl = document.createElement('span');
    nameEl.className = 'photo-name';
    nameEl.textContent = photo.filename || 'photo';
    nameEl.title = photo.filename || '';
    const sizeEl = document.createElement('span');
    sizeEl.className = 'photo-size';
    sizeEl.textContent = formatBytes(photo.size_bytes);
    meta.appendChild(nameEl);
    meta.appendChild(sizeEl);

    caption.appendChild(meta);
    if (isInspector) {
      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'action-btn action-delete photo-delete-btn photo-delete';
      delBtn.textContent = 'Delete';
      delBtn.setAttribute('aria-label', 'Delete photo ' + (photo.filename || ''));
      delBtn.addEventListener('click', () => {
        handleDeletePhoto(defectId, photo.id, delBtn);
      });
      caption.appendChild(delBtn);
    }
    card.appendChild(caption);

    return card;
  }

  function updateModalPhotoCount(count) {
    const n = String(Number(count) || 0);
    if (photosCount) photosCount.textContent = n;
    if (modalTabPhotosCount) modalTabPhotosCount.textContent = n;
  }

  function updateModalActivityCount(count) {
    const n = String(Number(count) || 0);
    if (modalTabActivityCount) modalTabActivityCount.textContent = n;
  }

  function setActiveModalTab(tabName) {
    const target = tabName || 'details';
    modalTabs.forEach((tab) => {
      const active = tab.dataset.modalTab === target;
      tab.classList.toggle('is-active', active);
      tab.setAttribute('aria-selected', active ? 'true' : 'false');
      tab.setAttribute('tabindex', active ? '0' : '-1');
    });
    modalTabPanels.forEach((panel) => {
      const active = panel.dataset.modalPanel === target;
      panel.hidden = !active;
    });
  }

  modalTabs.forEach((tab, index) => {
    tab.addEventListener('click', () => {
      setActiveModalTab(tab.dataset.modalTab);
    });
    tab.addEventListener('keydown', (e) => {
      let nextIdx = -1;
      if (e.key === 'ArrowRight') nextIdx = (index + 1) % modalTabs.length;
      else if (e.key === 'ArrowLeft') nextIdx = (index - 1 + modalTabs.length) % modalTabs.length;
      else if (e.key === 'Home') nextIdx = 0;
      else if (e.key === 'End') nextIdx = modalTabs.length - 1;
      if (nextIdx >= 0) {
        e.preventDefault();
        const nextTab = modalTabs[nextIdx];
        setActiveModalTab(nextTab.dataset.modalTab);
        nextTab.focus();
      }
    });
  });

  function renderPhotos(defectId, photos) {
    const list = Array.isArray(photos) ? photos : [];
    if (!photosGallery) return;
    updateModalPhotoCount(list.length);

    const fragment = document.createDocumentFragment();
    if (list.length === 0) {
      const empty = document.createElement('p');
      empty.className = 'modal-empty';
      empty.textContent = 'No site photos attached yet.';
      fragment.appendChild(empty);
    } else {
      for (const photo of list) {
        fragment.appendChild(createPhotoCard(defectId, photo));
      }
    }
    photosGallery.replaceChildren(fragment);
  }

  function syncDefectPhotoCount(defectId, count) {
    const defect = defectsById.get(defectId);
    if (!defect) return;
    defect.photo_count = count;
    replaceDefectRow(defect);
  }

  async function uploadPhotoFiles(fileList) {
    if (editingId === null) return;
    showInlineError(photosError, '');

    const files = Array.from(fileList || []);
    if (files.length === 0) {
      showInlineError(photosError, 'Select one or more JPEG, PNG, or WebP images to upload.');
      return;
    }

    const validFiles = [];
    const errors = [];
    for (const file of files) {
      const errMsg = validatePhotoFile(file);
      if (errMsg) {
        errors.push(errMsg);
      } else {
        validFiles.push(file);
      }
    }

    if (validFiles.length === 0) {
      const msg = errors.join(' ');
      showInlineError(photosError, msg);
      showToast(msg, 'error');
      return;
    }

    const id = editingId;
    if (photoUploadBtn) photoUploadBtn.disabled = true;

    let uploadedCount = 0;
    const networkFailedFiles = [];
    const totalFiles = validFiles.length;
    try {
      for (let i = 0; i < totalFiles; i++) {
        const file = validFiles[i];
        if (editingId !== id) return;
        if (typeof navigator !== 'undefined' && navigator.onLine === false) {
          networkFailedFiles.push(file);
          continue;
        }
        const stepLabel =
          totalFiles === 1
            ? 'Uploading photo…'
            : 'Uploading photo ' + (i + 1) + ' of ' + totalFiles + '…';
        setUploadProgressState(photoProgressUI, true, stepLabel, (i / totalFiles) * 100);
        const uploadFile = await compressImageFile(file);
        if (editingId !== id) return;
        const formData = new FormData();
        formData.append('photo', uploadFile, uploadFile.name || 'photo.jpg');
        try {
          const data = await uploadWithProgress('/api/defects/' + id + '/photos', formData, {
            onProgress(evt) {
              if (editingId !== id) return;
              const overallPct = ((i + (evt ? evt.percent : 0) / 100) / totalFiles) * 100;
              setUploadProgressState(photoProgressUI, true, stepLabel, overallPct);
            },
          });
          if (editingId !== id) return;
          setUploadProgressState(
            photoProgressUI,
            true,
            stepLabel,
            ((i + 1) / totalFiles) * 100
          );
          if (data && data.photo && photosGallery) {
            const empty = photosGallery.querySelector('.modal-empty');
            if (empty) empty.remove();
            photosGallery.appendChild(createPhotoCard(id, data.photo));
            const total = photosGallery.querySelectorAll('.photo-card').length;
            updateModalPhotoCount(total);
            syncDefectPhotoCount(id, total);
          }
          uploadedCount++;
        } catch (err) {
          if (isNetworkError(err)) {
            networkFailedFiles.push(file);
          } else {
            const errMsg =
              (err && err.message) || 'Unable to upload ' + (file.name || 'photo') + '.';
            if (!errors.includes(errMsg)) {
              errors.push(errMsg);
            }
          }
        }
      }

      let queuedPhotosCount = 0;
      if (networkFailedFiles.length > 0) {
        const outboxStore = getOutboxStore();
        if (!outboxStore) {
          errors.push(STORAGE_FULL_ERROR_MSG);
        } else {
          const persisted = await persistQueuedPhotos(networkFailedFiles);
          if (persisted.mediaKeys.length > 0) {
            const queued = addOutboxItem({
              kind: 'photos',
              label: 'Photos for ' + formatRef(id),
              defectId: id,
              mediaKeys: persisted.mediaKeys,
            });
            if (!queued) {
              await cleanupMediaKeys(persisted.mediaKeys);
              errors.push(STORAGE_FULL_ERROR_MSG);
            } else {
              queuedPhotosCount = persisted.mediaKeys.length;
              renderOutboxBar();
              if (persisted.failedToPersist > 0) {
                errors.push(
                  'Offline photo queue is full or unavailable for ' +
                    photoCountLabel(persisted.failedToPersist) +
                    '.'
                );
              }
            }
          } else {
            errors.push(
              'Offline photo queue is unavailable or full — unable to queue photos for retry.'
            );
          }
        }
      }

      if (editingId !== id) return;
      if (errors.length === 0) {
        if (photoInput) photoInput.value = '';
        updateSelectedPhotoName(null);
        if (pendingPhotoRetryDefectId === id) {
          pendingPhotoRetryDefectId = null;
          clearReportPhotoQueue();
        }
      }

      if (errors.length > 0) {
        const parts = [];
        if (uploadedCount > 0) parts.push(photoCountLabel(uploadedCount) + ' uploaded');
        if (queuedPhotosCount > 0) parts.push(photoCountLabel(queuedPhotosCount) + ' queued offline');
        const prefix = parts.length > 0 ? parts.join(', ') + ', but ' : '';
        const msg = prefix + errors.join(' ');
        showInlineError(photosError, msg);
        showToast(msg, 'error');
      } else if (queuedPhotosCount > 0) {
        const msg =
          uploadedCount > 0
            ? photoCountLabel(uploadedCount) +
              ' uploaded; remaining photos queued offline — will upload automatically when back online.'
            : 'Photos queued offline — will upload automatically when back online.';
        showToast(msg, 'info');
      } else if (uploadedCount > 0) {
        const msg =
          uploadedCount === 1
            ? 'Site photo uploaded.'
            : uploadedCount + ' site photos uploaded.';
        showToast(msg, 'success');
      }
    } finally {
      setUploadProgressState(photoProgressUI, false);
      if (photoUploadBtn) photoUploadBtn.disabled = false;
    }
  }

  async function handleDeletePhoto(defectId, photoId, btn) {
    showInlineError(photosError, '');
    if (btn) btn.disabled = true;

    try {
      await apiFetch('/api/defects/' + defectId + '/photos/' + photoId, {
        method: 'DELETE',
      });
      if (editingId !== defectId) return;
      const card = photosGallery
        ? photosGallery.querySelector('[data-photo-id="' + photoId + '"]')
        : null;
      if (card) {
        card.remove();
      }
      const remaining = photosGallery
        ? photosGallery.querySelectorAll('.photo-card').length
        : 0;
      updateModalPhotoCount(remaining);
      if (remaining === 0 && photosGallery) {
        const empty = document.createElement('p');
        empty.className = 'modal-empty';
        empty.textContent = 'No site photos attached yet.';
        photosGallery.replaceChildren(empty);
      }
      syncDefectPhotoCount(defectId, remaining);
      showToast('Site photo deleted.', 'info');
    } catch (err) {
      const msg = (err && err.message) || 'Unable to delete photo.';
      showInlineError(photosError, msg);
      showToast(msg, 'error');
      if (btn) btn.disabled = false;
    }
  }

  if (photoInput) {
    photoInput.addEventListener('change', () => {
      updateSelectedPhotoName(photoInput.files);
    });
  }

  if (editCameraInput) {
    editCameraInput.addEventListener('change', async () => {
      const files = Array.from(editCameraInput.files || []);
      editCameraInput.value = '';
      if (files.length === 0 || editingId === null) return;

      const fileErr = validatePhotoFile(files[0]);
      if (fileErr) {
        showInlineError(photosError, fileErr);
        showToast(fileErr, 'error');
        return;
      }

      editCameraInput.disabled = true;
      if (editCameraLabel) {
        editCameraLabel.classList.add('is-busy');
        editCameraLabel.setAttribute('aria-busy', 'true');
      }
      try {
        await uploadPhotoFiles(files);
      } finally {
        editCameraInput.disabled = false;
        if (editCameraLabel) {
          editCameraLabel.classList.remove('is-busy');
          editCameraLabel.removeAttribute('aria-busy');
        }
      }
    });
  }

  if (photoDropzone) {
    photoDropzone.addEventListener('dragenter', (e) => {
      e.preventDefault();
      photoDropzone.classList.add('is-dragover');
    });

    photoDropzone.addEventListener('dragover', (e) => {
      e.preventDefault();
      photoDropzone.classList.add('is-dragover');
    });

    photoDropzone.addEventListener('dragleave', (e) => {
      if (e.relatedTarget && photoDropzone.contains(e.relatedTarget)) {
        return;
      }
      photoDropzone.classList.remove('is-dragover');
    });

    photoDropzone.addEventListener('drop', (e) => {
      e.preventDefault();
      photoDropzone.classList.remove('is-dragover');
      const files = e.dataTransfer && e.dataTransfer.files ? e.dataTransfer.files : null;
      if (!files || files.length === 0) return;
      updateSelectedPhotoName(files);
      uploadPhotoFiles(files);
    });
  }

  // ---------------------------------------------------------------------------
  // Activity Log & Field Notes
  // ---------------------------------------------------------------------------
  function createNoteItem(note) {
    const li = document.createElement('li');
    const isStatusChange = note.kind === 'status_change';
    li.className = isStatusChange
      ? 'note-item note-item-audit note-status'
      : 'note-item note-item-comment note-comment';

    const head = document.createElement('div');
    head.className = 'note-head note-meta';

    const authorSpan = document.createElement('span');
    authorSpan.className = 'note-author';
    authorSpan.textContent = note.author || 'Inspector';
    head.appendChild(authorSpan);

    const kindBadge = document.createElement('span');
    kindBadge.className = isStatusChange ? 'note-kind note-kind-audit' : 'note-kind';
    kindBadge.textContent = isStatusChange ? 'Status change' : 'Field note';
    head.appendChild(kindBadge);

    if (note.created_at) {
      const timeEl = document.createElement('time');
      timeEl.className = 'note-time';
      timeEl.textContent = note.created_at;
      head.appendChild(timeEl);
    }

    const bodyEl = document.createElement('p');
    bodyEl.className = 'note-body';
    bodyEl.textContent = note.body || '';

    li.appendChild(head);
    li.appendChild(bodyEl);
    return li;
  }

  function renderNotes(notes) {
    if (!notesTimeline) return;
    const list = Array.isArray(notes) ? notes : [];
    updateModalActivityCount(list.length);
    const fragment = document.createDocumentFragment();
    if (list.length === 0) {
      const empty = document.createElement('li');
      empty.className = 'modal-empty';
      empty.textContent = 'No activity or field notes yet.';
      fragment.appendChild(empty);
    } else {
      for (const note of list) {
        fragment.appendChild(createNoteItem(note));
      }
    }
    notesTimeline.replaceChildren(fragment);
  }

  // ---------------------------------------------------------------------------
  // Floor Plan Pin Card (Defect Detail Modal)
  // ---------------------------------------------------------------------------
  function isSafeFloorPlanURL(url) {
    return typeof url === 'string' && url.startsWith('/api/floor-plans/');
  }

  function renderFloorPlanPinCard(defect) {
    if (!pinCardUnpinned || !pinCardPinned) return;
    showInlineError(pinCardError, '');

    if (!defect) {
      pinCardUnpinned.classList.remove('is-hidden');
      pinCardPinned.classList.add('is-hidden');
      return;
    }

    const planId = Number(defect.floor_plan_id || 0);
    if (planId <= 0) {
      pinCardPinned.classList.add('is-hidden');
      pinCardUnpinned.classList.remove('is-hidden');
      if (pinOnPlanLink) {
        pinOnPlanLink.href = '/floor-plans?pinDefect=' + defect.id;
      }
      if (pinMiniPreviewImg) {
        pinMiniPreviewImg.removeAttribute('src');
      }
      return;
    }

    pinCardUnpinned.classList.add('is-hidden');
    pinCardPinned.classList.remove('is-hidden');

    const plan = floorPlansById.get(planId);
    if (pinCardPlanName) {
      pinCardPlanName.textContent = (plan && plan.name) || 'Floor plan #' + planId;
    }
    if (pinCardPlanLevel) {
      const level = plan && plan.level ? plan.level : '';
      pinCardPlanLevel.textContent = level;
      pinCardPlanLevel.classList.toggle('is-hidden', !level);
    }
    if (viewOnPlanLink) {
      viewOnPlanLink.href = '/floor-plans?plan=' + planId + '&defect=' + defect.id;
    }
    if (pinMiniPreviewImg) {
      const imgUrl = plan && isSafeFloorPlanURL(plan.image_url)
        ? plan.image_url
        : '/api/floor-plans/' + planId + '/image';
      pinMiniPreviewImg.src = imgUrl;
      pinMiniPreviewImg.alt = (plan && plan.name ? plan.name : 'Floor plan') + ' preview';
    }
    if (pinMiniDot) {
      const xPct = Math.min(100, Math.max(0, Number(defect.pin_x || 0) * 100));
      const yPct = Math.min(100, Math.max(0, Number(defect.pin_y || 0) * 100));
      pinMiniDot.style.left = xPct + '%';
      pinMiniDot.style.top = yPct + '%';
      pinMiniDot.dataset.priority = defect.priority || 'Medium';
      pinMiniDot.dataset.status = defect.status || 'Open';
    }
  }

  async function ensureFloorPlansLoaded() {
    if (floorPlansLoaded) return;
    try {
      const data = await apiFetch('/api/floor-plans');
      const list = (data && data.floor_plans) || [];
      floorPlansById.clear();
      for (const plan of list) {
        floorPlansById.set(Number(plan.id), plan);
      }
      floorPlansLoaded = true;
    } catch (_) {
      // Non-fatal: fallback labels/URLs still work.
    }
  }

  async function loadModalDetails(defectId) {
    const seq = ++modalLoadSeq;
    showInlineError(photosError, '');
    showInlineError(notesError, '');
    showInlineError(pinCardError, '');

    if (photosGallery) {
      const loading = document.createElement('p');
      loading.className = 'modal-empty';
      loading.textContent = 'Loading photos...';
      photosGallery.replaceChildren(loading);
    }
    if (notesTimeline) {
      const loading = document.createElement('li');
      loading.className = 'modal-empty';
      loading.textContent = 'Loading activity...';
      notesTimeline.replaceChildren(loading);
    }

    const [photosResult, notesResult] = await Promise.allSettled([
      apiFetch('/api/defects/' + defectId + '/photos'),
      apiFetch('/api/defects/' + defectId + '/notes'),
      ensureFloorPlansLoaded(),
    ]);

    if (seq !== modalLoadSeq || editingId !== defectId) return;

    const currentDefect = defectsById.get(defectId);
    renderFloorPlanPinCard(currentDefect);

    if (photosResult.status === 'fulfilled') {
      const photos = (photosResult.value && photosResult.value.photos) || [];
      renderPhotos(defectId, photos);
      syncDefectPhotoCount(defectId, photos.length);
    } else {
      renderPhotos(defectId, []);
      showInlineError(
        photosError,
        (photosResult.reason && photosResult.reason.message) || 'Unable to load site photos.'
      );
    }

    if (notesResult.status === 'fulfilled') {
      const notes = (notesResult.value && notesResult.value.notes) || [];
      renderNotes(notes);
    } else {
      renderNotes([]);
      showInlineError(
        notesError,
        (notesResult.reason && notesResult.reason.message) || 'Unable to load activity log.'
      );
    }
  }

  // ---------------------------------------------------------------------------
  // Modals (Edit & Delete) + Role Workflow Action Bar
  // ---------------------------------------------------------------------------
  function renderModalRoleActions(defect) {
    if (!modalRoleActions || !defect) return;
    const status = defect.status || 'Open';
    if (roleActionStatus) {
      roleActionStatus.textContent = status;
      roleActionStatus.dataset.status = status;
    }

    const showStart = isContractor && status === 'Open';
    const showSubmit = isContractor && (status === 'Open' || status === 'In progress');
    const showVerify = isInspector && status === 'Ready for review';
    const showReject = isInspector && status === 'Ready for review';
    const hasButtons = showStart || showSubmit || showVerify || showReject;

    if (actionStartWork) actionStartWork.classList.toggle('is-hidden', !showStart);
    if (actionSubmitReview) actionSubmitReview.classList.toggle('is-hidden', !showSubmit);
    if (actionVerifyResolve) actionVerifyResolve.classList.toggle('is-hidden', !showVerify);
    if (actionReopenReject) actionReopenReject.classList.toggle('is-hidden', !showReject);
    if (roleActionNote) {
      roleActionNote.classList.toggle('is-hidden', !hasButtons);
      roleActionNote.value = '';
    }

    let hint = '';
    if (showVerify) {
      hint = 'Contractor submitted a fix. Verify the work and resolve or reopen with feedback.';
    } else if (showStart) {
      hint = 'Start remediation work or submit your fix once completed.';
    } else if (showSubmit) {
      hint = 'Upload fix photos below and submit for inspector verification when ready.';
    } else if (isContractor && status === 'Ready for review') {
      hint = 'Fix submitted — waiting for inspector verification.';
    }

    if (roleActionHint) {
      roleActionHint.textContent = hint;
    }

    const shouldShowBar = hasButtons || (isContractor && status === 'Ready for review');
    modalRoleActions.classList.toggle('is-hidden', !shouldShowBar);
  }

  async function handleModalStatusAction(nextStatus, btn) {
    if (editingId === null || isViewer) return;
    const id = editingId;
    const noteText = roleActionNote ? roleActionNote.value.trim() : '';
    const actionButtons = [
      actionStartWork,
      actionSubmitReview,
      actionVerifyResolve,
      actionReopenReject,
    ].filter(Boolean);

    showInlineError(editError, '');
    for (const b of actionButtons) b.disabled = true;

    try {
      const payload = { status: nextStatus };
      if (noteText) {
        payload.note = noteText;
      }
      const data = await apiFetch('/api/defects/' + id + '/status', {
        method: 'POST',
        body: payload,
      });
      if (editingId !== id) return;
      const updated = (data && data.defect) || Object.assign({}, defectsById.get(id), {
        status: nextStatus,
      });
      replaceDefectRow(updated);
      if (editStatus) editStatus.value = updated.status || nextStatus;
      renderModalRoleActions(updated);
      renderFloorPlanPinCard(updated);
      if (data && data.summary) {
        renderSummary(data.summary);
      } else {
        refreshSummary();
      }
      loadModalDetails(id);

      const msg = 'Defect ' + formatRef(id) + ' marked as ' + nextStatus + '.';
      showBanner(msg, 'success');
      showToast(msg, 'success');

      const statusFilteredOut =
        filterStatus && filterStatus.value && filterStatus.value !== nextStatus;
      if (statusFilteredOut) {
        loadDefects();
      }
    } catch (err) {
      if (isNetworkError(err)) {
        const queuedBody = { status: nextStatus };
        if (noteText) {
          queuedBody.note = noteText;
        }
        const queued = addOutboxItem({
          kind: 'status',
          label: formatRef(id) + ' → ' + nextStatus,
          url: '/api/defects/' + id + '/status',
          method: 'POST',
          body: queuedBody,
        });
        if (!queued) {
          showInlineError(editError, STORAGE_FULL_ERROR_MSG);
          showToast(STORAGE_FULL_ERROR_MSG, 'error');
        } else {
          if (editingId === id) {
            const optimistic = Object.assign({}, defectsById.get(id) || { id }, {
              status: nextStatus,
            });
            replaceDefectRow(optimistic);
            if (editStatus) editStatus.value = nextStatus;
            renderModalRoleActions(optimistic);
            if (roleActionNote) roleActionNote.value = '';
          }
          renderOutboxBar();
          showToast('Status change queued offline — will sync when back online.', 'info');
        }
      } else {
        const msg = (err && err.message) || 'Unable to update status.';
        showInlineError(editError, msg);
        showToast(msg, 'error');
      }
    } finally {
      for (const b of actionButtons) b.disabled = false;
      if (btn) btn.disabled = false;
    }
  }

  if (actionStartWork) {
    actionStartWork.addEventListener('click', () => {
      handleModalStatusAction('In progress', actionStartWork);
    });
  }
  if (actionSubmitReview) {
    actionSubmitReview.addEventListener('click', () => {
      handleModalStatusAction('Ready for review', actionSubmitReview);
    });
  }
  if (actionVerifyResolve) {
    actionVerifyResolve.addEventListener('click', () => {
      handleModalStatusAction('Resolved', actionVerifyResolve);
    });
  }
  if (actionReopenReject) {
    actionReopenReject.addEventListener('click', () => {
      handleModalStatusAction('In progress', actionReopenReject);
    });
  }

  function applyModalPermissions() {
    const readOnlyMeta = !isInspector;
    const textInputs = [editTitle, editLocation, editDueDate, editDescription];
    for (const el of textInputs) {
      if (el) el.readOnly = readOnlyMeta;
    }
    const selectInputs = [editCategory, editPriority, editStatus, editAssignee];
    for (const el of selectInputs) {
      if (el) el.disabled = readOnlyMeta;
    }
    if (editSave) {
      editSave.classList.toggle('is-hidden', readOnlyMeta);
    }
    if (photoUploadForm) {
      photoUploadForm.classList.toggle('is-hidden', isViewer);
    }
    if (noteForm) {
      noteForm.classList.toggle('is-hidden', isViewer);
    }
    if (noteAuthor && userDisplayName) {
      noteAuthor.value = userDisplayName;
      if (isContractor) {
        noteAuthor.readOnly = true;
      }
    }
  }

  function openEditDialog(id, options) {
    const defect = defectsById.get(id);
    if (!defect || !editDialog) return;
    editingId = id;
    if (editRef) editRef.textContent = formatRef(defect.id);
    if (editOverdueBadge) {
      editOverdueBadge.classList.toggle('is-hidden', !defect.overdue);
    }
    if (editTitle) editTitle.value = defect.title || '';
    if (editLocation) editLocation.value = defect.location || '';
    if (editCategory) editCategory.value = defect.category || 'General';
    if (editPriority) editPriority.value = defect.priority || 'Medium';
    if (editStatus) editStatus.value = defect.status || 'Open';
    if (editAssignee) {
      populateAssigneeSelect(editAssignee, teamUsers, defect.assignee || '');
    }
    if (editDueDate) editDueDate.value = defect.due_date || '';
    if (editDescription) editDescription.value = defect.description || '';
    updateModalPhotoCount(defect.photo_count || 0);
    updateModalActivityCount(0);
    if (photoInput) photoInput.value = '';
    updateSelectedPhotoName(null);
    if (noteBody) {
      const savedNote = draftStore.load('defect_note:' + id);
      const restoredNote =
        typeof savedNote === 'string'
          ? savedNote
          : savedNote && typeof savedNote.body === 'string'
            ? savedNote.body
            : '';
      noteBody.value = restoredNote;
    }

    applyModalPermissions();
    renderModalRoleActions(defect);
    setActiveModalTab(options && options.focusPhotos ? 'photos' : 'details');

    showInlineError(editError, '');
    showInlineError(photosError, '');
    showInlineError(notesError, '');
    showInlineError(pinCardError, '');
    renderFloorPlanPinCard(defect);

    if (!editDialog.open) {
      editDialog.showModal();
    }
    if (options && options.focusPhotos) {
      const photosTab = document.getElementById('modal-tab-photos');
      if (photosTab) photosTab.focus();
    } else if (isInspector && editTitle) {
      editTitle.focus();
    } else if (editClose) {
      editClose.focus();
    }
    loadModalDetails(id);
  }

  function closeEditDialog() {
    editingId = null;
    modalLoadSeq++;
    if (editDialog && editDialog.open) {
      editDialog.close();
    }
  }

  function openDeleteDialog(id) {
    const defect = defectsById.get(id);
    if (!defect || !deleteDialog) return;
    deletingId = id;
    if (deleteTarget) {
      deleteTarget.textContent = formatRef(defect.id) + ' (' + defect.title + ')';
    }
    showInlineError(deleteError, '');
    deleteDialog.showModal();
    if (deleteConfirm) deleteConfirm.focus();
  }

  function closeDeleteDialog() {
    deletingId = null;
    if (deleteDialog && deleteDialog.open) {
      deleteDialog.close();
    }
  }

  // ---------------------------------------------------------------------------
  // Event Wiring: Forms, Filters, Modals
  // ---------------------------------------------------------------------------
  if (reportForm) {
    reportForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      showInlineError(formError, '');

      const titleInput = document.getElementById('title');
      const locationInput = document.getElementById('location');
      const priorityInput = document.getElementById('priority');
      const categoryInput = document.getElementById('category');
      const assigneeInput = document.getElementById('assignee');
      const dueDateInput = document.getElementById('due_date');
      const descriptionInput = document.getElementById('description');

      const payload = {
        title: titleInput ? titleInput.value : '',
        location: locationInput ? locationInput.value : '',
        priority: priorityInput ? priorityInput.value : 'Medium',
        category: categoryInput ? categoryInput.value : 'General',
        assignee: assigneeInput ? assigneeInput.value : '',
        due_date: dueDateInput ? dueDateInput.value : '',
        description: descriptionInput ? descriptionInput.value : '',
      };

      const queuedFiles = reportPhotoQueue.map((item) => item.file);

      if (reportSubmit) reportSubmit.disabled = true;

      try {
        const data = await apiFetch('/api/defects', {
          method: 'POST',
          body: payload,
        });
        const createdId = data && data.defect ? data.defect.id : null;
        const createdRef = createdId ? formatRef(createdId) : '';

        let uploadedCount = 0;
        let nonNetworkFailedCount = 0;
        const networkFailedFiles = [];
        if (createdId && queuedFiles.length > 0) {
          const totalPhotos = queuedFiles.length;
          for (let i = 0; i < totalPhotos; i++) {
            const file = queuedFiles[i];
            if (typeof navigator !== 'undefined' && navigator.onLine === false) {
              networkFailedFiles.push(file);
              continue;
            }
            const stepLabel =
              totalPhotos === 1
                ? 'Uploading photo…'
                : 'Uploading photo ' + (i + 1) + ' of ' + totalPhotos + '…';
            setUploadProgressState(reportProgressUI, true, stepLabel, (i / totalPhotos) * 100);
            const uploadFile = await compressImageFile(file);
            const formData = new FormData();
            formData.append('photo', uploadFile, uploadFile.name || 'photo.jpg');
            try {
              await uploadWithProgress('/api/defects/' + createdId + '/photos', formData, {
                onProgress(evt) {
                  const overallPct = ((i + (evt ? evt.percent : 0) / 100) / totalPhotos) * 100;
                  setUploadProgressState(reportProgressUI, true, stepLabel, overallPct);
                },
              });
              setUploadProgressState(
                reportProgressUI,
                true,
                stepLabel,
                ((i + 1) / totalPhotos) * 100
              );
              uploadedCount++;
            } catch (photoErr) {
              if (isNetworkError(photoErr)) {
                networkFailedFiles.push(file);
              } else {
                nonNetworkFailedCount++;
              }
            }
          }
        }

        let queuedPhotosCount = 0;
        let failedToQueuePhotosCount = 0;
        if (createdId && networkFailedFiles.length > 0) {
          const outboxStore = getOutboxStore();
          if (!outboxStore) {
            failedToQueuePhotosCount = networkFailedFiles.length;
          } else {
            const persisted = await persistQueuedPhotos(networkFailedFiles);
            if (persisted.mediaKeys.length > 0) {
              const queuedPhotos = addOutboxItem({
                kind: 'photos',
                label: 'Photos for ' + createdRef,
                defectId: createdId,
                mediaKeys: persisted.mediaKeys,
              });
              if (!queuedPhotos) {
                await cleanupMediaKeys(persisted.mediaKeys);
                failedToQueuePhotosCount = networkFailedFiles.length;
              } else {
                queuedPhotosCount = persisted.mediaKeys.length;
                failedToQueuePhotosCount = persisted.failedToPersist;
                renderOutboxBar();
              }
            } else {
              failedToQueuePhotosCount = networkFailedFiles.length;
            }
          }
        }

        clearCreateDraft();
        reportForm.reset();
        if (priorityInput) priorityInput.value = 'Medium';
        if (categoryInput) categoryInput.value = 'General';
        if (assigneeInput) {
          assigneeInput.value = '';
          delete assigneeInput.dataset.initialValue;
        }

        const shouldRetainPhotoQueue =
          Boolean(createdId) && networkFailedFiles.length > 0 && failedToQueuePhotosCount > 0;
        if (!shouldRetainPhotoQueue) {
          clearReportPhotoQueue();
          if (pendingPhotoRetryDefectId === createdId) {
            pendingPhotoRetryDefectId = null;
          }
        }

        if (data && data.summary) {
          renderSummary(data.summary);
        }

        const totalUnqueuedFailures = nonNetworkFailedCount + failedToQueuePhotosCount;
        let outcomeMsg = '';
        let outcomeTone = 'success';
        if (totalUnqueuedFailures > 0) {
          const parts = ['Defect ' + createdRef + ' was saved'];
          if (uploadedCount > 0) {
            parts.push(photoCountLabel(uploadedCount) + ' uploaded');
          }
          if (queuedPhotosCount > 0) {
            parts.push(photoCountLabel(queuedPhotosCount) + ' queued offline for automatic sync');
          }
          outcomeMsg =
            parts.join(', ') +
            ', but ' +
            photoCountLabel(totalUnqueuedFailures) +
            ' failed to upload or queue locally. Attach them from the defect details.';
          outcomeTone = 'error';
          showBanner(outcomeMsg, outcomeTone);
          showToast(outcomeMsg, outcomeTone);
        } else if (queuedPhotosCount > 0) {
          outcomeMsg =
            uploadedCount > 0
              ? 'Defect ' +
                createdRef +
                ' created with ' +
                photoCountLabel(uploadedCount) +
                '; ' +
                photoCountLabel(queuedPhotosCount) +
                ' queued offline and will sync automatically when back online.'
              : 'Defect ' +
                createdRef +
                ' created; ' +
                photoCountLabel(queuedPhotosCount) +
                ' queued offline and will sync automatically when back online.';
          outcomeTone = 'info';
          showBanner(outcomeMsg, outcomeTone);
          showToast(outcomeMsg, outcomeTone);
        } else if (uploadedCount > 0) {
          outcomeMsg =
            'Defect ' + createdRef + ' created with ' + photoCountLabel(uploadedCount) + '.';
          showBanner(outcomeMsg, 'success');
          showToast(outcomeMsg, 'success');
        } else {
          outcomeMsg = 'Defect ' + createdRef + ' created.';
          showBanner(outcomeMsg, 'success');
          showToast(outcomeMsg, 'success');
        }

        setReportPanelOpen(false, false);
        await loadDefects();

        if (shouldRetainPhotoQueue && createdId) {
          pendingPhotoRetryDefectId = createdId;
          if (!defectsById.has(createdId) && data && data.defect) {
            defectsById.set(createdId, data.defect);
          }
          openEditDialog(createdId, { focusPhotos: true });
          setActiveModalTab('photos');
          if (photoInput && typeof DataTransfer === 'function') {
            try {
              const dt = new DataTransfer();
              for (const file of networkFailedFiles) {
                if (file) dt.items.add(file);
              }
              photoInput.files = dt.files;
              updateSelectedPhotoName(photoInput.files);
            } catch (_) {
              updateSelectedPhotoName(networkFailedFiles);
            }
          } else {
            updateSelectedPhotoName(networkFailedFiles);
          }
          const retryMsg =
            outcomeMsg ||
            'Defect ' +
              createdRef +
              ' was saved, but offline photo storage is full or unavailable. Use Upload photos below to retry now.';
          showInlineError(photosError, retryMsg);
        }
      } catch (err) {
        if (isNetworkError(err)) {
          const defectLabel = 'New defect "' + (payload.title || 'Untitled').slice(0, 40) + '"';
          if (queuedFiles.length > 0) {
            const mediaStore = getMediaStore();
            const persisted = mediaStore
              ? await persistQueuedPhotos(queuedFiles)
              : { mediaKeys: [], failedToPersist: queuedFiles.length };
            if (
              !mediaStore ||
              persisted.failedToPersist > 0 ||
              persisted.mediaKeys.length !== queuedFiles.length
            ) {
              await cleanupMediaKeys(persisted.mediaKeys);
              showInlineError(formError, PHOTO_QUEUE_UNAVAILABLE_MSG);
              showToast(PHOTO_QUEUE_UNAVAILABLE_MSG, 'error');
            } else {
              const queued = addOutboxItem({
                kind: 'defect',
                label: defectLabel,
                url: '/api/defects',
                method: 'POST',
                body: payload,
                mediaKeys: persisted.mediaKeys,
              });
              if (!queued) {
                await cleanupMediaKeys(persisted.mediaKeys);
                showInlineError(formError, STORAGE_FULL_ERROR_MSG);
                showToast(STORAGE_FULL_ERROR_MSG, 'error');
              } else {
                clearCreateDraft();
                reportForm.reset();
                if (priorityInput) priorityInput.value = 'Medium';
                if (categoryInput) categoryInput.value = 'General';
                if (assigneeInput) {
                  assigneeInput.value = '';
                  delete assigneeInput.dataset.initialValue;
                }
                clearReportPhotoQueue();
                setReportPanelOpen(false, false);
                renderOutboxBar();
                showToast(
                  'Defect and photos saved offline — will sync automatically when back online.',
                  'info'
                );
              }
            }
          } else {
            const queued = addOutboxItem({
              kind: 'defect',
              label: defectLabel,
              url: '/api/defects',
              method: 'POST',
              body: payload,
            });
            if (!queued) {
              showInlineError(formError, STORAGE_FULL_ERROR_MSG);
              showToast(STORAGE_FULL_ERROR_MSG, 'error');
            } else {
              clearCreateDraft();
              reportForm.reset();
              if (priorityInput) priorityInput.value = 'Medium';
              if (categoryInput) categoryInput.value = 'General';
              if (assigneeInput) {
                assigneeInput.value = '';
                delete assigneeInput.dataset.initialValue;
              }
              setReportPanelOpen(false, false);
              renderOutboxBar();
              showToast('Saved offline — will sync automatically when back online.', 'info');
            }
          }
        } else {
          const msg = (err && err.message) || 'Unable to save defect.';
          showInlineError(formError, msg);
          showToast(msg, 'error');
        }
      } finally {
        setUploadProgressState(reportProgressUI, false);
        if (reportSubmit) reportSubmit.disabled = false;
      }
    });
  }

  if (filterForm) {
    filterForm.addEventListener('submit', (e) => {
      e.preventDefault();
      if (searchTimer) {
        window.clearTimeout(searchTimer);
        searchTimer = null;
      }
      loadDefects();
    });
  }

  if (filterQ) {
    filterQ.addEventListener('input', () => {
      updateExportLink();
      if (searchTimer) {
        window.clearTimeout(searchTimer);
      }
      searchTimer = window.setTimeout(() => {
        loadDefects();
      }, 250);
    });
  }

  if (filterPriority) {
    filterPriority.addEventListener('change', () => {
      syncFilterDrawerButton();
      loadDefects();
    });
  }

  if (filterCategory) {
    filterCategory.addEventListener('change', () => {
      syncFilterDrawerButton();
      loadDefects();
    });
  }

  if (filterLocation) {
    filterLocation.addEventListener('change', () => {
      syncFilterDrawerButton();
      loadDefects();
    });
  }

  if (filterSort) {
    filterSort.addEventListener('change', () => {
      syncFilterDrawerButton();
      loadDefects();
    });
  }

  if (filterOverdue) {
    filterOverdue.addEventListener('change', () => {
      loadDefects();
    });
  }

  if (filterAssignedMe) {
    filterAssignedMe.addEventListener('click', () => {
      assignedToMeOnly = !assignedToMeOnly;
      syncAssignedMeButton();
      loadDefects();
    });
  }

  if (filterClear) {
    filterClear.addEventListener('click', () => {
      resetAllFilters();
    });
  }

  async function handleBulkStatusUpdate(nextStatus) {
    if (!isInspector || !nextStatus || selectedDefectIds.size === 0) return;

    const ids = Array.from(selectedDefectIds);
    for (const b of bulkStatusBtns) b.disabled = true;
    if (bulkClearBtn) bulkClearBtn.disabled = true;
    if (bulkSelectAll) bulkSelectAll.disabled = true;

    let updatedCount = 0;
    let queuedCount = 0;
    let failedCount = 0;
    let storageFull = false;
    let latestSummary = null;

    try {
      for (const id of ids) {
        try {
          const data = await apiFetch('/api/defects/' + id + '/status', {
            method: 'POST',
            body: { status: nextStatus },
          });
          updatedCount++;
          if (data && data.defect) {
            replaceDefectRow(data.defect);
          }
          if (data && data.summary) {
            latestSummary = data.summary;
          }
          selectedDefectIds.delete(id);
        } catch (err) {
          if (isNetworkError(err)) {
            const queued = addOutboxItem({
              kind: 'status',
              label: formatRef(id) + ' → ' + nextStatus,
              url: '/api/defects/' + id + '/status',
              method: 'POST',
              body: { status: nextStatus },
            });
            if (!queued) {
              storageFull = true;
              failedCount++;
            } else {
              queuedCount++;
              const current = defectsById.get(id);
              if (current) {
                replaceDefectRow(Object.assign({}, current, { status: nextStatus }));
              }
              selectedDefectIds.delete(id);
            }
          } else {
            failedCount++;
          }
        }
      }

      if (latestSummary) {
        renderSummary(latestSummary);
      } else if (updatedCount > 0) {
        refreshSummary();
      }
      if (queuedCount > 0) {
        renderOutboxBar();
      }
      syncBulkActionBar();

      const defectNoun = (n) => (n === 1 ? 'defect' : 'defects');
      if (storageFull && updatedCount === 0 && queuedCount === 0) {
        showBanner(STORAGE_FULL_ERROR_MSG, 'error');
        showToast(STORAGE_FULL_ERROR_MSG, 'error');
      } else if (failedCount > 0) {
        const parts = [];
        if (updatedCount > 0) parts.push('updated ' + updatedCount);
        if (queuedCount > 0) parts.push('queued ' + queuedCount + ' offline');
        const prefix = parts.length > 0 ? parts.join(', ') + ', but ' : '';
        const msg =
          prefix +
          failedCount +
          ' ' +
          defectNoun(failedCount) +
          ' could not be updated to ' +
          nextStatus +
          '.';
        showBanner(msg, 'error');
        showToast(msg, 'error');
      } else if (queuedCount > 0 && updatedCount > 0) {
        const msg =
          'Updated ' +
          updatedCount +
          ' ' +
          defectNoun(updatedCount) +
          ' to ' +
          nextStatus +
          '; queued ' +
          queuedCount +
          ' offline.';
        showBanner(msg, 'info');
        showToast(msg, 'info');
      } else if (queuedCount > 0) {
        const msg =
          'Queued ' +
          queuedCount +
          ' ' +
          defectNoun(queuedCount) +
          ' (' +
          nextStatus +
          ') offline — will sync when back online.';
        showBanner(msg, 'info');
        showToast(msg, 'info');
      } else if (updatedCount > 0) {
        const msg =
          'Updated ' + updatedCount + ' ' + defectNoun(updatedCount) + ' to ' + nextStatus + '.';
        showBanner(msg, 'success');
        showToast(msg, 'success');
      }

      const statusFilteredOut =
        filterStatus && filterStatus.value && filterStatus.value !== nextStatus;
      const overdueFilteredOut = filterOverdue && filterOverdue.checked;
      if (updatedCount > 0 && (statusFilteredOut || overdueFilteredOut)) {
        await loadDefects();
      }
    } finally {
      for (const b of bulkStatusBtns) b.disabled = false;
      if (bulkClearBtn) bulkClearBtn.disabled = false;
      if (bulkSelectAll) bulkSelectAll.disabled = false;
    }
  }

  if (bulkSelectAll) {
    bulkSelectAll.addEventListener('change', () => {
      const visibleCheckboxes = tbody.querySelectorAll('.defect-select-cb');
      for (const cb of visibleCheckboxes) {
        const idNum = Number(cb.dataset.selectDefectId);
        if (!Number.isInteger(idNum)) continue;
        if (bulkSelectAll.checked) {
          selectedDefectIds.add(idNum);
        } else {
          selectedDefectIds.delete(idNum);
        }
      }
      syncBulkActionBar();
    });
  }

  if (bulkClearBtn) {
    bulkClearBtn.addEventListener('click', () => {
      selectedDefectIds.clear();
      syncBulkActionBar();
    });
  }

  for (const btn of bulkStatusBtns) {
    btn.addEventListener('click', () => {
      const nextStatus = btn.dataset.bulkStatus || '';
      handleBulkStatusUpdate(nextStatus);
    });
  }

  if (registerLoadMore) {
    registerLoadMore.addEventListener('click', () => {
      loadDefects({ append: true });
    });
  }

  if (editForm) {
    editForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (!isInspector || editingId === null) return;
      showInlineError(editError, '');

      const id = editingId;
      const payload = {
        title: editTitle ? editTitle.value : '',
        location: editLocation ? editLocation.value : '',
        category: editCategory ? editCategory.value : 'General',
        priority: editPriority ? editPriority.value : 'Medium',
        status: editStatus ? editStatus.value : 'Open',
        assignee: editAssignee ? editAssignee.value : '',
        due_date: editDueDate ? editDueDate.value : '',
        description: editDescription ? editDescription.value : '',
      };

      if (editSave) editSave.disabled = true;

      try {
        const data = await apiFetch('/api/defects/' + id, {
          method: 'PATCH',
          body: payload,
        });
        if (data && data.summary) {
          renderSummary(data.summary);
        }
        closeEditDialog();
        const msg = 'Defect ' + formatRef(id) + ' updated.';
        showBanner(msg, 'success');
        showToast(msg, 'success');
        await loadDefects();
      } catch (err) {
        const msg = (err && err.message) || 'Unable to update defect.';
        showInlineError(editError, msg);
        showToast(msg, 'error');
      } finally {
        if (editSave) editSave.disabled = false;
      }
    });
  }

  if (photoUploadForm) {
    photoUploadForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      const inputFiles = photoInput && photoInput.files && photoInput.files.length > 0
        ? photoInput.files
        : pendingPhotoRetryDefectId === editingId && reportPhotoQueue.length > 0
          ? reportPhotoQueue.map((item) => item.file)
          : null;
      await uploadPhotoFiles(inputFiles);
    });
  }

  if (unpinDefectBtn) {
    unpinDefectBtn.addEventListener('click', async () => {
      if (editingId === null) return;
      showInlineError(pinCardError, '');

      const id = editingId;
      unpinDefectBtn.disabled = true;
      try {
        const data = await apiFetch('/api/defects/' + id + '/pin', {
          method: 'PUT',
          body: { floor_plan_id: 0, pin_x: 0, pin_y: 0 },
        });
        if (editingId !== id) return;
        const updated = (data && data.defect) || Object.assign({}, defectsById.get(id), {
          floor_plan_id: 0,
          pin_x: 0,
          pin_y: 0,
        });
        replaceDefectRow(updated);
        renderFloorPlanPinCard(updated);
        showToast('Defect ' + formatRef(id) + ' unpinned from floor plan.', 'info');
      } catch (err) {
        if (editingId !== id) return;
        const msg = (err && err.message) || 'Unable to unpin defect.';
        showInlineError(pinCardError, msg);
        showToast(msg, 'error');
      } finally {
        unpinDefectBtn.disabled = false;
      }
    });
  }

  if (noteBody) {
    noteBody.addEventListener('input', () => {
      if (editingId === null) return;
      const key = 'defect_note:' + editingId;
      const val = noteBody.value;
      if (val && val.trim()) {
        draftStore.save(key, { body: val });
      } else {
        draftStore.clear(key);
      }
    });
  }

  if (noteForm) {
    noteForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (editingId === null) return;
      showInlineError(notesError, '');

      const bodyText = noteBody ? noteBody.value.trim() : '';
      if (!bodyText) {
        showInlineError(notesError, 'Enter a field note before posting.');
        return;
      }

      const id = editingId;
      const payload = {
        author: noteAuthor ? noteAuthor.value : '',
        body: bodyText,
      };

      if (noteSubmit) noteSubmit.disabled = true;

      try {
        const data = await apiFetch('/api/defects/' + id + '/notes', {
          method: 'POST',
          body: payload,
        });
        draftStore.clear('defect_note:' + id);
        if (editingId !== id) return;
        if (noteBody) noteBody.value = '';
        if (data && data.note && notesTimeline) {
          const empty = notesTimeline.querySelector('.modal-empty');
          if (empty) empty.remove();
          notesTimeline.appendChild(createNoteItem(data.note));
          updateModalActivityCount(notesTimeline.querySelectorAll('.note-item').length);
        }
        showToast('Field note added.', 'success');
      } catch (err) {
        if (isNetworkError(err)) {
          const queued = addOutboxItem({
            kind: 'note',
            label: 'Note on ' + formatRef(id),
            url: '/api/defects/' + id + '/notes',
            method: 'POST',
            body: payload,
          });
          if (!queued) {
            showInlineError(notesError, STORAGE_FULL_ERROR_MSG);
            showToast(STORAGE_FULL_ERROR_MSG, 'error');
          } else {
            draftStore.clear('defect_note:' + id);
            if (editingId === id && noteBody) noteBody.value = '';
            renderOutboxBar();
            showToast('Note queued offline — will sync when back online.', 'info');
          }
        } else {
          const msg = (err && err.message) || 'Unable to add field note.';
          showInlineError(notesError, msg);
          showToast(msg, 'error');
        }
      } finally {
        if (noteSubmit) noteSubmit.disabled = false;
      }
    });
  }

  if (editCancel) editCancel.addEventListener('click', closeEditDialog);
  if (editClose) editClose.addEventListener('click', closeEditDialog);
  if (editDialog) {
    editDialog.addEventListener('click', (e) => {
      if (e.target === editDialog) {
        closeEditDialog();
      }
    });
  }

  if (deleteConfirm) {
    deleteConfirm.addEventListener('click', async () => {
      if (deletingId === null) return;
      showInlineError(deleteError, '');
      const id = deletingId;
      deleteConfirm.disabled = true;

      try {
        await apiFetch('/api/defects/' + id, { method: 'DELETE' });
        defectsById.delete(id);
        selectedDefectIds.delete(Number(id));
        allLoadedDefects = allLoadedDefects.filter((d) => Number(d.id) !== Number(id));
        totalMatchingCount = Math.max(0, totalMatchingCount - 1);
        const row = tbody.querySelector('tr[data-defect-id="' + id + '"]');
        if (row) {
          row.remove();
        }
        syncBulkActionBar();
        if (defectsById.size === 0 && !hasMoreDefects) {
          tbody.replaceChildren(createEmptyRow(hasActiveFilters()));
        }
        updateRegisterNote(totalMatchingCount);
        updatePaginationUI();
        closeDeleteDialog();
        const msg = 'Defect ' + formatRef(id) + ' deleted.';
        showBanner(msg, 'success');
        showToast(msg, 'success');
        if (defectsById.size === 0 && hasMoreDefects) {
          await loadDefects();
        } else {
          await refreshSummary();
        }
      } catch (err) {
        const msg = (err && err.message) || 'Unable to delete defect.';
        showInlineError(deleteError, msg);
        showToast(msg, 'error');
      } finally {
        deleteConfirm.disabled = false;
      }
    });
  }

  if (deleteCancel) deleteCancel.addEventListener('click', closeDeleteDialog);
  if (deleteClose) deleteClose.addEventListener('click', closeDeleteDialog);
  if (deleteDialog) {
    deleteDialog.addEventListener('click', (e) => {
      if (e.target === deleteDialog) {
        closeDeleteDialog();
      }
    });
  }

  if (offlineOutboxSync) {
    offlineOutboxSync.addEventListener('click', () => {
      flushOutbox({ manual: true });
    });
  }

  if (offlineOutboxClear) {
    offlineOutboxClear.addEventListener('click', async () => {
      const items = getOutboxItems();
      const keysToRemove = [];
      for (const item of items) {
        if (item && Array.isArray(item.mediaKeys)) {
          for (const key of item.mediaKeys) {
            if (key) keysToRemove.push(key);
          }
        }
      }
      await cleanupMediaKeys(keysToRemove);
      clearOutboxItems();
      renderOutboxBar();
      showToast('Queued offline changes discarded.', 'info');
    });
  }

  window.addEventListener('online', () => {
    flushOutbox();
  });

  applyInitialFilterURLParams();
  syncStatusTabs(filterStatus ? filterStatus.value : '');
  updateExportLink();
  renderOutboxBar();
  if ((typeof navigator === 'undefined' || navigator.onLine !== false) && getOutboxCount() > 0) {
    flushOutbox();
  }
  loadTeamUsers();
  loadDefects();
})();
