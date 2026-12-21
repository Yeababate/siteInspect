(() => {
  'use strict';

  const STATUSES = ['Open', 'In progress', 'Resolved'];
  const MAX_PHOTO_BYTES = 20 * 1024 * 1024;
  const ALLOWED_PHOTO_TYPES = new Set(['image/jpeg', 'image/png', 'image/webp']);
  const THEME_STORAGE_KEY = 'siteinspect-theme';
  const VIEW_STORAGE_KEY = 'siteinspect-view';
  const TOAST_DURATION_MS = 3500;
  const MAX_TOASTS = 4;

  // ---------------------------------------------------------------------------
  // 1. Light / Dark Theme Toggle (runs on both Overview and Defect Register)
  // ---------------------------------------------------------------------------
  const themeToggle = document.getElementById('theme-toggle');

  function getSavedTheme() {
    try {
      const saved = window.localStorage.getItem(THEME_STORAGE_KEY);
      if (saved === 'dark' || saved === 'light') {
        return saved;
      }
    } catch (_) {
      // Storage may be unavailable in restricted contexts.
    }
    if (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
      return 'dark';
    }
    return 'light';
  }

  function saveTheme(theme) {
    try {
      window.localStorage.setItem(THEME_STORAGE_KEY, theme);
    } catch (_) {
      // Non-fatal if storage is blocked.
    }
  }

  function updateThemeToggleLabel(theme) {
    if (!themeToggle) return;
    const isDark = theme === 'dark';
    const nextLabel = isDark ? 'Light' : 'Dark';
    themeToggle.setAttribute('aria-pressed', isDark ? 'true' : 'false');
    themeToggle.setAttribute('aria-label', isDark ? 'Switch to light mode' : 'Switch to dark mode');

    const labelSpan = themeToggle.querySelector('.theme-toggle-label, span:not([aria-hidden="true"])');
    if (labelSpan) {
      labelSpan.textContent = nextLabel;
      return;
    }

    const hasSvg = Boolean(themeToggle.querySelector('svg'));
    if (!hasSvg) {
      themeToggle.textContent = nextLabel;
      return;
    }

    for (let i = themeToggle.childNodes.length - 1; i >= 0; i--) {
      const node = themeToggle.childNodes[i];
      if (node.nodeType === Node.TEXT_NODE && node.textContent.trim().length > 0) {
        node.textContent = ' ' + nextLabel;
        return;
      }
    }
    const span = document.createElement('span');
    span.className = 'theme-toggle-label';
    span.textContent = nextLabel;
    themeToggle.appendChild(span);
  }

  function applyTheme(theme) {
    const normalized = theme === 'dark' ? 'dark' : 'light';
    document.documentElement.dataset.theme = normalized;
    updateThemeToggleLabel(normalized);
  }

  applyTheme(getSavedTheme());

  if (themeToggle) {
    themeToggle.addEventListener('click', () => {
      const current = document.documentElement.dataset.theme === 'dark' ? 'dark' : 'light';
      const next = current === 'dark' ? 'light' : 'dark';
      saveTheme(next);
      applyTheme(next);
    });
  }

  // ---------------------------------------------------------------------------
  // 2. Overview Completion Progress (index.html)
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

  const reportPanel = document.getElementById('report-panel');
  const toggleReportBtn = document.getElementById('toggle-report');
  const reportForm =
    document.getElementById('report-form') || document.getElementById('defect-form');
  const reportSubmit = document.getElementById('report-submit');
  const reportPhotoDropzone = document.getElementById('report-photo-dropzone');
  const reportPhotoInput = document.getElementById('report-photo-input');
  const reportPhotoPreviews = document.getElementById('report-photo-previews');
  const formError = document.getElementById('form-error');
  const statusBanner =
    document.getElementById('status-banner') || document.getElementById('feedback-banner');

  const statusTabs = Array.from(document.querySelectorAll('.status-tab[data-status-filter]'));
  const viewTableBtn = document.getElementById('view-table');
  const viewBoardBtn = document.getElementById('view-board');
  const tableView = document.getElementById('table-view');
  const boardView = document.getElementById('board-view');
  const boardColOpen = document.getElementById('board-col-open');
  const boardColProgress = document.getElementById('board-col-progress');
  const boardColResolved = document.getElementById('board-col-resolved');
  const boardCountOpen = document.getElementById('board-count-open');
  const boardCountProgress = document.getElementById('board-count-progress');
  const boardCountResolved = document.getElementById('board-count-resolved');

  const filterForm = document.getElementById('filter-form');
  const filterQ = document.getElementById('filter-q');
  const filterStatus = document.getElementById('filter-status');
  const filterPriority = document.getElementById('filter-priority');
  const filterCategory = document.getElementById('filter-category');
  const filterOverdue = document.getElementById('filter-overdue');
  const filterClear = document.getElementById('filter-clear');
  const exportCsvLink = document.getElementById('export-csv');
  const registerNote = document.getElementById('register-note');

  const summaryTotal =
    document.querySelector('[data-summary-total]') || document.getElementById('stat-total');
  const summaryOpen =
    document.querySelector('[data-summary-open]') || document.getElementById('stat-open');
  const summaryInProgress =
    document.querySelector('[data-summary-in-progress]') ||
    document.getElementById('stat-in-progress');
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

  const photosCount = document.getElementById('photos-count');
  const photosError = document.getElementById('photos-error');
  const photoUploadForm =
    document.getElementById('photo-upload-form') || document.getElementById('photo-form');
  const photoDropzone = document.getElementById('photo-dropzone');
  const photoSelectedName = document.getElementById('photo-selected-name');
  const photoInput = document.getElementById('photo-input');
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

  const aiEngineBadge = document.getElementById('ai-engine-badge');
  const aiError = document.getElementById('ai-error');
  const aiPhotoSelect = document.getElementById('ai-photo-select');
  const aiAnalyzeBtn = document.getElementById('ai-analyze-btn');
  const aiEmpty = document.getElementById('ai-empty');
  const aiResults = document.getElementById('ai-results');
  const aiCrackBadge = document.getElementById('ai-crack-badge');
  const aiSeverityBadge = document.getElementById('ai-severity-badge');
  const aiPattern = document.getElementById('ai-pattern');
  const aiCoverage = document.getElementById('ai-coverage');
  const aiConfidenceBar = document.getElementById('ai-confidence-bar');
  const aiConfidenceLabel = document.getElementById('ai-confidence-label');
  const aiSafetyAlert = document.getElementById('ai-safety-alert');
  const aiSummary = document.getElementById('ai-summary');
  const aiSuggestedCategory = document.getElementById('ai-suggested-category');
  const aiSuggestedPriority = document.getElementById('ai-suggested-priority');
  const aiApplyBtn = document.getElementById('ai-apply-btn');
  const aiRecommendations = document.getElementById('ai-recommendations');
  const aiSaveNoteBtn = document.getElementById('ai-save-note-btn');

  const deleteDialog = document.getElementById('delete-dialog');
  const deleteTarget = document.getElementById('delete-target');
  const deleteError = document.getElementById('delete-error');
  const deleteConfirm = document.getElementById('delete-confirm');
  const deleteCancel = document.getElementById('delete-cancel');
  const deleteClose = document.getElementById('delete-close');

  const defectsById = new Map();
  let reportPhotoQueue = [];
  let reportPhotoSeq = 0;
  let currentPhotos = [];
  let currentAnalysis = null;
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
  // 3. Collapsible Report Panel
  // ---------------------------------------------------------------------------
  function setReportPanelOpen(isOpen, shouldFocus) {
    if (!reportPanel) return;
    reportPanel.classList.toggle('is-collapsed', !isOpen);
    if (toggleReportBtn) {
      toggleReportBtn.setAttribute('aria-expanded', isOpen ? 'true' : 'false');
    }
    if (isOpen && shouldFocus) {
      const titleInput = document.getElementById('title');
      if (titleInput) {
        titleInput.focus();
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

  // ---------------------------------------------------------------------------
  // 5. Table <-> Kanban Board View Switcher
  // ---------------------------------------------------------------------------
  function getSavedView() {
    try {
      const saved = window.localStorage.getItem(VIEW_STORAGE_KEY);
      if (saved === 'board' || saved === 'table') {
        return saved;
      }
    } catch (_) {
      // Storage may be unavailable.
    }
    return 'table';
  }

  function setActiveView(view, persist) {
    const mode = view === 'board' && boardView ? 'board' : 'table';
    if (tableView) {
      tableView.hidden = mode !== 'table';
    }
    if (boardView) {
      boardView.hidden = mode !== 'board';
    }
    if (viewTableBtn) {
      viewTableBtn.classList.toggle('is-active', mode === 'table');
      viewTableBtn.setAttribute('aria-pressed', mode === 'table' ? 'true' : 'false');
    }
    if (viewBoardBtn) {
      viewBoardBtn.classList.toggle('is-active', mode === 'board');
      viewBoardBtn.setAttribute('aria-pressed', mode === 'board' ? 'true' : 'false');
    }
    if (persist) {
      try {
        window.localStorage.setItem(VIEW_STORAGE_KEY, mode);
      } catch (_) {
        // Non-fatal if storage is blocked.
      }
    }
  }

  if (viewTableBtn) {
    viewTableBtn.addEventListener('click', () => {
      setActiveView('table', true);
    });
  }

  if (viewBoardBtn) {
    viewBoardBtn.addEventListener('click', () => {
      setActiveView('board', true);
    });
  }

  setActiveView(getSavedView(), false);

  // ---------------------------------------------------------------------------
  // Summary & Filter Helpers
  // ---------------------------------------------------------------------------
  function renderSummary(summary) {
    if (!summary) return;
    if (summaryTotal) summaryTotal.textContent = String(summary.total ?? 0);
    if (summaryOpen) summaryOpen.textContent = String(summary.open ?? 0);
    if (summaryInProgress) summaryInProgress.textContent = String(summary.in_progress ?? 0);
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

  function hasActiveFilters() {
    const q = filterQ ? filterQ.value.trim() : '';
    const status = filterStatus ? filterStatus.value : '';
    const priority = filterPriority ? filterPriority.value : '';
    const category = filterCategory ? filterCategory.value : '';
    const overdue = filterOverdue ? filterOverdue.checked : false;
    return Boolean(q || status || priority || category || overdue);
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
    if (filterOverdue && filterOverdue.checked) {
      params.set('overdue', 'true');
    }
    return params;
  }

  function buildFilterURL() {
    const qs = buildFilterParams().toString();
    return qs ? '/api/defects?' + qs : '/api/defects';
  }

  function updateExportLink() {
    if (!exportCsvLink) return;
    const qs = buildFilterParams().toString();
    exportCsvLink.href = qs ? '/api/defects/export.csv?' + qs : '/api/defects/export.csv';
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
      : 'No defects yet. Report your first observation above.';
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
    locTd.textContent = defect.location;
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
    tr.appendChild(statusTd);

    const actionsTd = document.createElement('td');
    actionsTd.className = 'cell-actions';
    const actionGroup = document.createElement('div');
    actionGroup.className = 'row-actions';

    const editBtn = document.createElement('button');
    editBtn.type = 'button';
    editBtn.className = 'action-btn action-edit';
    editBtn.textContent = 'Details / Edit';
    editBtn.setAttribute('aria-label', 'Details and edit defect ' + formatRef(defect.id));
    editBtn.addEventListener('click', () => {
      openEditDialog(defect.id);
    });

    const deleteBtn = document.createElement('button');
    deleteBtn.type = 'button';
    deleteBtn.className = 'action-btn action-delete';
    deleteBtn.textContent = 'Delete';
    deleteBtn.setAttribute('aria-label', 'Delete defect ' + formatRef(defect.id));
    deleteBtn.addEventListener('click', () => {
      openDeleteDialog(defect.id);
    });

    actionGroup.appendChild(editBtn);
    actionGroup.appendChild(deleteBtn);
    actionsTd.appendChild(actionGroup);
    tr.appendChild(actionsTd);

    return tr;
  }

  function createKanbanCard(defect) {
    const card = document.createElement('article');
    card.className = 'kanban-card';
    card.dataset.defectId = String(defect.id);
    card.dataset.priority = defect.priority || 'Medium';

    const top = document.createElement('div');
    top.className = 'kanban-card-top';

    const refSpan = document.createElement('span');
    refSpan.className = 'reference';
    refSpan.textContent = formatRef(defect.id);
    top.appendChild(refSpan);

    const prioBadge = document.createElement('span');
    prioBadge.className = 'badge';
    prioBadge.dataset.priority = defect.priority || 'Medium';
    prioBadge.textContent = defect.priority || 'Medium';
    top.appendChild(prioBadge);
    card.appendChild(top);

    const titleEl = document.createElement('h3');
    titleEl.className = 'kanban-card-title';
    titleEl.textContent = defect.title;
    card.appendChild(titleEl);

    const meta = document.createElement('div');
    meta.className = 'kanban-card-meta';

    if (defect.location) {
      const locSpan = document.createElement('span');
      locSpan.className = 'kanban-meta-location';
      locSpan.textContent = defect.location;
      meta.appendChild(locSpan);
    }

    const category = defect.category || 'General';
    const catBadge = document.createElement('span');
    catBadge.className = 'category-tag category-badge';
    catBadge.dataset.category = category;
    catBadge.textContent = category;
    meta.appendChild(catBadge);

    if (defect.assignee) {
      const assigneeSpan = document.createElement('span');
      assigneeSpan.className = 'kanban-meta-assignee';
      assigneeSpan.textContent = defect.assignee;
      meta.appendChild(assigneeSpan);
    }

    if (defect.due_date) {
      const dueSpan = document.createElement('span');
      dueSpan.className = 'due-date';
      dueSpan.textContent = 'Due ' + defect.due_date;
      meta.appendChild(dueSpan);
    }

    if (defect.overdue) {
      const overdueBadge = document.createElement('span');
      overdueBadge.className = 'overdue-pill overdue-badge';
      overdueBadge.textContent = 'Overdue';
      meta.appendChild(overdueBadge);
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
      meta.appendChild(photoPill);
    }

    card.appendChild(meta);

    const actions = document.createElement('div');
    actions.className = 'kanban-card-actions';

    const detailsBtn = document.createElement('button');
    detailsBtn.type = 'button';
    detailsBtn.className = 'action-btn action-edit';
    detailsBtn.textContent = 'Details';
    detailsBtn.setAttribute('aria-label', 'Open details for defect ' + formatRef(defect.id));
    detailsBtn.addEventListener('click', () => {
      openEditDialog(defect.id);
    });
    actions.appendChild(detailsBtn);

    const quickMoves = [];
    if (defect.status === 'Open') {
      quickMoves.push({ label: '→ In progress', nextStatus: 'In progress' });
      quickMoves.push({ label: '→ Resolved', nextStatus: 'Resolved' });
    } else if (defect.status === 'In progress') {
      quickMoves.push({ label: '→ Resolved', nextStatus: 'Resolved' });
      quickMoves.push({ label: '↺ Reopen', nextStatus: 'Open' });
    } else if (defect.status === 'Resolved') {
      quickMoves.push({ label: '↺ Reopen', nextStatus: 'Open' });
    }

    for (const move of quickMoves) {
      const moveBtn = document.createElement('button');
      moveBtn.type = 'button';
      moveBtn.className = 'action-btn action-move';
      moveBtn.textContent = move.label;
      moveBtn.setAttribute(
        'aria-label',
        'Move defect ' + formatRef(defect.id) + ' to ' + move.nextStatus
      );
      moveBtn.addEventListener('click', () => {
        handleQuickStatusMove(defect.id, move.nextStatus, moveBtn);
      });
      actions.appendChild(moveBtn);
    }

    card.appendChild(actions);
    return card;
  }

  function renderBoardColumn(colEl, items, emptyMessage) {
    if (!colEl) return;
    const fragment = document.createDocumentFragment();
    if (items.length === 0) {
      const empty = document.createElement('p');
      empty.className = 'kanban-empty';
      empty.textContent = emptyMessage;
      fragment.appendChild(empty);
    } else {
      for (const defect of items) {
        fragment.appendChild(createKanbanCard(defect));
      }
    }
    colEl.replaceChildren(fragment);
  }

  function renderBoard(defects) {
    if (!boardColOpen && !boardColProgress && !boardColResolved) return;
    const list = Array.isArray(defects) ? defects : [];
    const openItems = [];
    const progressItems = [];
    const resolvedItems = [];

    for (const defect of list) {
      if (defect.status === 'In progress') {
        progressItems.push(defect);
      } else if (defect.status === 'Resolved') {
        resolvedItems.push(defect);
      } else {
        openItems.push(defect);
      }
    }

    if (boardCountOpen) boardCountOpen.textContent = String(openItems.length);
    if (boardCountProgress) boardCountProgress.textContent = String(progressItems.length);
    if (boardCountResolved) boardCountResolved.textContent = String(resolvedItems.length);

    const filtered = hasActiveFilters();
    renderBoardColumn(
      boardColOpen,
      openItems,
      filtered ? 'No matching open defects.' : 'No open defects.'
    );
    renderBoardColumn(
      boardColProgress,
      progressItems,
      filtered ? 'No matching in-progress defects.' : 'Nothing in progress.'
    );
    renderBoardColumn(
      boardColResolved,
      resolvedItems,
      filtered ? 'No matching resolved defects.' : 'No resolved defects.'
    );
  }

  function replaceDefectRow(defect) {
    defectsById.set(defect.id, defect);
    const existing = tbody.querySelector('tr[data-defect-id="' + defect.id + '"]');
    if (existing) {
      existing.replaceWith(createDefectRow(defect));
    }
    renderBoard(Array.from(defectsById.values()));
  }

  function renderTable(defects) {
    defectsById.clear();
    const list = Array.isArray(defects) ? defects : [];
    const fragment = document.createDocumentFragment();
    if (list.length === 0) {
      fragment.appendChild(createEmptyRow(hasActiveFilters()));
    } else {
      for (const defect of list) {
        defectsById.set(defect.id, defect);
        fragment.appendChild(createDefectRow(defect));
      }
    }
    tbody.replaceChildren(fragment);
    renderBoard(list);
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
    if (activeController) {
      activeController.abort();
    }
    activeController = new AbortController();

    try {
      const data = await apiFetch(buildFilterURL(), { signal: activeController.signal });
      if (seq !== loadSeq) return;
      renderTable(data.defects || []);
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
    const current = defectsById.get(id);
    const previousStatus = current ? current.status : selectEl.dataset.status || 'Open';
    const nextStatus = selectEl.value;
    selectEl.disabled = true;

    try {
      const data = await apiFetch('/api/defects/' + id, {
        method: 'PATCH',
        body: { status: nextStatus },
      });
      if (data && data.defect) {
        replaceDefectRow(data.defect);
      }
      if (data && data.summary) {
        renderSummary(data.summary);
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
    if (btn) btn.disabled = true;
    try {
      const data = await apiFetch('/api/defects/' + id, {
        method: 'PATCH',
        body: { status: nextStatus },
      });
      if (data && data.defect) {
        replaceDefectRow(data.defect);
      }
      if (data && data.summary) {
        renderSummary(data.summary);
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

    const delBtn = document.createElement('button');
    delBtn.type = 'button';
    delBtn.className = 'action-btn action-delete photo-delete-btn photo-delete';
    delBtn.textContent = 'Delete';
    delBtn.setAttribute('aria-label', 'Delete photo ' + (photo.filename || ''));
    delBtn.addEventListener('click', () => {
      handleDeletePhoto(defectId, photo.id, delBtn);
    });

    caption.appendChild(meta);
    caption.appendChild(delBtn);
    card.appendChild(caption);

    return card;
  }

  function renderPhotos(defectId, photos) {
    const list = Array.isArray(photos) ? photos : [];
    currentPhotos = list.slice();
    populateAiPhotoSelect(currentPhotos);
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
            currentPhotos.push(data.photo);
            populateAiPhotoSelect(currentPhotos);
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
      currentPhotos = currentPhotos.filter((p) => Number(p.id) !== Number(photoId));
      populateAiPhotoSelect(currentPhotos);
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
  // AI Crack Detection & Defect Suggestions
  // ---------------------------------------------------------------------------
  function populateAiPhotoSelect(photos) {
    if (!aiPhotoSelect) return;
    const prevValue = aiPhotoSelect.value || '';
    const list = Array.isArray(photos) ? photos : [];
    const fragment = document.createDocumentFragment();

    if (list.length === 0) {
      const textOpt = document.createElement('option');
      textOpt.value = '0';
      textOpt.textContent = 'Text only (no photos)';
      fragment.appendChild(textOpt);
      aiPhotoSelect.replaceChildren(fragment);
      aiPhotoSelect.value = '0';
      return;
    }

    const hasMulti = list.length >= 2;
    let hasPrev = false;

    if (hasMulti) {
      const allOpt = document.createElement('option');
      allOpt.value = 'all';
      const count = Math.min(list.length, 4);
      allOpt.textContent = 'All photos (multi-angle, ' + count + ')';
      fragment.appendChild(allOpt);
      if (prevValue === 'all') {
        hasPrev = true;
      }
    }

    for (const photo of list) {
      const opt = document.createElement('option');
      const val = String(photo.id);
      opt.value = val;
      opt.textContent = photo.filename || 'Photo #' + photo.id;
      if (val === prevValue) {
        hasPrev = true;
      }
      fragment.appendChild(opt);
    }

    aiPhotoSelect.replaceChildren(fragment);
    if (hasPrev && prevValue !== '') {
      aiPhotoSelect.value = prevValue;
    } else {
      aiPhotoSelect.value = hasMulti ? 'all' : String(list[0].id);
    }
  }

  function describeAnalysisEngine(rawEngine) {
    const engine = typeof rawEngine === 'string' ? rawEngine.trim() : '';
    if (engine === 'ollama' || engine.startsWith('ollama:')) {
      const colonIdx = engine.indexOf(':');
      const model = colonIdx >= 0 ? engine.slice(colonIdx + 1).trim() : '';
      const label = model ? 'Ollama Vision · ' + model : 'Ollama Vision';
      return {
        engineKey: 'ollama',
        kind: 'ollama',
        badgeText: label,
        noteLabel: label,
      };
    }
    if (engine === 'gemini-vision' || engine.startsWith('gemini-vision:')) {
      const colonIdx = engine.indexOf(':');
      const model = colonIdx >= 0 ? engine.slice(colonIdx + 1).trim() : '';
      const label = model ? 'Gemini Vision · ' + model : 'Gemini Vision';
      return {
        engineKey: 'gemini-vision',
        kind: 'gemini-vision',
        badgeText: label,
        noteLabel: label,
      };
    }
    if (!engine || engine === 'local-cv') {
      return {
        engineKey: 'local-cv',
        kind: 'local-cv',
        badgeText: 'Offline CV (set OLLAMA_MODEL or GEMINI_API_KEY for AI Vision)',
        noteLabel: 'Offline CV',
      };
    }
    return {
      engineKey: engine,
      kind: engine,
      badgeText: engine,
      noteLabel: engine,
    };
  }

  function renderAnalysis(analysis) {
    currentAnalysis = analysis || null;
    if (!analysis) {
      if (aiResults) aiResults.hidden = true;
      if (aiEmpty) aiEmpty.hidden = false;
      if (aiEngineBadge) {
        aiEngineBadge.hidden = true;
        aiEngineBadge.textContent = '';
        delete aiEngineBadge.dataset.engine;
      }
      if (aiSafetyAlert) {
        aiSafetyAlert.hidden = true;
        aiSafetyAlert.textContent = '';
      }
      if (aiRecommendations) {
        aiRecommendations.replaceChildren();
      }
      return;
    }

    if (aiEmpty) aiEmpty.hidden = true;
    if (aiResults) aiResults.hidden = false;

    if (aiEngineBadge) {
      const engineInfo = describeAnalysisEngine(analysis.engine);
      aiEngineBadge.dataset.engine = engineInfo.engineKey;
      aiEngineBadge.textContent = engineInfo.badgeText;
      aiEngineBadge.hidden = false;
    }

    if (aiCrackBadge) {
      const detected = Boolean(analysis.crack_detected);
      const pattern = analysis.pattern || '';
      aiCrackBadge.dataset.detected = detected ? 'true' : 'false';
      if (pattern === 'Non-construction / Graphic image') {
        aiCrackBadge.textContent = 'Non-Construction Image';
      } else if (detected) {
        if (pattern === 'Hole / Spalling / Impact Damage') {
          aiCrackBadge.textContent = 'Hole / Damage Detected';
        } else if (pattern === 'Surface Staining / Moisture') {
          aiCrackBadge.textContent = 'Moisture / Stain Detected';
        } else if (pattern === 'Installation / Safety Defect') {
          aiCrackBadge.textContent = 'Defect Detected';
        } else {
          aiCrackBadge.textContent = 'Crack Detected';
        }
      } else if (pattern === 'Hole / Spalling / Impact Damage') {
        aiCrackBadge.textContent = 'Hole / Damage Noted';
      } else if (pattern === 'Surface Staining / Moisture') {
        aiCrackBadge.textContent = 'Moisture / Stain Noted';
      } else if (pattern === 'Installation / Safety Defect') {
        aiCrackBadge.textContent = 'Defect Noted';
      } else {
        aiCrackBadge.textContent = 'No Defect Detected';
      }
    }

    if (aiSeverityBadge) {
      const severity = analysis.severity || 'None';
      aiSeverityBadge.dataset.severity = severity;
      aiSeverityBadge.textContent = 'Severity: ' + severity;
    }

    if (aiPattern) {
      aiPattern.textContent = analysis.pattern || 'None detected';
    }

    if (aiCoverage) {
      const cov = Number(analysis.crack_coverage_pct || 0);
      aiCoverage.textContent = cov.toFixed(1) + '%';
    }

    const confPct = Math.min(100, Math.max(0, Math.round(Number(analysis.confidence || 0) * 100)));
    if (aiConfidenceBar) {
      aiConfidenceBar.value = confPct;
    }
    if (aiConfidenceLabel) {
      aiConfidenceLabel.textContent = confPct + '%';
    }

    if (aiSafetyAlert) {
      if (analysis.safety_flag) {
        aiSafetyAlert.textContent =
          analysis.safety_note || 'Potential safety hazard detected; arrange qualified inspection.';
        aiSafetyAlert.hidden = false;
      } else {
        aiSafetyAlert.textContent = '';
        aiSafetyAlert.hidden = true;
      }
    }

    if (aiSummary) {
      aiSummary.textContent = analysis.summary || '';
    }

    if (aiSuggestedCategory) {
      const cat = analysis.suggested_category || 'General';
      aiSuggestedCategory.textContent = cat;
      aiSuggestedCategory.dataset.category = cat;
    }

    if (aiSuggestedPriority) {
      const prio = analysis.suggested_priority || 'Medium';
      aiSuggestedPriority.textContent = prio;
      aiSuggestedPriority.dataset.priority = prio;
    }

    if (aiRecommendations) {
      const recs = Array.isArray(analysis.recommendations) ? analysis.recommendations : [];
      const fragment = document.createDocumentFragment();
      if (recs.length === 0) {
        const li = document.createElement('li');
        li.textContent = 'No specific remediation steps recommended.';
        fragment.appendChild(li);
      } else {
        for (const rec of recs) {
          const li = document.createElement('li');
          li.textContent = String(rec);
          fragment.appendChild(li);
        }
      }
      aiRecommendations.replaceChildren(fragment);
    }
  }

  function formatAnalysisNote(analysis) {
    const confPct = Math.min(100, Math.max(0, Math.round(Number(analysis.confidence || 0) * 100)));
    const cov = Number(analysis.crack_coverage_pct || 0).toFixed(1);
    const engineLabel = describeAnalysisEngine(analysis.engine).noteLabel;
    const lines = [
      'AI Crack Analysis (' + engineLabel + ')',
      'Status: ' +
        (analysis.crack_detected ? 'Crack detected' : 'No crack detected') +
        ' | Severity: ' +
        (analysis.severity || 'None') +
        ' | Confidence: ' +
        confPct +
        '% | Coverage: ' +
        cov +
        '%',
    ];
    if (analysis.pattern) {
      lines.push('Pattern: ' + analysis.pattern);
    }
    lines.push(
      'Suggested: ' +
        (analysis.suggested_category || 'General') +
        ' / ' +
        (analysis.suggested_priority || 'Medium') +
        ' priority'
    );
    if (analysis.safety_flag && analysis.safety_note) {
      lines.push('Safety alert: ' + analysis.safety_note);
    }
    if (analysis.summary) {
      lines.push('Summary: ' + analysis.summary);
    }
    const recs = Array.isArray(analysis.recommendations) ? analysis.recommendations : [];
    if (recs.length > 0) {
      lines.push('Recommendations:');
      for (const rec of recs) {
        lines.push('- ' + String(rec));
      }
    }
    const full = lines.join('\n');
    return full.length > 995 ? full.slice(0, 992) + '...' : full;
  }

  async function loadModalDetails(defectId) {
    const seq = ++modalLoadSeq;
    showInlineError(photosError, '');
    showInlineError(notesError, '');
    showInlineError(aiError, '');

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

    const [photosResult, notesResult, analysisResult] = await Promise.allSettled([
      apiFetch('/api/defects/' + defectId + '/photos'),
      apiFetch('/api/defects/' + defectId + '/notes'),
      apiFetch('/api/defects/' + defectId + '/analysis'),
    ]);

    if (seq !== modalLoadSeq || editingId !== defectId) return;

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

    if (analysisResult.status === 'fulfilled') {
      const analysis = analysisResult.value ? analysisResult.value.analysis : null;
      renderAnalysis(analysis);
    } else {
      renderAnalysis(null);
      showInlineError(
        aiError,
        (analysisResult.reason && analysisResult.reason.message) ||
          'Unable to load saved AI analysis.'
      );
    }
  }

  // ---------------------------------------------------------------------------
  // Modals (Edit & Delete)
  // ---------------------------------------------------------------------------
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
    if (editAssignee) editAssignee.value = defect.assignee || '';
    if (editDueDate) editDueDate.value = defect.due_date || '';
    if (editDescription) editDescription.value = defect.description || '';
    if (photosCount) photosCount.textContent = String(defect.photo_count || 0);
    if (photoInput) photoInput.value = '';
    updateSelectedPhotoName(null);
    if (noteBody) noteBody.value = '';

    showInlineError(editError, '');
    showInlineError(photosError, '');
    showInlineError(notesError, '');
    showInlineError(aiError, '');
    currentPhotos = [];
    populateAiPhotoSelect([]);
    renderAnalysis(null);

    if (!editDialog.open) {
      editDialog.showModal();
    }
    if (options && options.focusPhotos && photosGallery) {
      photosGallery.scrollIntoView({ behavior: 'smooth', block: 'center' });
    } else if (editTitle) {
      editTitle.focus();
    }
    loadModalDetails(id);
  }

  function closeEditDialog() {
    editingId = null;
    currentPhotos = [];
    currentAnalysis = null;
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

  if (filterStatus) {
    filterStatus.addEventListener('change', () => {
      syncStatusTabs(filterStatus.value);
      loadDefects();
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

  if (filterOverdue) {
    filterOverdue.addEventListener('change', () => {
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
      if (filterOverdue) filterOverdue.checked = false;
      syncStatusTabs('');
      loadDefects();
    });
  }

  if (editForm) {
    editForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (editingId === null) return;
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

  if (aiAnalyzeBtn) {
    aiAnalyzeBtn.addEventListener('click', async () => {
      if (editingId === null) return;
      showInlineError(aiError, '');

      const id = editingId;
      const rawSelection = aiPhotoSelect ? aiPhotoSelect.value : '0';
      let payload = {};
      if (rawSelection === 'all') {
        payload = { all_photos: true };
      } else {
        const selectedPhotoId = Number(rawSelection || 0);
        if (selectedPhotoId > 0) {
          payload = { photo_id: selectedPhotoId };
        }
      }

      aiAnalyzeBtn.disabled = true;
      aiAnalyzeBtn.textContent = rawSelection === 'all' ? 'Analyzing multiple angles…' : 'Analyzing…';

      try {
        const data = await apiFetch('/api/defects/' + id + '/analyze', {
          method: 'POST',
          body: payload,
        });
        if (editingId !== id) return;
        if (data && data.analysis) {
          renderAnalysis(data.analysis);
        }
        showToast('AI crack analysis complete.', 'success');
      } catch (err) {
        if (editingId !== id) return;
        const msg = (err && err.message) || 'Unable to run AI analysis.';
        showInlineError(aiError, msg);
        showToast(msg, 'error');
      } finally {
        aiAnalyzeBtn.disabled = false;
        aiAnalyzeBtn.textContent = 'Analyze for Cracks & Suggestions';
      }
    });
  }

  if (aiApplyBtn) {
    aiApplyBtn.addEventListener('click', async () => {
      if (editingId === null || !currentAnalysis) return;
      showInlineError(aiError, '');

      const id = editingId;
      const category = currentAnalysis.suggested_category || 'General';
      const priority = currentAnalysis.suggested_priority || 'Medium';

      aiApplyBtn.disabled = true;
      try {
        const data = await apiFetch('/api/defects/' + id, {
          method: 'PATCH',
          body: { category, priority },
        });
        if (editingId !== id) return;
        if (data && data.defect) {
          if (editCategory) editCategory.value = data.defect.category || 'General';
          if (editPriority) editPriority.value = data.defect.priority || 'Medium';
          replaceDefectRow(data.defect);
        }
        if (data && data.summary) {
          renderSummary(data.summary);
        }
        showToast('Applied AI suggestions (' + category + ' · ' + priority + ').', 'success');

        const categoryFilteredOut =
          filterCategory && filterCategory.value && filterCategory.value !== category;
        const priorityFilteredOut =
          filterPriority && filterPriority.value && filterPriority.value !== priority;
        if (categoryFilteredOut || priorityFilteredOut) {
          loadDefects();
        }
      } catch (err) {
        if (editingId !== id) return;
        const msg = (err && err.message) || 'Unable to apply AI suggestions.';
        showInlineError(aiError, msg);
        showToast(msg, 'error');
      } finally {
        aiApplyBtn.disabled = false;
      }
    });
  }

  if (aiSaveNoteBtn) {
    aiSaveNoteBtn.addEventListener('click', async () => {
      if (editingId === null || !currentAnalysis) return;
      showInlineError(aiError, '');
      showInlineError(notesError, '');

      const id = editingId;
      const bodyText = formatAnalysisNote(currentAnalysis);

      aiSaveNoteBtn.disabled = true;
      try {
        const data = await apiFetch('/api/defects/' + id + '/notes', {
          method: 'POST',
          body: {
            author: 'AI Inspector',
            body: bodyText,
          },
        });
        if (editingId !== id) return;
        if (data && data.note && notesTimeline) {
          const empty = notesTimeline.querySelector('.modal-empty');
          if (empty) empty.remove();
          notesTimeline.appendChild(createNoteItem(data.note));
        }
        showToast('AI report saved to activity log.', 'success');
      } catch (err) {
        if (editingId !== id) return;
        const msg = (err && err.message) || 'Unable to save AI report to notes.';
        showInlineError(aiError, msg);
        showToast(msg, 'error');
      } finally {
        aiSaveNoteBtn.disabled = false;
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
        renderBoard(Array.from(defectsById.values()));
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

  syncStatusTabs(filterStatus ? filterStatus.value : '');
  updateExportLink();
  loadDefects();
})();
