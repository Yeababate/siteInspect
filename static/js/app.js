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

  function showToast(message, tone) {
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

  // ---------------------------------------------------------------------------
  // Defect Register Page (defects.html)
  // ---------------------------------------------------------------------------
  const tbody = document.getElementById('defects-tbody');
  if (!tbody) {
    return;
  }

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
  const reportPanel = document.getElementById('report-panel');
  const toggleReportBtn = document.getElementById('toggle-report');
  const reportBackBtn = document.getElementById('report-back');
  const reportCancelBtn = document.getElementById('report-cancel');
  const reportForm =
    document.getElementById('report-form') || document.getElementById('defect-form');
  const reportSubmit = document.getElementById('report-submit');
  const reportPhotoDropzone = document.getElementById('report-photo-dropzone');
  const reportPhotoInput = document.getElementById('report-photo-input');
  const reportCameraInput = document.getElementById('report-camera-input');
  const reportPhotoPreviews = document.getElementById('report-photo-previews');
  const formError = document.getElementById('form-error');
  const statusBanner =
    document.getElementById('status-banner') || document.getElementById('feedback-banner');

  const statusTabs = Array.from(document.querySelectorAll('.status-tab[data-status-filter]'));
  const tableView = document.getElementById('table-view');

  const filterForm = document.getElementById('filter-form');
  const filterQ = document.getElementById('filter-q');
  const filterStatus = document.getElementById('filter-status');
  const filterPriority = document.getElementById('filter-priority');
  const filterCategory = document.getElementById('filter-category');
  const filterLocation = document.getElementById('filter-location');
  const filterOverdue = document.getElementById('filter-overdue');
  const filterAssignedMe = document.getElementById('filter-assigned-me');
  const filterClear = document.getElementById('filter-clear');
  const exportPdfLink = document.getElementById('export-pdf');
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
  const photosError = document.getElementById('photos-error');
  const photoUploadForm =
    document.getElementById('photo-upload-form') || document.getElementById('photo-form');
  const photoDropzone = document.getElementById('photo-dropzone');
  const photoSelectedName = document.getElementById('photo-selected-name');
  const photoInput = document.getElementById('photo-input');
  const editCameraLabel = document.getElementById('edit-camera-label');
  const editCameraInput = document.getElementById('edit-camera-input');
  const photoUploadBtn = document.getElementById('photo-upload-btn');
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
  let teamUsers = [];
  let allLoadedDefects = [];
  let assignedToMeOnly = false;
  let floorPlansLoaded = false;
  let reportPhotoQueue = [];
  let reportPhotoSeq = 0;
  let bannerTimer = null;
  let searchTimer = null;
  let activeController = null;
  let loadSeq = 0;
  let modalLoadSeq = 0;
  let editingId = null;
  let deletingId = null;
  let handledInitialHash = false;

  function formatRef(id) {
    return '#' + String(id).padStart(3, '0');
  }

  function formatBytes(bytes) {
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

  function showBanner(message, variant) {
    if (!statusBanner) return;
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
    if (variant !== 'error') {
      bannerTimer = window.setTimeout(() => {
        statusBanner.classList.add('is-hidden');
        statusBanner.textContent = '';
      }, 4000);
    }
  }

  // ---------------------------------------------------------------------------
  // 3. Focused Report Panel
  // ---------------------------------------------------------------------------
  function setReportPanelOpen(isOpen, shouldFocus) {
    if (!reportPanel) return;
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
    if (
      !isOpen &&
      window.location.hash === '#report-heading' &&
      window.history &&
      typeof window.history.replaceState === 'function'
    ) {
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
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

  if (reportPanel) {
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

  if (toggleReportBtn && reportPanel) {
    toggleReportBtn.addEventListener('click', () => {
      const willOpen = reportPanel.classList.contains('is-collapsed');
      setReportPanelOpen(willOpen, willOpen);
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

  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    if (!reportPanel || reportPanel.classList.contains('is-collapsed')) return;
    if (document.querySelector('dialog[open]')) return;
    e.preventDefault();
    setReportPanelOpen(false, false);
    if (toggleReportBtn) {
      toggleReportBtn.focus();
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
    const overdue = filterOverdue ? filterOverdue.checked : false;
    return Boolean(q || status || priority || category || location || overdue || assignedToMeOnly);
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
    loadDefects();
  }

  function buildFilterURL() {
    const qs = buildFilterParams().toString();
    return qs ? '/api/defects?' + qs : '/api/defects';
  }

  function updateExportLink() {
    const qs = buildFilterParams().toString();
    if (exportPdfLink) {
      exportPdfLink.href = qs ? '/api/defects/export.pdf?' + qs : '/api/defects/export.pdf';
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
    const noun = count === 1 ? 'observation' : 'observations';
    if (hasActiveFilters()) {
      registerNote.textContent = 'Showing ' + count + ' matching ' + noun + '.';
    } else if (count >= 200) {
      registerNote.textContent = 'Latest 200 observations · Saved to this installation.';
    } else {
      registerNote.textContent = 'Showing ' + count + ' ' + noun + ' · Saved to this installation.';
    }
  }

  async function apiFetch(url, options) {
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
      signal: opts.signal,
    };

    if (opts.body !== undefined) {
      fetchOpts.body = isFormData ? opts.body : JSON.stringify(opts.body);
    }

    const response = await fetch(url, fetchOpts);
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
  function createEmptyRow(filtered) {
    const tr = document.createElement('tr');
    const td = document.createElement('td');
    td.colSpan = 9;
    td.className = 'empty-cell';
    td.textContent = filtered
      ? 'No defects match your current filters.'
      : (isInspector ? 'No defects yet. Select Report defect to add your first observation.' : 'No defects recorded yet.');
    tr.appendChild(td);
    return tr;
  }

  function createDefectRow(defect) {
    const tr = document.createElement('tr');
    tr.id = 'defect-' + defect.id;
    tr.dataset.defectId = String(defect.id);

    const refTd = document.createElement('td');
    refTd.className = 'reference';
    refTd.textContent = formatRef(defect.id);
    tr.appendChild(refTd);

    const obsTd = document.createElement('td');
    obsTd.className = 'cell-observation';
    const titleEl = document.createElement('b');
    titleEl.className = 'obs-title';
    titleEl.textContent = defect.title;
    obsTd.appendChild(titleEl);
    if (defect.description) {
      const descEl = document.createElement('p');
      descEl.className = 'obs-desc';
      descEl.textContent = defect.description;
      obsTd.appendChild(descEl);
    }
    const photoCount = Number(defect.photo_count || 0);
    if (photoCount > 0) {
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
      obsTd.appendChild(photoPill);
    }
    if (Number(defect.floor_plan_id) > 0) {
      const pinPill = document.createElement('a');
      pinPill.className = 'pin-pill';
      pinPill.href = '/floor-plans?plan=' + defect.floor_plan_id + '&defect=' + defect.id;
      pinPill.textContent = 'Pinned';
      pinPill.setAttribute('aria-label', 'View defect ' + formatRef(defect.id) + ' on floor plan');
      obsTd.appendChild(pinPill);
    }
    tr.appendChild(obsTd);

    const catTd = document.createElement('td');
    const catTag = document.createElement('span');
    const category = defect.category || 'General';
    catTag.className = 'category-tag category-badge';
    catTag.dataset.category = category;
    catTag.textContent = category;
    catTd.appendChild(catTag);
    tr.appendChild(catTd);

    const locTd = document.createElement('td');
    locTd.className = 'cell-location';
    if (defect.location) {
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
      locTd.appendChild(locBtn);
    }
    tr.appendChild(locTd);

    const assigneeTd = document.createElement('td');
    assigneeTd.className = 'cell-assignee';
    if (defect.assignee) {
      assigneeTd.textContent = defect.assignee;
    } else {
      const dash = document.createElement('span');
      dash.className = 'muted-hint';
      dash.textContent = '—';
      assigneeTd.appendChild(dash);
    }
    tr.appendChild(assigneeTd);

    const dueTd = document.createElement('td');
    dueTd.className = 'cell-due';
    if (defect.due_date) {
      const dueSpan = document.createElement('span');
      dueSpan.className = 'due-date';
      dueSpan.textContent = defect.due_date;
      dueTd.appendChild(dueSpan);
      if (defect.overdue) {
        const overduePill = document.createElement('span');
        overduePill.className = 'overdue-pill overdue-badge';
        overduePill.textContent = 'Overdue';
        dueTd.appendChild(overduePill);
      }
    } else {
      const dash = document.createElement('span');
      dash.className = 'muted-hint';
      dash.textContent = '—';
      dueTd.appendChild(dash);
    }
    tr.appendChild(dueTd);

    const prioTd = document.createElement('td');
    const badge = document.createElement('span');
    badge.className = 'badge';
    badge.dataset.priority = defect.priority;
    badge.textContent = defect.priority;
    prioTd.appendChild(badge);
    tr.appendChild(prioTd);

    const statusTd = document.createElement('td');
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
      statusTd.appendChild(statusSelect);
    } else {
      const statusBadge = document.createElement('span');
      statusBadge.className = 'status-badge';
      statusBadge.dataset.status = defect.status || 'Open';
      statusBadge.textContent = defect.status || 'Open';
      statusTd.appendChild(statusBadge);
    }
    tr.appendChild(statusTd);

    const actionsTd = document.createElement('td');
    actionsTd.className = 'cell-actions';
    const actionGroup = document.createElement('div');
    actionGroup.className = 'row-actions';

    const editBtn = document.createElement('button');
    editBtn.type = 'button';
    editBtn.className = 'action-btn action-edit';
    editBtn.textContent = isInspector
      ? 'Details / Edit'
      : isContractor
        ? 'Details / Fix'
        : 'View details';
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
  }

  function renderTable(defects) {
    defectsById.clear();
    const list = getVisibleDefects(defects);
    const fragment = document.createDocumentFragment();
    if (list.length === 0) {
      fragment.appendChild(createEmptyRow(hasActiveFilters()));
    } else {
      for (const defect of list) {
        defectsById.set(defect.id, defect);
        fragment.appendChild(createDefectRow(defect));
      }
    }
    for (const defect of Array.isArray(defects) ? defects : []) {
      if (!defectsById.has(defect.id)) {
        defectsById.set(defect.id, defect);
      }
    }
    tbody.replaceChildren(fragment);
    updateRegisterNote(list.length);
  }

  function maybeHandleInitialHash() {
    if (handledInitialHash) return;
    handledInitialHash = true;
    const match = /^#defect-(\d+)$/.exec(window.location.hash || '');
    if (!match) return;
    const id = Number(match[1]);
    if (!Number.isInteger(id) || id <= 0 || !defectsById.has(id)) return;
    const row = document.getElementById('defect-' + id);
    if (row && tableView && !tableView.hidden) {
      row.scrollIntoView({ behavior: 'smooth', block: 'center' });
    }
    openEditDialog(id);
  }

  async function loadDefects() {
    const seq = ++loadSeq;
    updateExportLink();
    syncFilterURLParams();
    if (activeController) {
      activeController.abort();
    }
    activeController = new AbortController();

    try {
      const data = await apiFetch(buildFilterURL(), { signal: activeController.signal });
      if (seq !== loadSeq) return;
      const defects = data.defects || [];
      allLoadedDefects = defects;
      populateLocationOptions(data.locations, defects);
      renderTable(defects);
      renderSummary(data.summary);
      maybeHandleInitialHash();
    } catch (err) {
      if (err && err.name === 'AbortError') return;
      const msg = (err && err.message) || 'Unable to load defects.';
      showBanner(msg, 'error');
      showToast(msg, 'error');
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
      selectEl.value = previousStatus;
      selectEl.dataset.status = previousStatus;
      const msg = (err && err.message) || 'Unable to update status.';
      showBanner(msg, 'error');
      showToast(msg, 'error');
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

  function renderPhotos(defectId, photos) {
    const list = Array.isArray(photos) ? photos : [];
    if (!photosGallery) return;
    if (photosCount) {
      photosCount.textContent = String(list.length);
    }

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
    try {
      for (const file of validFiles) {
        if (editingId !== id) return;
        const formData = new FormData();
        formData.append('photo', file);
        try {
          const data = await apiFetch('/api/defects/' + id + '/photos', {
            method: 'POST',
            body: formData,
          });
          if (editingId !== id) return;
          if (data && data.photo && photosGallery) {
            const empty = photosGallery.querySelector('.modal-empty');
            if (empty) empty.remove();
            photosGallery.appendChild(createPhotoCard(id, data.photo));
            const total = photosGallery.querySelectorAll('.photo-card').length;
            if (photosCount) photosCount.textContent = String(total);
            syncDefectPhotoCount(id, total);
          }
          uploadedCount++;
        } catch (err) {
          const errMsg = (err && err.message) || 'Unable to upload ' + (file.name || 'photo') + '.';
          errors.push(errMsg);
        }
      }

      if (editingId !== id) return;
      if (photoInput) photoInput.value = '';
      updateSelectedPhotoName(null);

      if (errors.length > 0) {
        const msg =
          uploadedCount > 0
            ? photoCountLabel(uploadedCount) + ' uploaded, but ' + errors.join(' ')
            : errors.join(' ');
        showInlineError(photosError, msg);
        showToast(msg, 'error');
      } else if (uploadedCount > 0) {
        const msg =
          uploadedCount === 1
            ? 'Site photo uploaded.'
            : uploadedCount + ' site photos uploaded.';
        showToast(msg, 'success');
      }
    } finally {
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
      if (photosCount) photosCount.textContent = String(remaining);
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
      const msg = (err && err.message) || 'Unable to update status.';
      showInlineError(editError, msg);
      showToast(msg, 'error');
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
    if (photosCount) photosCount.textContent = String(defect.photo_count || 0);
    if (photoInput) photoInput.value = '';
    updateSelectedPhotoName(null);
    if (noteBody) noteBody.value = '';

    applyModalPermissions();
    renderModalRoleActions(defect);

    showInlineError(editError, '');
    showInlineError(photosError, '');
    showInlineError(notesError, '');
    showInlineError(pinCardError, '');
    renderFloorPlanPinCard(defect);

    if (!editDialog.open) {
      editDialog.showModal();
    }
    if (options && options.focusPhotos && photosGallery) {
      photosGallery.scrollIntoView({ behavior: 'smooth', block: 'center' });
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

      if (reportSubmit) reportSubmit.disabled = true;

      try {
        const data = await apiFetch('/api/defects', {
          method: 'POST',
          body: payload,
        });
        const createdId = data && data.defect ? data.defect.id : null;
        const createdRef = createdId ? formatRef(createdId) : '';
        const queuedFiles = reportPhotoQueue.map((item) => item.file);

        let uploadedCount = 0;
        let failedCount = 0;
        if (createdId && queuedFiles.length > 0) {
          for (const file of queuedFiles) {
            const formData = new FormData();
            formData.append('photo', file);
            try {
              await apiFetch('/api/defects/' + createdId + '/photos', {
                method: 'POST',
                body: formData,
              });
              uploadedCount++;
            } catch (_) {
              failedCount++;
            }
          }
        }

        reportForm.reset();
        if (priorityInput) priorityInput.value = 'Medium';
        if (categoryInput) categoryInput.value = 'General';
        if (assigneeInput) assigneeInput.value = '';
        clearReportPhotoQueue();

        if (data && data.summary) {
          renderSummary(data.summary);
        }

        if (failedCount > 0) {
          const msg =
            uploadedCount > 0
              ? 'Defect ' +
                createdRef +
                ' created with ' +
                photoCountLabel(uploadedCount) +
                ', but ' +
                failedCount +
                ' failed to upload.'
              : 'Defect ' +
                createdRef +
                ' created, but ' +
                photoCountLabel(failedCount) +
                ' failed to upload.';
          showBanner(msg, 'error');
          showToast(msg, 'error');
        } else if (uploadedCount > 0) {
          const msg =
            'Defect ' + createdRef + ' created with ' + photoCountLabel(uploadedCount) + '.';
          showBanner(msg, 'success');
          showToast(msg, 'success');
        } else {
          const msg = 'Defect ' + createdRef + ' created.';
          showBanner(msg, 'success');
          showToast(msg, 'success');
        }
        setReportPanelOpen(false, false);
        await loadDefects();
      } catch (err) {
        const msg = (err && err.message) || 'Unable to save defect.';
        showInlineError(formError, msg);
        showToast(msg, 'error');
      } finally {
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
      loadDefects();
    });
  }

  if (filterCategory) {
    filterCategory.addEventListener('change', () => {
      loadDefects();
    });
  }

  if (filterLocation) {
    filterLocation.addEventListener('change', () => {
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
      if (searchTimer) {
        window.clearTimeout(searchTimer);
        searchTimer = null;
      }
      if (filterQ) filterQ.value = '';
      if (filterStatus) filterStatus.value = '';
      if (filterPriority) filterPriority.value = '';
      if (filterCategory) filterCategory.value = '';
      if (filterLocation) filterLocation.value = '';
      if (filterOverdue) filterOverdue.checked = false;
      assignedToMeOnly = false;
      syncAssignedMeButton();
      syncStatusTabs('');
      loadDefects();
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
      await uploadPhotoFiles(photoInput && photoInput.files);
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
        if (editingId !== id) return;
        if (noteBody) noteBody.value = '';
        if (data && data.note && notesTimeline) {
          const empty = notesTimeline.querySelector('.modal-empty');
          if (empty) empty.remove();
          notesTimeline.appendChild(createNoteItem(data.note));
        }
        showToast('Field note added.', 'success');
      } catch (err) {
        const msg = (err && err.message) || 'Unable to add field note.';
        showInlineError(notesError, msg);
        showToast(msg, 'error');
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
        const row = tbody.querySelector('tr[data-defect-id="' + id + '"]');
        if (row) {
          row.remove();
        }
        if (defectsById.size === 0) {
          tbody.replaceChildren(createEmptyRow(hasActiveFilters()));
        }
        updateRegisterNote(defectsById.size);
        closeDeleteDialog();
        const msg = 'Defect ' + formatRef(id) + ' deleted.';
        showBanner(msg, 'success');
        showToast(msg, 'success');
        await refreshSummary();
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

  applyInitialFilterURLParams();
  syncStatusTabs(filterStatus ? filterStatus.value : '');
  updateExportLink();
  loadTeamUsers();
  loadDefects();
})();
