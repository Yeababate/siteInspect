(() => {
  'use strict';

  const STATUSES = ['Open', 'In progress', 'Resolved'];
  const MAX_PHOTO_BYTES = 5 * 1024 * 1024;

  const csrfMeta = document.querySelector('meta[name="csrf-token"]');
  const csrfToken = csrfMeta ? csrfMeta.getAttribute('content') || '' : '';

  const tbody = document.getElementById('defects-tbody');
  if (!tbody) {
    return;
  }

  const reportForm = document.getElementById('report-form');
  const reportSubmit = document.getElementById('report-submit');
  const formError = document.getElementById('form-error');
  const statusBanner = document.getElementById('status-banner');

  const filterForm = document.getElementById('filter-form');
  const filterQ = document.getElementById('filter-q');
  const filterStatus = document.getElementById('filter-status');
  const filterPriority = document.getElementById('filter-priority');
  const filterCategory = document.getElementById('filter-category');
  const filterOverdue = document.getElementById('filter-overdue');
  const filterClear = document.getElementById('filter-clear');
  const exportCsvLink = document.getElementById('export-csv');
  const registerNote = document.getElementById('register-note');

  const summaryTotal = document.querySelector('[data-summary-total]');
  const summaryOpen = document.querySelector('[data-summary-open]');
  const summaryInProgress = document.querySelector('[data-summary-in-progress]');
  const summaryResolved = document.querySelector('[data-summary-resolved]');
  const summaryHighOpen = document.querySelector('[data-summary-high-open]');
  const summaryOverdue = document.querySelector('[data-summary-overdue]');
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
  const photoUploadForm = document.getElementById('photo-upload-form');
  const photoInput = document.getElementById('photo-input');
  const photoUploadBtn = document.getElementById('photo-upload-btn');
  const photosGallery = document.getElementById('photos-gallery');

  const notesError = document.getElementById('notes-error');
  const notesTimeline = document.getElementById('notes-timeline');
  const noteForm = document.getElementById('note-form');
  const noteAuthor = document.getElementById('note-author');
  const noteBody = document.getElementById('note-body');
  const noteSubmit = document.getElementById('note-submit');

  const deleteDialog = document.getElementById('delete-dialog');
  const deleteTarget = document.getElementById('delete-target');
  const deleteError = document.getElementById('delete-error');
  const deleteConfirm = document.getElementById('delete-confirm');
  const deleteCancel = document.getElementById('delete-cancel');
  const deleteClose = document.getElementById('delete-close');

  const defectsById = new Map();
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
    }
    if (summaryOverdueCard) {
      summaryOverdueCard.classList.toggle('stat-card-danger', overdue > 0);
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
      const photoPill = document.createElement('span');
      photoPill.className = 'photo-pill';
      photoPill.dataset.photoCount = String(photoCount);
      photoPill.textContent = photoCountLabel(photoCount);
      obsTd.appendChild(photoPill);
    }
    tr.appendChild(obsTd);

    const catTd = document.createElement('td');
    const catTag = document.createElement('span');
    const category = defect.category || 'General';
    catTag.className = 'category-tag';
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
        overduePill.className = 'overdue-pill';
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

  function replaceDefectRow(defect) {
    defectsById.set(defect.id, defect);
    const existing = tbody.querySelector('tr[data-defect-id="' + defect.id + '"]');
    if (existing) {
      existing.replaceWith(createDefectRow(defect));
    }
  }

  function renderTable(defects) {
    defectsById.clear();
    const fragment = document.createDocumentFragment();
    if (!defects || defects.length === 0) {
      fragment.appendChild(createEmptyRow(hasActiveFilters()));
    } else {
      for (const defect of defects) {
        defectsById.set(defect.id, defect);
        fragment.appendChild(createDefectRow(defect));
      }
    }
    tbody.replaceChildren(fragment);
    updateRegisterNote(defects ? defects.length : 0);
  }

  function maybeHandleInitialHash() {
    if (handledInitialHash) return;
    handledInitialHash = true;
    const match = /^#defect-(\d+)$/.exec(window.location.hash || '');
    if (!match) return;
    const id = Number(match[1]);
    if (!Number.isInteger(id) || id <= 0 || !defectsById.has(id)) return;
    const row = document.getElementById('defect-' + id);
    if (row) {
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
      showBanner(err.message || 'Unable to load defects.', 'error');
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
      showBanner('Defect ' + formatRef(id) + ' marked as ' + nextStatus + '.', 'success');

      const statusFilteredOut = filterStatus && filterStatus.value && filterStatus.value !== nextStatus;
      const overdueFilteredOut = filterOverdue && filterOverdue.checked && data && data.defect && !data.defect.overdue;
      if (statusFilteredOut || overdueFilteredOut) {
        loadDefects();
      }
    } catch (err) {
      selectEl.value = previousStatus;
      selectEl.dataset.status = previousStatus;
      showBanner(err.message || 'Unable to update status.', 'error');
    } finally {
      selectEl.disabled = false;
    }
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
    link.setAttribute('aria-label', 'Open full image ' + (photo.filename || 'site photo'));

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
    delBtn.className = 'action-btn action-delete photo-delete-btn';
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
    if (!photosGallery) return;
    const list = Array.isArray(photos) ? photos : [];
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
    } catch (err) {
      showInlineError(photosError, err.message || 'Unable to delete photo.');
      if (btn) btn.disabled = false;
    }
  }

  function createNoteItem(note) {
    const li = document.createElement('li');
    const isStatusChange = note.kind === 'status_change';
    li.className = isStatusChange ? 'note-item note-item-audit' : 'note-item note-item-comment';

    const head = document.createElement('div');
    head.className = 'note-head';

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

  async function loadModalDetails(defectId) {
    const seq = ++modalLoadSeq;
    showInlineError(photosError, '');
    showInlineError(notesError, '');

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
  }

  function openEditDialog(id) {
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
    if (noteBody) noteBody.value = '';

    showInlineError(editError, '');
    showInlineError(photosError, '');
    showInlineError(notesError, '');

    if (!editDialog.open) {
      editDialog.showModal();
    }
    if (editTitle) editTitle.focus();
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
        reportForm.reset();
        if (priorityInput) priorityInput.value = 'Medium';
        if (categoryInput) categoryInput.value = 'General';
        if (data && data.summary) {
          renderSummary(data.summary);
        }
        const createdRef = data && data.defect ? formatRef(data.defect.id) : '';
        showBanner('Defect ' + createdRef + ' reported.', 'success');
        await loadDefects();
      } catch (err) {
        showInlineError(formError, err.message || 'Unable to save defect.');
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
        showBanner('Defect ' + formatRef(id) + ' updated.', 'success');
        await loadDefects();
      } catch (err) {
        showInlineError(editError, err.message || 'Unable to update defect.');
      } finally {
        if (editSave) editSave.disabled = false;
      }
    });
  }

  if (photoUploadForm) {
    photoUploadForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      if (editingId === null) return;
      showInlineError(photosError, '');

      const file = photoInput && photoInput.files ? photoInput.files[0] : null;
      if (!file) {
        showInlineError(photosError, 'Select a JPEG, PNG, or WebP image to upload.');
        return;
      }
      if (file.size > MAX_PHOTO_BYTES) {
        showInlineError(photosError, 'Photo must be 5 MB or smaller.');
        return;
      }

      const id = editingId;
      const formData = new FormData();
      formData.append('photo', file);

      if (photoUploadBtn) photoUploadBtn.disabled = true;

      try {
        const data = await apiFetch('/api/defects/' + id + '/photos', {
          method: 'POST',
          body: formData,
        });
        if (editingId !== id) return;
        if (photoInput) photoInput.value = '';
        if (data && data.photo && photosGallery) {
          const empty = photosGallery.querySelector('.modal-empty');
          if (empty) empty.remove();
          photosGallery.appendChild(createPhotoCard(id, data.photo));
          const total = photosGallery.querySelectorAll('.photo-card').length;
          if (photosCount) photosCount.textContent = String(total);
          syncDefectPhotoCount(id, total);
        }
      } catch (err) {
        showInlineError(photosError, err.message || 'Unable to upload photo.');
      } finally {
        if (photoUploadBtn) photoUploadBtn.disabled = false;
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
      } catch (err) {
        showInlineError(notesError, err.message || 'Unable to add field note.');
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
        showBanner('Defect ' + formatRef(id) + ' deleted.', 'success');
        await refreshSummary();
      } catch (err) {
        showInlineError(deleteError, err.message || 'Unable to delete defect.');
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

  updateExportLink();
  loadDefects();
})();
