(() => {
  'use strict';

  const STATUSES = ['Open', 'In progress', 'Resolved'];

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
  const filterClear = document.getElementById('filter-clear');
  const registerNote = document.getElementById('register-note');

  const summaryTotal = document.querySelector('[data-summary-total]');
  const summaryOpen = document.querySelector('[data-summary-open]');
  const summaryInProgress = document.querySelector('[data-summary-in-progress]');
  const summaryResolved = document.querySelector('[data-summary-resolved]');

  const editDialog = document.getElementById('edit-dialog');
  const editForm = document.getElementById('edit-form');
  const editRef = document.getElementById('edit-ref');
  const editTitle = document.getElementById('edit-title');
  const editLocation = document.getElementById('edit-location');
  const editDescription = document.getElementById('edit-description');
  const editPriority = document.getElementById('edit-priority');
  const editStatus = document.getElementById('edit-status');
  const editError = document.getElementById('edit-error');
  const editSave = document.getElementById('edit-save');
  const editCancel = document.getElementById('edit-cancel');
  const editClose = document.getElementById('edit-close');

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
  let editingId = null;
  let deletingId = null;

  function formatRef(id) {
    return '#' + String(id).padStart(3, '0');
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
    if (summaryTotal) summaryTotal.textContent = String(summary.total);
    if (summaryOpen) summaryOpen.textContent = String(summary.open);
    if (summaryInProgress) summaryInProgress.textContent = String(summary.in_progress);
    if (summaryResolved) summaryResolved.textContent = String(summary.resolved);
  }

  function hasActiveFilters() {
    const q = filterQ ? filterQ.value.trim() : '';
    const status = filterStatus ? filterStatus.value : '';
    const priority = filterPriority ? filterPriority.value : '';
    return Boolean(q || status || priority);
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
    const headers = { Accept: 'application/json' };

    if (method === 'POST' || method === 'PATCH' || method === 'PUT') {
      headers['Content-Type'] = 'application/json';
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
      fetchOpts.body = JSON.stringify(opts.body);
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
    td.colSpan = 6;
    td.className = 'empty-cell';
    td.textContent = filtered
      ? 'No defects match your current filters.'
      : 'No defects yet. Report your first observation above.';
    tr.appendChild(td);
    return tr;
  }

  function createDefectRow(defect) {
    const tr = document.createElement('tr');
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
    tr.appendChild(obsTd);

    const locTd = document.createElement('td');
    locTd.className = 'cell-location';
    locTd.textContent = defect.location;
    tr.appendChild(locTd);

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
    editBtn.textContent = 'Edit';
    editBtn.setAttribute('aria-label', 'Edit defect ' + formatRef(defect.id));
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

  function buildFilterURL() {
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
    const qs = params.toString();
    return qs ? '/api/defects?' + qs : '/api/defects';
  }

  async function loadDefects() {
    const seq = ++loadSeq;
    if (activeController) {
      activeController.abort();
    }
    activeController = new AbortController();

    try {
      const data = await apiFetch(buildFilterURL(), { signal: activeController.signal });
      if (seq !== loadSeq) return;
      renderTable(data.defects || []);
      renderSummary(data.summary);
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
        defectsById.set(id, data.defect);
        selectEl.value = data.defect.status;
        selectEl.dataset.status = data.defect.status;
      }
      if (data && data.summary) {
        renderSummary(data.summary);
      }
      showBanner('Defect ' + formatRef(id) + ' marked as ' + nextStatus + '.', 'success');

      if (filterStatus && filterStatus.value && filterStatus.value !== nextStatus) {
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

  function openEditDialog(id) {
    const defect = defectsById.get(id);
    if (!defect || !editDialog) return;
    editingId = id;
    if (editRef) editRef.textContent = formatRef(defect.id);
    if (editTitle) editTitle.value = defect.title || '';
    if (editLocation) editLocation.value = defect.location || '';
    if (editDescription) editDescription.value = defect.description || '';
    if (editPriority) editPriority.value = defect.priority || 'Medium';
    if (editStatus) editStatus.value = defect.status || 'Open';
    showInlineError(editError, '');
    editDialog.showModal();
    if (editTitle) editTitle.focus();
  }

  function closeEditDialog() {
    editingId = null;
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
      const descriptionInput = document.getElementById('description');

      const payload = {
        title: titleInput ? titleInput.value : '',
        location: locationInput ? locationInput.value : '',
        priority: priorityInput ? priorityInput.value : 'Medium',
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

  if (filterClear) {
    filterClear.addEventListener('click', () => {
      if (searchTimer) {
        window.clearTimeout(searchTimer);
        searchTimer = null;
      }
      if (filterQ) filterQ.value = '';
      if (filterStatus) filterStatus.value = '';
      if (filterPriority) filterPriority.value = '';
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
        description: editDescription ? editDescription.value : '',
        priority: editPriority ? editPriority.value : 'Medium',
        status: editStatus ? editStatus.value : 'Open',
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

  loadDefects();
})();
