(() => {
  'use strict';

  const TOAST_DURATION_MS = 3500;
  const MAX_TOASTS = 4;
  const BASE_MIN_ZOOM = 0.1;
  const FLOOR_MIN_ZOOM = 0.04;
  const MAX_ZOOM = 5.0;
  const ZOOM_STEP = 1.25;
  const ALLOWED_PLAN_TYPES = new Set([
    'application/pdf',
    'image/png',
    'image/jpeg',
    'image/webp',
  ]);
  const ALLOWED_PLAN_EXTS = /\.(pdf|png|jpe?g|webp)$/i;

  // ---------------------------------------------------------------------------
  // 1. Toast Notifications & Shared Helpers
  // ---------------------------------------------------------------------------
  const toastRegion = document.getElementById('toast-region');

  function getSiteInspect() {
    return typeof window !== 'undefined' && window.SiteInspect ? window.SiteInspect : null;
  }

  function showToast(message, tone) {
    const si = getSiteInspect();
    if (si && typeof si.showToast === 'function') {
      si.showToast(message, tone);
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

  function formatRef(id) {
    return '#' + String(id).padStart(3, '0');
  }

  function formatBytes(bytes) {
    const n = Number(bytes) || 0;
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / (1024 * 1024)).toFixed(1) + ' MB';
  }

  function formatShortTime(ts) {
    const si = getSiteInspect();
    if (si && typeof si.formatShortTime === 'function') {
      return si.formatShortTime(ts);
    }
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

  function clamp(value, min, max) {
    return Math.min(max, Math.max(min, value));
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

  function isSafePlanURL(url) {
    return typeof url === 'string' && url.startsWith('/api/floor-plans/');
  }

  function isSafePhotoURL(url) {
    return typeof url === 'string' && url.startsWith('/api/defects/');
  }

  function isPdfFile(file) {
    if (!file) return false;
    return file.type === 'application/pdf' || /\.pdf$/i.test(file.name || '');
  }

  function validatePlanFile(file) {
    if (!file) {
      return 'Select a PDF, PNG, JPEG, or WebP floor plan file.';
    }
    const typeOk = file.type && ALLOWED_PLAN_TYPES.has(file.type);
    const extOk = ALLOWED_PLAN_EXTS.test(file.name || '');
    if (!typeOk && !extOk) {
      return 'Only PDF, PNG, JPEG, or WebP floor plans are supported.';
    }
    if (file.size <= 0) {
      return 'The selected file is empty.';
    }
    return null;
  }

  const csrfMeta = document.querySelector('meta[name="csrf-token"]');
  const csrfToken = csrfMeta ? csrfMeta.getAttribute('content') || '' : '';

  const userRole = ((document.body && document.body.dataset.userRole) || 'inspector').toLowerCase();
  const isInspector = userRole === 'admin' || userRole === 'inspector';
  const isContractor = userRole === 'contractor';
  const isViewer = userRole === 'viewer';

  const OFFLINE_ERROR_MSG =
    'Connection lost — your notes are still here. Check your signal and tap again to retry.';

  function isNetworkError(err) {
    const si = getSiteInspect();
    if (si && typeof si.isNetworkError === 'function') {
      return si.isNetworkError(err);
    }
    if (err && err.name === 'AbortError') {
      return false;
    }
    if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      return true;
    }
    if (!err) return false;
    if (err.isNetworkError) return true;
    if (err.status) return false;
    return err.name === 'TypeError';
  }

  async function apiFetch(url, options) {
    const si = getSiteInspect();
    if (si && typeof si.apiFetch === 'function') {
      return si.apiFetch(url, options);
    }
    const opts = options || {};
    const method = (opts.method || 'GET').toUpperCase();
    const isFormData = typeof FormData !== 'undefined' && opts.body instanceof FormData;
    const headers = { Accept: 'application/json' };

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
      throw err;
    }

    return payload;
  }

  function uploadFloorPlanWithProgress(formData, onProgress) {
    const si = getSiteInspect();
    if (si && typeof si.uploadWithProgress === 'function') {
      return si.uploadWithProgress('/api/floor-plans', formData, { onProgress });
    }
    return apiFetch('/api/floor-plans', {
      method: 'POST',
      body: formData,
    });
  }

  const fallbackDraftStore = {
    save(key, data) {
      if (!key || typeof window === 'undefined') return false;
      try {
        window.localStorage.setItem('siteinspect_draft:' + key, JSON.stringify(data));
        return true;
      } catch (_) {
        return false;
      }
    },
    load(key) {
      if (!key || typeof window === 'undefined') return null;
      try {
        const raw = window.localStorage.getItem('siteinspect_draft:' + key);
        return raw === null ? null : JSON.parse(raw);
      } catch (_) {
        return null;
      }
    },
    clear(key) {
      if (!key || typeof window === 'undefined') return false;
      try {
        window.localStorage.removeItem('siteinspect_draft:' + key);
        return true;
      } catch (_) {
        return false;
      }
    },
  };

  function getDraftStore() {
    const si = getSiteInspect();
    if (si && si.draftStore) {
      return si.draftStore;
    }
    return fallbackDraftStore;
  }

  // ---------------------------------------------------------------------------
  // 3. DOM References
  // ---------------------------------------------------------------------------
  const toggleUploadBtn = document.getElementById('fp-toggle-upload');
  const emptyUploadBtn = document.getElementById('fp-empty-upload-btn');
  const uploadModal = document.getElementById('fp-upload-modal');
  const uploadPanel = document.getElementById('fp-upload-panel');
  const uploadCloseBtn = document.getElementById('fp-upload-close');
  const uploadCancelBtn = document.getElementById('fp-upload-cancel');
  const uploadForm = document.getElementById('fp-upload-form');
  const uploadError = document.getElementById('fp-upload-error');
  const uploadNameInput = document.getElementById('fp-name');
  const uploadLevelInput = document.getElementById('fp-level');
  const dropzone = document.getElementById('fp-dropzone');
  const fileInput = document.getElementById('fp-file-input');
  const fileSelectedLabel = document.getElementById('fp-file-selected');
  const uploadProgressWrap = document.getElementById('fp-upload-progress-wrap');
  const uploadProgressLabel = document.getElementById('fp-upload-progress-label');
  const uploadProgressPct = document.getElementById('fp-upload-progress-pct');
  const uploadProgressBar = document.getElementById('fp-upload-progress');
  const uploadStatusLabel = document.getElementById('fp-upload-status');
  const uploadSubmitBtn = document.getElementById('fp-upload-submit');

  const modeBanner = document.getElementById('fp-mode-banner');
  const modeBannerText = document.getElementById('fp-mode-banner-text');
  const modeCancelBtn = document.getElementById('fp-mode-cancel');

  const plansCountEl = document.getElementById('fp-plans-count');
  const planSearchInput = document.getElementById('fp-plan-search');
  const planListEl = document.getElementById('fp-plan-list');

  const zoomOutBtn = document.getElementById('fp-zoom-out');
  const zoomInBtn = document.getElementById('fp-zoom-in');
  const zoomResetBtn = document.getElementById('fp-zoom-reset');
  const zoomLevelEl = document.getElementById('fp-zoom-level');
  const pinModeBtn = document.getElementById('fp-pin-mode-btn');
  const unpinnedSelect = document.getElementById('fp-unpinned-select');

  const filterStatus = document.getElementById('fp-filter-status');
  const filterPriority = document.getElementById('fp-filter-priority');
  const filterCategory = document.getElementById('fp-filter-category');

  const canvasViewport = document.getElementById('fp-canvas-viewport');
  const canvasEmpty = document.getElementById('fp-canvas-empty');
  const canvasStage = document.getElementById('fp-canvas-stage');
  const imageWrapper = document.getElementById('fp-image-wrapper');
  const planImage = document.getElementById('fp-plan-image');
  const pinsLayer = document.getElementById('fp-pins-layer');
  const kbCrosshair = document.getElementById('fp-kb-crosshair');
  const canvasMeta = document.getElementById('fp-canvas-meta');
  const activePlanNameEl = document.getElementById('fp-active-plan-name');
  const activePlanStatsEl = document.getElementById('fp-active-plan-stats');

  const inspector = document.getElementById('fp-inspector');
  const inspectorCloseBtn = document.getElementById('fp-inspector-close');
  const inspectorRef = document.getElementById('fp-inspector-ref');
  const inspectorOverdue = document.getElementById('fp-inspector-overdue');
  const inspectorTitle = document.getElementById('fp-inspector-title');
  const inspectorStatus = document.getElementById('fp-inspector-status');
  const inspectorPriority = document.getElementById('fp-inspector-priority');
  const inspectorCategory = document.getElementById('fp-inspector-category');
  const inspectorLocation = document.getElementById('fp-inspector-location');
  const inspectorAssignee = document.getElementById('fp-inspector-assignee');
  const inspectorDue = document.getElementById('fp-inspector-due');
  const inspectorDesc = document.getElementById('fp-inspector-desc');
  const inspectorPhotoWrap = document.getElementById('fp-inspector-photo-wrap');
  const inspectorPhoto = document.getElementById('fp-inspector-photo');
  const inspectorMoveBtn = document.getElementById('fp-inspector-move');
  const inspectorUnpinBtn = document.getElementById('fp-inspector-unpin');
  const inspectorRegisterLink = document.getElementById('fp-inspector-register-link');
  const inspectorRoleActions = document.getElementById('fp-inspector-role-actions');
  const fpActionStartWork = document.getElementById('fp-action-start-work');
  const fpActionSubmitReview = document.getElementById('fp-action-submit-review');
  const fpActionVerifyResolve = document.getElementById('fp-action-verify-resolve');
  const fpActionReopenReject = document.getElementById('fp-action-reopen-reject');

  const createDialog = document.getElementById('fp-create-dialog');
  const createCloseBtn = document.getElementById('fp-create-close');
  const createCancelBtn = document.getElementById('fp-create-cancel');
  const createForm = document.getElementById('fp-create-form');
  const createCoords = document.getElementById('fp-create-coords');
  const createError = document.getElementById('fp-create-error');
  const createTitle = document.getElementById('fp-create-title');
  const createLocation = document.getElementById('fp-create-location');
  const createCategory = document.getElementById('fp-create-category');
  const createPriority = document.getElementById('fp-create-priority');
  const createAssignee = document.getElementById('fp-create-assignee');
  const createDescription = document.getElementById('fp-create-description');
  const createSubmitBtn = document.getElementById('fp-create-submit');

  const deleteDialog = document.getElementById('fp-delete-dialog');
  const deleteCloseBtn = document.getElementById('fp-delete-close');
  const deleteCancelBtn = document.getElementById('fp-delete-cancel');
  const deleteConfirmBtn = document.getElementById('fp-delete-confirm');
  const deleteTarget = document.getElementById('fp-delete-target');
  const deleteError = document.getElementById('fp-delete-error');

  if (!planListEl || !canvasViewport) {
    return;
  }

  // ---------------------------------------------------------------------------
  // 4. State
  // ---------------------------------------------------------------------------
  let plans = [];
  const plansById = new Map();
  let defects = [];
  const defectsById = new Map();
  let teamUsers = [];

  let activePlanId = null;
  let selectedDefectId = null;
  let deletingPlanId = null;
  let selectedUploadFile = null;
  let isOfflineSnapshot = false;

  // Interaction mode: 'pan' | 'create-pin' | 'move-pin' | 'place-existing'
  let mode = 'pan';
  let pendingDefectId = null;
  let pendingCoords = null;
  let inspectorPhotoSeq = 0;
  const kbCursor = { x: 0.5, y: 0.5, active: false };

  // Pan & Zoom state
  let scale = 1;
  let panX = 0;
  let panY = 0;
  let isPanning = false;
  let didDrag = false;
  let pointerId = null;
  let dragStartX = 0;
  let dragStartY = 0;
  let dragOriginPanX = 0;
  let dragOriginPanY = 0;

  const activePointers = new Map();
  let isPinching = false;
  let pinchEndedAt = 0;
  let pinchStartDist = 0;
  let pinchStartScale = 1;
  let pinchStartPanX = 0;
  let pinchStartPanY = 0;
  let pinchStartMidX = 0;
  let pinchStartMidY = 0;

  // ---------------------------------------------------------------------------
  // 5. Upload Panel
  // ---------------------------------------------------------------------------
  function setUploadPanelOpen(isOpen, shouldFocus) {
    if (isOpen && isOfflineSnapshot) {
      showToast('Offline snapshot is read-only. Reconnect to upload floor plans.', 'info');
      return;
    }
    if (uploadModal) {
      if (isOpen) {
        showInlineError(uploadError, '');
        if (!uploadModal.open) {
          uploadModal.showModal();
        }
        if (shouldFocus && uploadNameInput) {
          uploadNameInput.focus();
        }
      } else if (uploadModal.open) {
        uploadModal.close();
      }
      return;
    }

    if (!uploadPanel) return;
    uploadPanel.classList.toggle('is-collapsed', !isOpen);
    if (toggleUploadBtn) {
      toggleUploadBtn.setAttribute('aria-expanded', isOpen ? 'true' : 'false');
    }
    if (isOpen && shouldFocus && uploadNameInput) {
      uploadNameInput.focus();
    }
  }

  function setSelectedUploadFile(file) {
    selectedUploadFile = file || null;
    if (fileSelectedLabel) {
      if (!selectedUploadFile) {
        fileSelectedLabel.textContent = '';
      } else {
        const kind = isPdfFile(selectedUploadFile) ? 'PDF' : 'Image';
        fileSelectedLabel.textContent =
          selectedUploadFile.name + ' (' + kind + ' · ' + formatBytes(selectedUploadFile.size) + ')';
      }
    }

    if (uploadStatusLabel) {
      if (selectedUploadFile && isPdfFile(selectedUploadFile)) {
        uploadStatusLabel.textContent =
          'PDF selected — page 1 will be rendered as the floor plan sheet.';
        uploadStatusLabel.classList.remove('is-hidden');
      } else {
        uploadStatusLabel.textContent = '';
        uploadStatusLabel.classList.add('is-hidden');
      }
    }

    if (
      selectedUploadFile &&
      uploadNameInput &&
      !uploadNameInput.value.trim() &&
      selectedUploadFile.name
    ) {
      const stripped = selectedUploadFile.name.replace(/\.[^.]+$/, '').replace(/[_-]+/g, ' ').trim();
      if (stripped) {
        uploadNameInput.value = stripped.slice(0, 120);
      }
    }
  }

  if (toggleUploadBtn) {
    toggleUploadBtn.addEventListener('click', () => {
      if (uploadModal) {
        setUploadPanelOpen(!uploadModal.open, true);
      } else {
        const willOpen = uploadPanel && uploadPanel.classList.contains('is-collapsed');
        setUploadPanelOpen(Boolean(willOpen), Boolean(willOpen));
      }
    });
  }

  if (emptyUploadBtn) {
    emptyUploadBtn.addEventListener('click', () => {
      setUploadPanelOpen(true, true);
    });
  }

  if (uploadCloseBtn) {
    uploadCloseBtn.addEventListener('click', () => {
      setUploadPanelOpen(false, false);
    });
  }

  if (uploadCancelBtn) {
    uploadCancelBtn.addEventListener('click', () => {
      setUploadPanelOpen(false, false);
    });
  }

  if (uploadModal) {
    uploadModal.addEventListener('click', (e) => {
      if (e.target === uploadModal) {
        setUploadPanelOpen(false, false);
      }
    });
  }

  if (fileInput) {
    fileInput.addEventListener('change', () => {
      const file = fileInput.files && fileInput.files[0] ? fileInput.files[0] : null;
      showInlineError(uploadError, '');
      if (file) {
        const err = validatePlanFile(file);
        if (err) {
          showInlineError(uploadError, err);
          setSelectedUploadFile(null);
          fileInput.value = '';
          return;
        }
      }
      setSelectedUploadFile(file);
    });
  }

  if (dropzone) {
    dropzone.addEventListener('dragenter', (e) => {
      e.preventDefault();
      dropzone.classList.add('is-dragover');
    });
    dropzone.addEventListener('dragover', (e) => {
      e.preventDefault();
      dropzone.classList.add('is-dragover');
    });
    dropzone.addEventListener('dragleave', (e) => {
      if (e.relatedTarget && dropzone.contains(e.relatedTarget)) return;
      dropzone.classList.remove('is-dragover');
    });
    dropzone.addEventListener('drop', (e) => {
      e.preventDefault();
      dropzone.classList.remove('is-dragover');
      const file = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
      if (!file) return;
      showInlineError(uploadError, '');
      const err = validatePlanFile(file);
      if (err) {
        showInlineError(uploadError, err);
        showToast(err, 'error');
        return;
      }
      setSelectedUploadFile(file);
    });
  }

  if (uploadForm) {
    uploadForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      showInlineError(uploadError, '');

      const name = uploadNameInput ? uploadNameInput.value.trim() : '';
      const level = uploadLevelInput ? uploadLevelInput.value.trim() : '';
      const file = selectedUploadFile || (fileInput && fileInput.files && fileInput.files[0]);

      if (!name) {
        showInlineError(uploadError, 'Enter a name for this floor plan.');
        return;
      }
      const fileErr = validatePlanFile(file);
      if (fileErr) {
        showInlineError(uploadError, fileErr);
        return;
      }

      const formData = new FormData();
      formData.append('name', name);
      formData.append('level', level);
      formData.append('file', file);

      const convertingPdf = isPdfFile(file);
      if (uploadSubmitBtn) {
        uploadSubmitBtn.disabled = true;
        uploadSubmitBtn.textContent = convertingPdf ? 'Converting PDF…' : 'Uploading…';
      }
      if (uploadProgressBar) uploadProgressBar.value = 0;
      if (uploadProgressPct) uploadProgressPct.textContent = '0%';
      if (uploadProgressLabel) uploadProgressLabel.textContent = 'Uploading drawing…';
      if (uploadProgressWrap) uploadProgressWrap.classList.remove('is-hidden');
      if (uploadStatusLabel) {
        uploadStatusLabel.textContent = convertingPdf
          ? 'Rendering PDF page 1 to a high-resolution floor plan image…'
          : 'Uploading floor plan image…';
        uploadStatusLabel.classList.remove('is-hidden');
      }

      try {
        const data = await uploadFloorPlanWithProgress(formData, (progress) => {
          const pct = clamp(Number(progress && progress.percent) || 0, 0, 100);
          if (uploadProgressBar) uploadProgressBar.value = pct;
          if (uploadProgressPct) uploadProgressPct.textContent = pct + '%';
          if (uploadProgressLabel) {
            uploadProgressLabel.textContent =
              pct >= 100 && convertingPdf
                ? 'Rendering PDF page 1…'
                : 'Uploading drawing…';
          }
        });
        const created = data && data.floor_plan ? data.floor_plan : null;
        if (created) {
          plans.unshift(created);
          plansById.set(Number(created.id), created);
          renderPlanList();
          selectPlan(Number(created.id));
        } else {
          await loadData();
        }
        uploadForm.reset();
        setSelectedUploadFile(null);
        setUploadPanelOpen(false, false);
        showToast(
          created ? 'Floor plan "' + created.name + '" uploaded.' : 'Floor plan uploaded.',
          'success'
        );
      } catch (err) {
        const msg = isNetworkError(err)
          ? 'Connection lost during upload — check your signal and click "Upload plan" to retry.'
          : (err && err.message) || 'Unable to upload floor plan.';
        showInlineError(uploadError, msg);
        showToast(msg, 'error');
      } finally {
        if (uploadSubmitBtn) {
          uploadSubmitBtn.disabled = false;
          uploadSubmitBtn.textContent = 'Upload plan';
        }
        if (uploadProgressWrap) uploadProgressWrap.classList.add('is-hidden');
        if (uploadProgressBar) uploadProgressBar.value = 0;
        if (uploadProgressPct) uploadProgressPct.textContent = '0%';
        if (uploadProgressLabel) uploadProgressLabel.textContent = 'Uploading drawing…';
        if (uploadStatusLabel) {
          uploadStatusLabel.textContent = '';
          uploadStatusLabel.classList.add('is-hidden');
        }
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 6. Mode Management (Pan / Create Pin / Move Pin / Place Existing Defect)
  // ---------------------------------------------------------------------------
  function renderKbCrosshair() {
    if (!kbCrosshair) return;
    if (!kbCursor.active || mode === 'pan' || !activePlanId) {
      kbCrosshair.classList.add('is-hidden');
      return;
    }
    kbCrosshair.style.left = (kbCursor.x * 100).toFixed(2) + '%';
    kbCrosshair.style.top = (kbCursor.y * 100).toFixed(2) + '%';
    kbCrosshair.classList.remove('is-hidden');
  }

  function resetKbCrosshair() {
    kbCursor.x = 0.5;
    kbCursor.y = 0.5;
    kbCursor.active = false;
    if (kbCrosshair) {
      kbCrosshair.classList.add('is-hidden');
    }
  }

  function getModeBannerBaseText() {
    if (mode === 'create-pin') {
      return 'Tap drawing to place pin';
    }
    if (mode === 'move-pin' && pendingDefectId) {
      const d = defectsById.get(pendingDefectId);
      const label = d ? formatRef(d.id) + ' (' + d.title + ')' : formatRef(pendingDefectId);
      return 'Tap drawing to move pin for ' + label;
    }
    if (mode === 'place-existing' && pendingDefectId) {
      const d = defectsById.get(pendingDefectId);
      const label = d ? formatRef(d.id) + ' — ' + d.title : formatRef(pendingDefectId);
      return 'Tap drawing to place pin for ' + label;
    }
    return '';
  }

  function updateModeBannerText() {
    if (!modeBannerText) return;
    const base = getModeBannerBaseText();
    if (!base) return;
    if (kbCursor.active) {
      const px = Math.round(kbCursor.x * 100);
      const py = Math.round(kbCursor.y * 100);
      modeBannerText.textContent =
        base + ' · Crosshair at ' + px + '%, ' + py + '% (Enter to place)';
    } else {
      modeBannerText.textContent = base;
    }
  }

  function renderUnpinnedSelect() {
    if (!unpinnedSelect) return;
    const unpinned = defects.filter((d) => !(Number(d.floor_plan_id) > 0));
    const fragment = document.createDocumentFragment();

    const placeholder = document.createElement('option');
    placeholder.value = '';
    placeholder.textContent =
      unpinned.length > 0
        ? 'Pin existing (' + unpinned.length + ' unpinned)…'
        : 'All defects pinned';
    fragment.appendChild(placeholder);

    for (const d of unpinned) {
      const opt = document.createElement('option');
      opt.value = String(d.id);
      const title = (d.title || 'Untitled').trim();
      const shortTitle = title.length > 60 ? title.slice(0, 57) + '…' : title;
      opt.textContent = formatRef(d.id) + ' — ' + shortTitle;
      fragment.appendChild(opt);
    }

    unpinnedSelect.replaceChildren(fragment);
    unpinnedSelect.value = '';
    unpinnedSelect.disabled = isOfflineSnapshot || unpinned.length === 0 || !activePlanId;
  }

  function setMode(nextMode, defectId) {
    resetKbCrosshair();

    if ((!isInspector || isOfflineSnapshot) && nextMode !== 'pan') {
      if (isOfflineSnapshot && nextMode !== 'pan') {
        showToast('Offline snapshot is read-only. Reconnect to make changes.', 'info');
      }
      mode = 'pan';
      pendingDefectId = null;
      return;
    }
    mode = nextMode;
    pendingDefectId = defectId ? Number(defectId) : null;

    const isPinning = mode !== 'pan';
    canvasViewport.classList.toggle('is-pin-mode', isPinning);

    if (pinModeBtn) {
      const isCreate = mode === 'create-pin';
      pinModeBtn.classList.toggle('is-active', isCreate);
      pinModeBtn.setAttribute('aria-pressed', isCreate ? 'true' : 'false');
    }

    if (!modeBanner || !modeBannerText) return;

    const base = getModeBannerBaseText();
    if (base) {
      modeBannerText.textContent = base;
      modeBanner.classList.remove('is-hidden');
    } else {
      modeBanner.classList.add('is-hidden');
    }
  }

  if (pinModeBtn) {
    pinModeBtn.addEventListener('click', () => {
      if (!activePlanId) {
        showToast('Upload or select a floor plan first.', 'info');
        return;
      }
      if (mode === 'create-pin') {
        setMode('pan');
      } else {
        setMode('create-pin');
      }
    });
  }

  if (unpinnedSelect) {
    unpinnedSelect.addEventListener('change', () => {
      const chosenId = Number(unpinnedSelect.value);
      unpinnedSelect.value = '';
      if (!chosenId) return;
      if (!activePlanId) {
        showToast('Upload or select a floor plan first.', 'info');
        return;
      }
      setMode('place-existing', chosenId);
    });
  }

  if (modeCancelBtn) {
    modeCancelBtn.addEventListener('click', () => {
      setMode('pan');
      clearUrlQuery();
    });
  }

  function clearUrlQuery() {
    if (window.history && window.history.replaceState) {
      const url = new URL(window.location.href);
      url.searchParams.delete('pinDefect');
      window.history.replaceState({}, '', url.pathname + (url.search ? url.search : ''));
    }
  }

  // ---------------------------------------------------------------------------
  // 7. Pan & Zoom
  // ---------------------------------------------------------------------------
  function computeFitScale() {
    if (!canvasViewport || !planImage || !planImage.naturalWidth || !planImage.naturalHeight) {
      return 1;
    }
    const vpRect = canvasViewport.getBoundingClientRect();
    if (!vpRect || vpRect.width <= 0 || vpRect.height <= 0) {
      return 1;
    }
    const pad = 32;
    const availW = Math.max(100, vpRect.width - pad * 2);
    const availH = Math.max(100, vpRect.height - pad * 2);
    const imgW = planImage.offsetWidth || planImage.naturalWidth;
    const imgH = planImage.offsetHeight || planImage.naturalHeight;
    if (!imgW || !imgH) {
      return 1;
    }
    return clamp(Math.min(availW / imgW, availH / imgH, 1), FLOOR_MIN_ZOOM, MAX_ZOOM);
  }

  function getMinZoom() {
    return clamp(Math.min(BASE_MIN_ZOOM, computeFitScale() * 0.5), FLOOR_MIN_ZOOM, BASE_MIN_ZOOM);
  }

  function applyTransform() {
    if (!canvasStage) return;
    canvasStage.style.transform =
      'translate(' + panX.toFixed(1) + 'px, ' + panY.toFixed(1) + 'px) scale(' + scale.toFixed(4) + ')';
    if (zoomLevelEl) {
      zoomLevelEl.textContent = Math.max(1, Math.round(scale * 100)) + '%';
    }
    const invPinScale = clamp(1 / Math.pow(scale, 0.75), 0.45, 3.5);
    if (pinsLayer) {
      pinsLayer.style.setProperty('--pin-scale', invPinScale.toFixed(3));
    }
    if (zoomOutBtn) {
      zoomOutBtn.disabled = !activePlanId || scale <= getMinZoom() + 0.001;
    }
    if (zoomInBtn) {
      zoomInBtn.disabled = !activePlanId || scale >= MAX_ZOOM - 0.001;
    }
  }

  function resetView() {
    if (!canvasViewport || !planImage || !planImage.naturalWidth || !planImage.naturalHeight) {
      scale = 1;
      panX = 0;
      panY = 0;
      applyTransform();
      return;
    }

    const vpRect = canvasViewport.getBoundingClientRect();
    if (!vpRect || vpRect.width <= 0 || vpRect.height <= 0) {
      scale = 1;
      panX = 0;
      panY = 0;
      applyTransform();
      return;
    }
    const imgW = planImage.offsetWidth || planImage.naturalWidth;
    const imgH = planImage.offsetHeight || planImage.naturalHeight;

    scale = computeFitScale();
    panX = (vpRect.width - imgW * scale) / 2;
    panY = (vpRect.height - imgH * scale) / 2;
    applyTransform();
  }

  function zoomAt(factor, clientX, clientY) {
    if (!activePlanId || !canvasViewport) return;
    const rect = canvasViewport.getBoundingClientRect();
    const cx = clientX !== undefined ? clientX - rect.left : rect.width / 2;
    const cy = clientY !== undefined ? clientY - rect.top : rect.height / 2;

    const nextScale = clamp(scale * factor, getMinZoom(), MAX_ZOOM);
    if (nextScale === scale) return;

    const ratio = nextScale / scale;
    panX = cx - (cx - panX) * ratio;
    panY = cy - (cy - panY) * ratio;
    scale = nextScale;
    applyTransform();
  }

  if (zoomInBtn) {
    zoomInBtn.addEventListener('click', () => zoomAt(ZOOM_STEP));
  }
  if (zoomOutBtn) {
    zoomOutBtn.addEventListener('click', () => zoomAt(1 / ZOOM_STEP));
  }
  if (zoomResetBtn) {
    zoomResetBtn.addEventListener('click', () => resetView());
  }

  canvasViewport.addEventListener(
    'wheel',
    (e) => {
      if (!activePlanId) return;
      e.preventDefault();
      const factor = e.deltaY < 0 ? 1.15 : 1 / 1.15;
      zoomAt(factor, e.clientX, e.clientY);
    },
    { passive: false }
  );

  function beginPinch() {
    if (activePointers.size < 2) return;
    const iter = activePointers.values();
    const p1 = iter.next().value;
    const p2 = iter.next().value;
    const dist = Math.hypot(p2.x - p1.x, p2.y - p1.y);
    if (dist <= 0) return;
    const rect = canvasViewport.getBoundingClientRect();
    isPinching = true;
    isPanning = false;
    pointerId = null;
    didDrag = true;
    pinchEndedAt = Date.now() + 400;
    canvasViewport.classList.remove('is-dragging');
    pinchStartDist = dist;
    pinchStartScale = scale;
    pinchStartPanX = panX;
    pinchStartPanY = panY;
    pinchStartMidX = (p1.x + p2.x) / 2 - rect.left;
    pinchStartMidY = (p1.y + p2.y) / 2 - rect.top;
  }

  canvasViewport.addEventListener('pointerdown', (e) => {
    if (!activePlanId) return;
    if (e.pointerType === 'mouse' && e.button !== 0) return;
    if (
      activePointers.size === 0 &&
      e.target &&
      e.target.closest &&
      e.target.closest('.fp-pin, .fp-mode-banner')
    ) {
      return;
    }

    if (activePointers.size === 0) {
      didDrag = false;
      pinchEndedAt = 0;
    }

    activePointers.set(e.pointerId, { x: e.clientX, y: e.clientY });

    if (activePointers.size === 2) {
      beginPinch();
      return;
    }

    if (activePointers.size === 1) {
      isPanning = true;
      pointerId = e.pointerId;
      dragStartX = e.clientX;
      dragStartY = e.clientY;
      dragOriginPanX = panX;
      dragOriginPanY = panY;
    }
  });

  canvasViewport.addEventListener('pointermove', (e) => {
    if (!activePointers.has(e.pointerId)) return;
    activePointers.set(e.pointerId, { x: e.clientX, y: e.clientY });

    if (activePointers.size >= 2) {
      if (!isPinching) {
        beginPinch();
      }
      const iter = activePointers.values();
      const p1 = iter.next().value;
      const p2 = iter.next().value;
      const dist = Math.hypot(p2.x - p1.x, p2.y - p1.y);
      if (isPinching && pinchStartDist > 0 && dist > 0) {
        const rect = canvasViewport.getBoundingClientRect();
        const midX = (p1.x + p2.x) / 2 - rect.left;
        const midY = (p1.y + p2.y) / 2 - rect.top;
        const nextScale = clamp(pinchStartScale * (dist / pinchStartDist), getMinZoom(), MAX_ZOOM);
        const ratio = nextScale / pinchStartScale;
        panX = midX - (pinchStartMidX - pinchStartPanX) * ratio;
        panY = midY - (pinchStartMidY - pinchStartPanY) * ratio;
        scale = nextScale;
        applyTransform();
      }
      return;
    }

    if (!isPanning || e.pointerId !== pointerId) return;
    const dx = e.clientX - dragStartX;
    const dy = e.clientY - dragStartY;
    if (!didDrag && Math.hypot(dx, dy) > 4) {
      didDrag = true;
      canvasViewport.classList.add('is-dragging');
      try {
        canvasViewport.setPointerCapture(e.pointerId);
      } catch (_) {
        // Ignore if pointer capture is unsupported.
      }
    }
    if (didDrag) {
      panX = dragOriginPanX + dx;
      panY = dragOriginPanY + dy;
      applyTransform();
    }
  });

  function stopPanning(e) {
    if (e && e.pointerId !== undefined) {
      activePointers.delete(e.pointerId);
      try {
        if (canvasViewport.hasPointerCapture && canvasViewport.hasPointerCapture(e.pointerId)) {
          canvasViewport.releasePointerCapture(e.pointerId);
        }
      } catch (_) {
        // Ignore.
      }
    }

    if (isPinching) {
      pinchEndedAt = Date.now() + 400;
      didDrag = true;
      if (activePointers.size === 1) {
        const entry = activePointers.entries().next().value;
        isPinching = false;
        isPanning = true;
        pointerId = entry[0];
        dragStartX = entry[1].x;
        dragStartY = entry[1].y;
        dragOriginPanX = panX;
        dragOriginPanY = panY;
        return;
      }
      if (activePointers.size < 2) {
        isPinching = false;
      }
    }

    if (!isPanning && activePointers.size === 0) return;
    if (activePointers.size === 0) {
      isPanning = false;
      pointerId = null;
      canvasViewport.classList.remove('is-dragging');
    } else if (e && pointerId !== null && e.pointerId === pointerId) {
      isPanning = false;
      pointerId = null;
      canvasViewport.classList.remove('is-dragging');
    }
  }

  canvasViewport.addEventListener('pointerup', stopPanning);
  canvasViewport.addEventListener('pointercancel', stopPanning);

  canvasViewport.addEventListener('click', (e) => {
    if (!activePlanId || !imageWrapper) return;
    if (didDrag || activePointers.size > 0 || Date.now() < pinchEndedAt) {
      didDrag = false;
      return;
    }
    if (e.target && e.target.closest && e.target.closest('.fp-pin, .fp-mode-banner')) {
      return;
    }

    resetKbCrosshair();
    if (mode !== 'pan') {
      updateModeBannerText();
    }

    const rect = imageWrapper.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) return;
    const insideImage =
      e.clientX >= rect.left &&
      e.clientX <= rect.right &&
      e.clientY >= rect.top &&
      e.clientY <= rect.bottom;
    if (!insideImage) {
      if (mode === 'pan') {
        selectDefect(null);
      }
      return;
    }

    const x = clamp((e.clientX - rect.left) / rect.width, 0, 1);
    const y = clamp((e.clientY - rect.top) / rect.height, 0, 1);

    if (mode === 'create-pin') {
      openCreateDefectDialog(x, y);
    } else if ((mode === 'move-pin' || mode === 'place-existing') && pendingDefectId) {
      placeExistingDefectPin(pendingDefectId, activePlanId, x, y);
    } else {
      selectDefect(null);
    }
  });

  function isAnyDialogOpen() {
    return Boolean(
      (uploadModal && uploadModal.open) ||
        (createDialog && createDialog.open) ||
        (deleteDialog && deleteDialog.open)
    );
  }

  canvasViewport.addEventListener('keydown', (e) => {
    if (!activePlanId || isAnyDialogOpen()) return;
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    if (
      e.target !== canvasViewport &&
      e.target &&
      e.target.closest &&
      e.target.closest('button, input, select, textarea, a')
    ) {
      return;
    }

    if (e.key === '+' || e.key === '=') {
      e.preventDefault();
      zoomAt(ZOOM_STEP);
      return;
    }
    if (e.key === '-' || e.key === '_') {
      e.preventDefault();
      zoomAt(1 / ZOOM_STEP);
      return;
    }
    if (e.key === '0') {
      e.preventDefault();
      resetView();
      return;
    }

    const isArrow =
      e.key === 'ArrowUp' ||
      e.key === 'ArrowDown' ||
      e.key === 'ArrowLeft' ||
      e.key === 'ArrowRight';

    if (isArrow) {
      e.preventDefault();
      if (mode === 'pan') {
        const panStep = e.shiftKey ? 16 : 48;
        if (e.key === 'ArrowUp') panY += panStep;
        else if (e.key === 'ArrowDown') panY -= panStep;
        else if (e.key === 'ArrowLeft') panX += panStep;
        else if (e.key === 'ArrowRight') panX -= panStep;
        applyTransform();
        return;
      }

      if (mode === 'create-pin' || mode === 'move-pin' || mode === 'place-existing') {
        const cursorStep = e.shiftKey ? 0.008 : 0.03;
        kbCursor.active = true;
        if (e.key === 'ArrowUp') kbCursor.y = clamp(kbCursor.y - cursorStep, 0, 1);
        else if (e.key === 'ArrowDown') kbCursor.y = clamp(kbCursor.y + cursorStep, 0, 1);
        else if (e.key === 'ArrowLeft') kbCursor.x = clamp(kbCursor.x - cursorStep, 0, 1);
        else if (e.key === 'ArrowRight') kbCursor.x = clamp(kbCursor.x + cursorStep, 0, 1);
        renderKbCrosshair();
        updateModeBannerText();
      }
      return;
    }

    if ((e.key === 'Enter' || e.key === ' ') && kbCursor.active) {
      if (mode === 'create-pin') {
        e.preventDefault();
        openCreateDefectDialog(kbCursor.x, kbCursor.y);
      } else if ((mode === 'move-pin' || mode === 'place-existing') && pendingDefectId) {
        e.preventDefault();
        placeExistingDefectPin(pendingDefectId, activePlanId, kbCursor.x, kbCursor.y);
      }
    }
  });

  if (planImage) {
    planImage.addEventListener('load', () => {
      resetView();
      renderPins();
    });
  }

  // ---------------------------------------------------------------------------
  // 8. Plans List & Selection
  // ---------------------------------------------------------------------------
  function countPinsForPlan(planId) {
    let count = 0;
    for (const d of defects) {
      if (Number(d.floor_plan_id) === Number(planId)) {
        count++;
      }
    }
    return count;
  }

  function getPlanSearchQuery() {
    return planSearchInput ? planSearchInput.value.trim() : '';
  }

  function getFilteredPlans() {
    const query = getPlanSearchQuery().toLowerCase();
    if (!query) {
      return plans;
    }
    return plans.filter((plan) => {
      const name = (plan.name || '').toLowerCase();
      const level = (plan.level || '').toLowerCase();
      const originalName = (plan.original_name || '').toLowerCase();
      return name.includes(query) || level.includes(query) || originalName.includes(query);
    });
  }

  function renderPlanList() {
    const rawQuery = getPlanSearchQuery();
    const filteredPlans = getFilteredPlans();

    if (plansCountEl) {
      plansCountEl.textContent = rawQuery
        ? filteredPlans.length + ' / ' + plans.length
        : String(plans.length);
    }

    const fragment = document.createDocumentFragment();
    if (plans.length === 0) {
      const empty = document.createElement('p');
      empty.className = 'modal-empty fp-list-empty';
      empty.textContent = 'No floor plans uploaded yet.';
      fragment.appendChild(empty);
      planListEl.replaceChildren(fragment);
      return;
    }

    if (filteredPlans.length === 0) {
      const emptyWrap = document.createElement('div');
      emptyWrap.className = 'field fp-list-empty';

      const emptyMsg = document.createElement('p');
      emptyMsg.className = 'modal-empty';
      emptyMsg.textContent = 'No floor plans match "' + rawQuery + '".';
      emptyWrap.appendChild(emptyMsg);

      const clearBtn = document.createElement('button');
      clearBtn.type = 'button';
      clearBtn.className = 'button-secondary fp-mode-cancel';
      clearBtn.textContent = 'Clear search';
      clearBtn.addEventListener('click', () => {
        if (planSearchInput) {
          planSearchInput.value = '';
          planSearchInput.focus();
        }
        renderPlanList();
      });
      emptyWrap.appendChild(clearBtn);

      fragment.appendChild(emptyWrap);
      planListEl.replaceChildren(fragment);
      return;
    }

    for (const plan of filteredPlans) {
      const planId = Number(plan.id);
      const isSelected = planId === activePlanId;
      const pinCount = countPinsForPlan(planId);

      const item = document.createElement('div');
      item.className = 'fp-plan-item' + (isSelected ? ' is-selected' : '');
      item.setAttribute('role', 'listitem');
      item.dataset.planId = String(planId);

      const selectBtn = document.createElement('button');
      selectBtn.type = 'button';
      selectBtn.className = 'fp-plan-select';
      selectBtn.setAttribute('aria-pressed', isSelected ? 'true' : 'false');
      selectBtn.addEventListener('click', () => {
        selectPlan(planId);
      });

      const titleRow = document.createElement('div');
      titleRow.className = 'fp-plan-title-row';

      const nameEl = document.createElement('strong');
      nameEl.className = 'fp-plan-name';
      nameEl.textContent = plan.name || 'Floor plan #' + planId;
      titleRow.appendChild(nameEl);

      const sourceBadge = document.createElement('span');
      const isPdf = plan.source_type === 'pdf';
      sourceBadge.className = 'fp-source-badge';
      sourceBadge.dataset.source = isPdf ? 'pdf' : 'image';
      sourceBadge.textContent = isPdf ? 'PDF' : 'IMG';
      titleRow.appendChild(sourceBadge);

      selectBtn.appendChild(titleRow);

      const metaRow = document.createElement('div');
      metaRow.className = 'fp-plan-meta-row';

      if (plan.level) {
        const levelEl = document.createElement('span');
        levelEl.className = 'fp-plan-level';
        levelEl.textContent = plan.level;
        metaRow.appendChild(levelEl);
      }

      const countEl = document.createElement('span');
      countEl.className = 'fp-plan-pin-count';
      countEl.textContent = pinCount === 1 ? '1 pin' : pinCount + ' pins';
      metaRow.appendChild(countEl);

      selectBtn.appendChild(metaRow);
      item.appendChild(selectBtn);

      if (isInspector) {
        const delBtn = document.createElement('button');
        delBtn.type = 'button';
        delBtn.className = 'fp-plan-delete';
        delBtn.textContent = '×';
        delBtn.title = isOfflineSnapshot ? 'Unavailable offline (read-only)' : 'Delete floor plan';
        delBtn.disabled = isOfflineSnapshot;
        delBtn.setAttribute('aria-label', 'Delete floor plan ' + (plan.name || '#' + planId));
        delBtn.addEventListener('click', (e) => {
          e.stopPropagation();
          openDeletePlanDialog(planId);
        });
        item.appendChild(delBtn);
      }

      fragment.appendChild(item);
    }

    planListEl.replaceChildren(fragment);
  }

  function selectPlan(planId, opts) {
    const plan = plansById.get(Number(planId));
    if (!plan) {
      activePlanId = null;
      if (canvasStage) canvasStage.classList.add('is-hidden');
      if (canvasMeta) canvasMeta.classList.add('is-hidden');
      if (canvasEmpty) canvasEmpty.classList.remove('is-hidden');
      if (planImage) planImage.removeAttribute('src');
      if (pinsLayer) pinsLayer.replaceChildren();
      scale = 1;
      panX = 0;
      panY = 0;
      applyTransform();
      selectDefect(null);
      renderPlanList();
      renderUnpinnedSelect();
      return;
    }

    const changed = activePlanId !== Number(plan.id);
    activePlanId = Number(plan.id);

    if (canvasEmpty) canvasEmpty.classList.add('is-hidden');
    if (canvasStage) canvasStage.classList.remove('is-hidden');
    if (canvasMeta) canvasMeta.classList.remove('is-hidden');

    if (activePlanNameEl) {
      activePlanNameEl.textContent = plan.level
        ? plan.name + ' · ' + plan.level
        : plan.name;
    }

    const imgUrl = isSafePlanURL(plan.image_url)
      ? plan.image_url
      : '/api/floor-plans/' + plan.id + '/image';

    if (planImage && (changed || planImage.getAttribute('src') !== imgUrl)) {
      planImage.alt = plan.name || 'Floor plan';
      planImage.src = imgUrl;
    }

    if (changed && !(opts && opts.keepSelection)) {
      selectDefect(null);
    }

    renderPlanList();
    renderPins();
    renderUnpinnedSelect();
  }

  if (planSearchInput) {
    planSearchInput.addEventListener('input', () => {
      renderPlanList();
    });
    planSearchInput.addEventListener('search', () => {
      renderPlanList();
    });
    planSearchInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        const matches = getFilteredPlans();
        if (matches.length > 0) {
          selectPlan(Number(matches[0].id));
        }
      } else if (e.key === 'Escape' && planSearchInput.value) {
        e.stopPropagation();
        planSearchInput.value = '';
        renderPlanList();
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 9. Pins Rendering & Filtering
  // ---------------------------------------------------------------------------
  function getFilteredPinsForActivePlan() {
    if (!activePlanId) return [];
    const statusVal = filterStatus ? filterStatus.value : '';
    const priorityVal = filterPriority ? filterPriority.value : '';
    const categoryVal = filterCategory ? filterCategory.value : '';

    return defects.filter((d) => {
      if (Number(d.floor_plan_id) !== activePlanId) return false;
      if (statusVal && d.status !== statusVal) return false;
      if (priorityVal && d.priority !== priorityVal) return false;
      if (categoryVal && (d.category || 'General') !== categoryVal) return false;
      return true;
    });
  }

  function renderPins() {
    if (!pinsLayer) return;
    const totalOnPlan = activePlanId ? countPinsForPlan(activePlanId) : 0;
    const visiblePins = getFilteredPinsForActivePlan();

    if (activePlanStatsEl) {
      if (visiblePins.length === totalOnPlan) {
        activePlanStatsEl.textContent =
          totalOnPlan === 1 ? '1 pinned defect' : totalOnPlan + ' pinned defects';
      } else {
        activePlanStatsEl.textContent =
          visiblePins.length + ' of ' + totalOnPlan + ' pins shown';
      }
    }

    const fragment = document.createDocumentFragment();
    for (const defect of visiblePins) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'fp-pin' + (Number(defect.id) === selectedDefectId ? ' is-selected' : '');
      btn.dataset.defectId = String(defect.id);
      btn.dataset.priority = defect.priority || 'Medium';
      btn.dataset.status = defect.status || 'Open';

      const xPct = clamp(Number(defect.pin_x || 0) * 100, 0, 100);
      const yPct = clamp(Number(defect.pin_y || 0) * 100, 0, 100);
      btn.style.left = xPct + '%';
      btn.style.top = yPct + '%';
      btn.setAttribute(
        'aria-label',
        'Defect ' +
          formatRef(defect.id) +
          ': ' +
          defect.title +
          ' (' +
          defect.priority +
          ', ' +
          defect.status +
          ')'
      );

      const label = document.createElement('span');
      label.className = 'fp-pin-label';
      label.textContent = '#' + defect.id;
      btn.appendChild(label);

      const tooltip = document.createElement('span');
      tooltip.className = 'fp-pin-tooltip';
      tooltip.setAttribute('role', 'tooltip');
      tooltip.textContent =
        formatRef(defect.id) +
        ' · ' +
        defect.title +
        ' (' +
        defect.priority +
        ' · ' +
        defect.status +
        ')';
      btn.appendChild(tooltip);

      btn.addEventListener('click', (e) => {
        e.stopPropagation();
        if (mode === 'pan') {
          selectDefect(Number(defect.id));
        }
      });

      fragment.appendChild(btn);
    }

    pinsLayer.replaceChildren(fragment);
  }

  for (const selectEl of [filterStatus, filterPriority, filterCategory]) {
    if (selectEl) {
      selectEl.addEventListener('change', () => {
        renderPins();
      });
    }
  }

  // ---------------------------------------------------------------------------
  // 10. Defect Inspector Side Card
  // ---------------------------------------------------------------------------
  async function loadInspectorPhoto(defectId) {
    const seq = ++inspectorPhotoSeq;
    if (!inspectorPhotoWrap || !inspectorPhoto) return;
    inspectorPhotoWrap.classList.add('is-hidden');
    inspectorPhoto.removeAttribute('src');

    try {
      const data = await apiFetch('/api/defects/' + defectId + '/photos');
      if (seq !== inspectorPhotoSeq || selectedDefectId !== defectId) return;
      const photos = (data && data.photos) || [];
      if (photos.length > 0) {
        const first = photos[0];
        const url = isSafePhotoURL(first.url)
          ? first.url
          : '/api/defects/' + defectId + '/photos/' + first.id;
        inspectorPhoto.src = url;
        inspectorPhoto.alt = first.filename || 'Attached site photo';
        inspectorPhotoWrap.classList.remove('is-hidden');
      }
    } catch (_) {
      // Non-fatal: inspector still shows defect details without photo.
    }
  }

  function selectDefect(defectId) {
    selectedDefectId = defectId ? Number(defectId) : null;
    const defect = selectedDefectId ? defectsById.get(selectedDefectId) : null;

    if (!defect || !inspector) {
      selectedDefectId = null;
      if (inspector) inspector.classList.add('is-hidden');
      renderPins();
      return;
    }

    if (inspectorRef) inspectorRef.textContent = formatRef(defect.id);
    if (inspectorOverdue) inspectorOverdue.classList.toggle('is-hidden', !defect.overdue);
    if (inspectorTitle) inspectorTitle.textContent = defect.title || '';

    if (inspectorStatus) {
      inspectorStatus.textContent = defect.status || 'Open';
      inspectorStatus.dataset.status = defect.status || 'Open';
    }
    if (inspectorPriority) {
      inspectorPriority.textContent = defect.priority || 'Medium';
      inspectorPriority.dataset.priority = defect.priority || 'Medium';
    }
    if (inspectorCategory) {
      const cat = defect.category || 'General';
      inspectorCategory.textContent = cat;
      inspectorCategory.dataset.category = cat;
    }

    if (inspectorLocation) inspectorLocation.textContent = defect.location || '—';
    if (inspectorAssignee) inspectorAssignee.textContent = defect.assignee || 'Unassigned';
    if (inspectorDue) inspectorDue.textContent = defect.due_date || 'No due date';

    if (inspectorDesc) {
      if (defect.description) {
        inspectorDesc.textContent = defect.description;
        inspectorDesc.classList.remove('is-hidden');
      } else {
        inspectorDesc.textContent = '';
        inspectorDesc.classList.add('is-hidden');
      }
    }

    if (inspectorRegisterLink) {
      inspectorRegisterLink.href = '/defects#defect-' + defect.id;
    }

    renderInspectorRoleActions(defect);

    inspector.classList.remove('is-hidden');
    renderPins();

    if (Number(defect.photo_count || 0) > 0) {
      loadInspectorPhoto(defect.id);
    } else if (inspectorPhotoWrap) {
      inspectorPhotoSeq++;
      inspectorPhotoWrap.classList.add('is-hidden');
      if (inspectorPhoto) inspectorPhoto.removeAttribute('src');
    }
  }

  function renderInspectorRoleActions(defect) {
    if (!inspectorRoleActions) return;
    if (!defect || isViewer || isOfflineSnapshot) {
      inspectorRoleActions.classList.add('is-hidden');
      return;
    }
    const status = defect.status || 'Open';
    const showStart = isContractor && status === 'Open';
    const showSubmit = isContractor && (status === 'Open' || status === 'In progress');
    const showVerify = isInspector && status === 'Ready for review';
    const showReject = isInspector && status === 'Ready for review';

    if (fpActionStartWork) fpActionStartWork.classList.toggle('is-hidden', !showStart);
    if (fpActionSubmitReview) fpActionSubmitReview.classList.toggle('is-hidden', !showSubmit);
    if (fpActionVerifyResolve) fpActionVerifyResolve.classList.toggle('is-hidden', !showVerify);
    if (fpActionReopenReject) fpActionReopenReject.classList.toggle('is-hidden', !showReject);

    const anyVisible = showStart || showSubmit || showVerify || showReject;
    inspectorRoleActions.classList.toggle('is-hidden', !anyVisible);
  }

  async function handleInspectorStatusAction(nextStatus) {
    if (!selectedDefectId || isViewer || isOfflineSnapshot) return;
    const id = selectedDefectId;
    const buttons = [
      fpActionStartWork,
      fpActionSubmitReview,
      fpActionVerifyResolve,
      fpActionReopenReject,
    ].filter(Boolean);
    for (const b of buttons) b.disabled = true;

    try {
      const data = await apiFetch('/api/defects/' + id + '/status', {
        method: 'POST',
        body: { status: nextStatus },
      });
      const updated = (data && data.defect) || Object.assign({}, defectsById.get(id), {
        status: nextStatus,
      });
      upsertDefect(updated);
      selectDefect(Number(updated.id));
      showToast('Defect ' + formatRef(id) + ' marked as ' + nextStatus + '.', 'success');
    } catch (err) {
      const msg = (err && err.message) || 'Unable to update status.';
      showToast(msg, 'error');
    } finally {
      for (const b of buttons) b.disabled = false;
    }
  }

  if (fpActionStartWork) {
    fpActionStartWork.addEventListener('click', () => {
      handleInspectorStatusAction('In progress');
    });
  }
  if (fpActionSubmitReview) {
    fpActionSubmitReview.addEventListener('click', () => {
      handleInspectorStatusAction('Ready for review');
    });
  }
  if (fpActionVerifyResolve) {
    fpActionVerifyResolve.addEventListener('click', () => {
      handleInspectorStatusAction('Resolved');
    });
  }
  if (fpActionReopenReject) {
    fpActionReopenReject.addEventListener('click', () => {
      handleInspectorStatusAction('In progress');
    });
  }

  if (inspectorCloseBtn) {
    inspectorCloseBtn.addEventListener('click', () => {
      selectDefect(null);
    });
  }

  if (inspectorMoveBtn) {
    inspectorMoveBtn.addEventListener('click', () => {
      if (!selectedDefectId) return;
      setMode('move-pin', selectedDefectId);
    });
  }

  if (inspectorUnpinBtn) {
    inspectorUnpinBtn.addEventListener('click', async () => {
      if (!selectedDefectId || isOfflineSnapshot) return;
      const id = selectedDefectId;
      inspectorUnpinBtn.disabled = true;
      try {
        const data = await apiFetch('/api/defects/' + id + '/pin', {
          method: 'PUT',
          body: { floor_plan_id: 0, pin_x: 0, pin_y: 0 },
        });
        const updated = (data && data.defect) || Object.assign({}, defectsById.get(id), {
          floor_plan_id: 0,
          pin_x: 0,
          pin_y: 0,
        });
        upsertDefect(updated);
        selectDefect(null);
        renderPlanList();
        renderPins();
        renderUnpinnedSelect();
        showToast('Defect ' + formatRef(id) + ' unpinned.', 'info');
      } catch (err) {
        const msg = (err && err.message) || 'Unable to unpin defect.';
        showToast(msg, 'error');
      } finally {
        inspectorUnpinBtn.disabled = false;
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 11. Pin Placement & Create Defect Modal
  // ---------------------------------------------------------------------------
  function upsertDefect(defect) {
    if (!defect || !defect.id) return;
    const id = Number(defect.id);
    defectsById.set(id, defect);
    const idx = defects.findIndex((d) => Number(d.id) === id);
    if (idx >= 0) {
      defects[idx] = defect;
    } else {
      defects.unshift(defect);
    }
  }

  async function placeExistingDefectPin(defectId, planId, x, y) {
    try {
      const data = await apiFetch('/api/defects/' + defectId + '/pin', {
        method: 'PUT',
        body: {
          floor_plan_id: planId,
          pin_x: Number(x.toFixed(5)),
          pin_y: Number(y.toFixed(5)),
        },
      });
      const updated = (data && data.defect) || Object.assign({}, defectsById.get(defectId), {
        floor_plan_id: planId,
        pin_x: x,
        pin_y: y,
      });
      upsertDefect(updated);
      setMode('pan');
      clearUrlQuery();
      renderPlanList();
      renderUnpinnedSelect();
      selectDefect(Number(updated.id));
      showToast('Defect ' + formatRef(updated.id) + ' pinned on floor plan.', 'success');
    } catch (err) {
      const msg = (err && err.message) || 'Unable to save pin location.';
      showToast(msg, 'error');
    }
  }

  function getCreateDraftKey() {
    return activePlanId ? 'fp_create:' + activePlanId : '';
  }

  function hasCreateDraftContent(draft) {
    if (!draft || typeof draft !== 'object') return false;
    return Boolean(
      (draft.title && String(draft.title).trim()) ||
        (draft.location && String(draft.location).trim()) ||
        (draft.description && String(draft.description).trim()) ||
        (draft.assignee && String(draft.assignee).trim()) ||
        (draft.category && draft.category !== 'General') ||
        (draft.priority && draft.priority !== 'Medium')
    );
  }

  function saveCreateDraft() {
    const key = getCreateDraftKey();
    if (!key) return;
    const store = getDraftStore();
    const data = {
      title: createTitle ? createTitle.value : '',
      location: createLocation ? createLocation.value : '',
      category: createCategory ? createCategory.value : 'General',
      priority: createPriority ? createPriority.value : 'Medium',
      assignee: createAssignee ? createAssignee.value : '',
      description: createDescription ? createDescription.value : '',
    };
    if (hasCreateDraftContent(data)) {
      store.save(key, data);
    } else {
      store.clear(key);
    }
  }

  function openCreateDefectDialog(x, y) {
    if (!createDialog || !activePlanId) return;
    pendingCoords = { x, y };
    showInlineError(createError, '');
    if (createForm) createForm.reset();

    const plan = plansById.get(activePlanId);
    if (createLocation) {
      createLocation.value = (plan && (plan.level || plan.name)) || '';
    }
    if (createPriority) {
      createPriority.value = 'Medium';
    }
    if (createCategory) {
      createCategory.value = 'General';
    }
    if (createAssignee) {
      createAssignee.value = '';
    }

    const key = getCreateDraftKey();
    const draft = key ? getDraftStore().load(key) : null;
    const restored = hasCreateDraftContent(draft);
    if (restored) {
      if (createTitle && typeof draft.title === 'string') {
        createTitle.value = draft.title;
      }
      if (createLocation && typeof draft.location === 'string' && draft.location) {
        createLocation.value = draft.location;
      }
      if (createCategory && typeof draft.category === 'string' && draft.category) {
        createCategory.value = draft.category;
      }
      if (createPriority && typeof draft.priority === 'string' && draft.priority) {
        createPriority.value = draft.priority;
      }
      if (createAssignee && typeof draft.assignee === 'string') {
        createAssignee.value = draft.assignee;
      }
      if (createDescription && typeof draft.description === 'string') {
        createDescription.value = draft.description;
      }
    }

    if (createCoords) {
      const baseCoords = 'Pin at ' + Math.round(x * 100) + '%, ' + Math.round(y * 100) + '%';
      createCoords.textContent = restored ? baseCoords + ' · Draft restored' : baseCoords;
    }

    createDialog.showModal();
    if (createTitle) createTitle.focus();
  }

  function closeCreateDefectDialog() {
    pendingCoords = null;
    if (createDialog && createDialog.open) {
      createDialog.close();
    }
  }

  if (createCloseBtn) createCloseBtn.addEventListener('click', closeCreateDefectDialog);
  if (createCancelBtn) createCancelBtn.addEventListener('click', closeCreateDefectDialog);
  if (createDialog) {
    createDialog.addEventListener('click', (e) => {
      if (e.target === createDialog) closeCreateDefectDialog();
    });
  }

  if (createForm) {
    const onCreateFieldChange = () => {
      if (createDialog && createDialog.open) {
        saveCreateDraft();
      }
    };
    createForm.addEventListener('input', onCreateFieldChange);
    createForm.addEventListener('change', onCreateFieldChange);

    createForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (!activePlanId || !pendingCoords) return;
      showInlineError(createError, '');

      const payload = {
        title: createTitle ? createTitle.value.trim() : '',
        location: createLocation ? createLocation.value.trim() : '',
        category: createCategory ? createCategory.value : 'General',
        priority: createPriority ? createPriority.value : 'Medium',
        assignee: createAssignee ? createAssignee.value : '',
        description: createDescription ? createDescription.value.trim() : '',
        floor_plan_id: activePlanId,
        pin_x: Number(pendingCoords.x.toFixed(5)),
        pin_y: Number(pendingCoords.y.toFixed(5)),
      };

      if (!payload.title || !payload.location) {
        showInlineError(createError, 'Observation title and location are required.');
        return;
      }

      if (createSubmitBtn) createSubmitBtn.disabled = true;
      try {
        const data = await apiFetch('/api/defects', {
          method: 'POST',
          body: payload,
        });
        const created = data && data.defect ? data.defect : null;
        if (created) {
          const key = getCreateDraftKey();
          if (key) {
            getDraftStore().clear(key);
          }
          upsertDefect(created);
          closeCreateDefectDialog();
          setMode('pan');
          renderPlanList();
          renderUnpinnedSelect();
          selectDefect(Number(created.id));
          showToast('Defect ' + formatRef(created.id) + ' created and pinned.', 'success');
        }
      } catch (err) {
        const msg = (err && err.message) || 'Unable to create defect.';
        showInlineError(createError, msg);
        showToast(msg, 'error');
      } finally {
        if (createSubmitBtn) createSubmitBtn.disabled = false;
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 12. Delete Floor Plan Dialog
  // ---------------------------------------------------------------------------
  function openDeletePlanDialog(planId) {
    if (isOfflineSnapshot) {
      showToast('Offline snapshot is read-only. Reconnect to delete floor plans.', 'info');
      return;
    }
    const plan = plansById.get(Number(planId));
    if (!plan || !deleteDialog) return;
    deletingPlanId = Number(plan.id);
    if (deleteTarget) {
      deleteTarget.textContent = plan.name || 'Floor plan #' + plan.id;
    }
    showInlineError(deleteError, '');
    deleteDialog.showModal();
    if (deleteConfirmBtn) deleteConfirmBtn.focus();
  }

  function closeDeletePlanDialog() {
    deletingPlanId = null;
    if (deleteDialog && deleteDialog.open) {
      deleteDialog.close();
    }
  }

  if (deleteCloseBtn) deleteCloseBtn.addEventListener('click', closeDeletePlanDialog);
  if (deleteCancelBtn) deleteCancelBtn.addEventListener('click', closeDeletePlanDialog);
  if (deleteDialog) {
    deleteDialog.addEventListener('click', (e) => {
      if (e.target === deleteDialog) closeDeletePlanDialog();
    });
  }

  if (deleteConfirmBtn) {
    deleteConfirmBtn.addEventListener('click', async () => {
      if (!deletingPlanId) return;
      const id = deletingPlanId;
      showInlineError(deleteError, '');
      deleteConfirmBtn.disabled = true;

      try {
        await apiFetch('/api/floor-plans/' + id, { method: 'DELETE' });
        plans = plans.filter((p) => Number(p.id) !== id);
        plansById.delete(id);

        for (const d of defects) {
          if (Number(d.floor_plan_id) === id) {
            d.floor_plan_id = 0;
            d.pin_x = 0;
            d.pin_y = 0;
          }
        }

        closeDeletePlanDialog();
        if (activePlanId === id) {
          if (plans.length > 0) {
            selectPlan(Number(plans[0].id));
          } else {
            selectPlan(null);
          }
        } else {
          renderPlanList();
          renderUnpinnedSelect();
        }
        showToast('Floor plan deleted.', 'info');
      } catch (err) {
        const msg = (err && err.message) || 'Unable to delete floor plan.';
        showInlineError(deleteError, msg);
        showToast(msg, 'error');
      } finally {
        deleteConfirmBtn.disabled = false;
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 13. Initial Load & URL Query Handling
  // ---------------------------------------------------------------------------
  function getSnapshotKey() {
    const user = (document.body && document.body.dataset.userUsername) || 'anon';
    const switcher = document.getElementById('project-switcher');
    const project = (switcher && switcher.value) || 'default';
    return 'floor_plans:' + user + ':' + project;
  }

  function setReadOnlyOfflineState(readOnly) {
    isOfflineSnapshot = Boolean(readOnly);
    if (isOfflineSnapshot && mode !== 'pan') {
      setMode('pan');
    }
    const mutationBtns = [
      toggleUploadBtn,
      emptyUploadBtn,
      pinModeBtn,
      inspectorMoveBtn,
      inspectorUnpinBtn,
      fpActionStartWork,
      fpActionSubmitReview,
      fpActionVerifyResolve,
      fpActionReopenReject,
    ].filter(Boolean);
    for (const btn of mutationBtns) {
      btn.disabled = isOfflineSnapshot;
    }
    if (unpinnedSelect) {
      const unpinned = defects.filter((d) => !(Number(d.floor_plan_id) > 0));
      unpinnedSelect.disabled = isOfflineSnapshot || unpinned.length === 0 || !activePlanId;
    }
  }

  function applyLoadedData(loadedPlans, loadedDefects, opts) {
    const readOnly = Boolean(opts && opts.readOnly);
    setReadOnlyOfflineState(readOnly);

    plans = Array.isArray(loadedPlans) ? loadedPlans : [];
    plansById.clear();
    for (const p of plans) {
      plansById.set(Number(p.id), p);
    }

    defects = Array.isArray(loadedDefects) ? loadedDefects : [];
    defectsById.clear();
    for (const d of defects) {
      defectsById.set(Number(d.id), d);
    }

    renderUnpinnedSelect();

    const params = new URLSearchParams(window.location.search);
    const queryPlanId = Number(params.get('plan') || 0);
    const queryDefectId = Number(params.get('defect') || 0);
    const pinDefectId = Number(params.get('pinDefect') || 0);

    if (queryPlanId > 0 && plansById.has(queryPlanId)) {
      selectPlan(queryPlanId, { keepSelection: true });
    } else if (plans.length > 0) {
      selectPlan(Number(plans[0].id), { keepSelection: true });
    } else {
      selectPlan(null);
    }

    if (!readOnly && isInspector && pinDefectId > 0 && defectsById.has(pinDefectId)) {
      setMode('place-existing', pinDefectId);
      if (plans.length === 0) {
        setUploadPanelOpen(true, true);
        showToast('Upload a floor plan first, then click where to pin defect ' + formatRef(pinDefectId) + '.', 'info');
      }
    } else if (queryDefectId > 0 && defectsById.has(queryDefectId)) {
      const target = defectsById.get(queryDefectId);
      if (Number(target.floor_plan_id) > 0 && plansById.has(Number(target.floor_plan_id))) {
        if (activePlanId !== Number(target.floor_plan_id)) {
          selectPlan(Number(target.floor_plan_id), { keepSelection: true });
        }
        selectDefect(queryDefectId);
      }
    }
  }

  async function loadData() {
    const snapshotKey = getSnapshotKey();
    const si = getSiteInspect();
    const store = si && si.snapshotStore ? si.snapshotStore : null;

    try {
      const [plansData, defectsData] = await Promise.all([
        apiFetch('/api/floor-plans'),
        apiFetch('/api/defects?limit=500'),
      ]);

      const loadedPlans = (plansData && plansData.floor_plans) || [];
      const loadedDefects = (defectsData && defectsData.defects) || [];

      if (store && typeof store.save === 'function') {
        store.save(snapshotKey, {
          plans: loadedPlans,
          defects: loadedDefects,
        });
      }

      applyLoadedData(loadedPlans, loadedDefects, { readOnly: false });
    } catch (err) {
      const snap = isNetworkError(err) && store && typeof store.load === 'function'
        ? store.load(snapshotKey)
        : null;

      if (snap && snap.data && typeof snap.data === 'object') {
        applyLoadedData(snap.data.plans || [], snap.data.defects || [], { readOnly: true });
        const timeText = formatShortTime(snap.savedAt);
        const offlineMsg = timeText
          ? 'Offline — showing cached floor plan snapshot from ' + timeText + ' (read-only).'
          : 'Offline — showing cached floor plan snapshot (read-only).';
        showToast(offlineMsg, 'info');
        return;
      }

      const msg = (err && err.message) || 'Unable to load floor plans.';
      showToast(msg, 'error');
      if (planListEl) {
        const empty = document.createElement('p');
        empty.className = 'modal-empty fp-list-empty';
        empty.textContent = msg;
        planListEl.replaceChildren(empty);
      }
    }
  }

  window.addEventListener('online', () => {
    if (isOfflineSnapshot) {
      loadData();
    }
  });

  function formatTeamUserLabel(user) {
    const name = (user && user.display_name ? String(user.display_name) : '').trim();
    if (!name) return '';
    const trade = (user && user.trade ? String(user.trade) : '').trim();
    const rawRole = (user && user.role ? String(user.role) : '').trim();
    const roleLabel = rawRole ? rawRole.charAt(0).toUpperCase() + rawRole.slice(1) : '';
    const hint = trade ? (roleLabel ? trade + ' · ' + roleLabel : trade) : roleLabel;
    return hint ? name + ' (' + hint + ')' : name;
  }

  function populateCreateAssignee(users) {
    if (!createAssignee || createAssignee.tagName !== 'SELECT') return;
    const current = createAssignee.value || '';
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

    createAssignee.replaceChildren(fragment);
    createAssignee.value = current;
  }

  async function loadTeamUsers() {
    try {
      const data = await apiFetch('/api/users');
      teamUsers = (data && Array.isArray(data.users) ? data.users : []).filter(
        (u) => u && u.active !== false && u.display_name
      );
      populateCreateAssignee(teamUsers);
    } catch (_) {
      // Non-fatal: assignee picker stays available with Unassigned.
    }
  }

  // Keyboard Escape cancels pin placement mode
  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && mode !== 'pan') {
      if ((createDialog && createDialog.open) || (deleteDialog && deleteDialog.open)) {
        return;
      }
      setMode('pan');
      clearUrlQuery();
    }
  });

  loadTeamUsers();
  loadData();
})();
