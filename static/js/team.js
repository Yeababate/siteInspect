(() => {
  'use strict';

  const TOAST_DURATION_MS = 3500;
  const MAX_TOASTS = 4;

  const tbody = document.getElementById('team-tbody');
  if (!tbody) {
    return;
  }

  const csrfMeta = document.querySelector('meta[name="csrf-token"]');
  const csrfToken = csrfMeta ? csrfMeta.getAttribute('content') || '' : '';
  const currentUsername = (document.body.dataset.userUsername || '').trim().toLowerCase();
  const isAdmin = (document.body.dataset.userRole || '').trim().toLowerCase() === 'admin';
  const colCount = isAdmin ? 4 : 3;

  const teamCount = document.getElementById('team-count');
  const teamStatus = document.getElementById('team-status');
  const inviteModal = document.getElementById('team-invite-modal');
  const openInviteBtn = document.getElementById('team-open-invite');
  const closeInviteBtn = document.getElementById('team-invite-close');
  const cancelInviteBtn = document.getElementById('team-invite-cancel');
  const createForm = document.getElementById('team-create-form');
  const createError = document.getElementById('team-create-error');
  const createSubmit = document.getElementById('team-create-submit');
  const displayNameInput = document.getElementById('team-display-name');
  const usernameInput = document.getElementById('team-username');
  const emailInput = document.getElementById('team-email');
  const roleSelect = document.getElementById('team-role');
  const inviteBanner = document.getElementById('team-invite-banner');
  const inviteMsg = document.getElementById('team-invite-msg');
  const inviteUrlInput = document.getElementById('team-invite-url');
  const inviteCopyBtn = document.getElementById('team-invite-copy');
  const deactivatedSection = document.getElementById('team-deactivated-section');
  const deactivatedToggle = document.getElementById('team-deactivated-toggle');
  const deactivatedList = document.getElementById('team-deactivated-list');
  const toastRegion = document.getElementById('toast-region');

  let deactivatedExpanded = false;
  let lastDeactivatedCount = 0;

  function showToast(message, tone) {
    if (!message) return;
    if (window.SiteInspect && typeof window.SiteInspect.showToast === 'function') {
      window.SiteInspect.showToast(message, tone);
      return;
    }
    if (!toastRegion) return;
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

  function formatNetworkError(err, fallback) {
    const si = window.SiteInspect;
    if (si && typeof si.isNetworkError === 'function' && si.isNetworkError(err)) {
      return si.OFFLINE_ERROR_MSG || fallback;
    }
    if (typeof navigator !== 'undefined' && navigator.onLine === false) {
      return (si && si.OFFLINE_ERROR_MSG) || fallback;
    }
    return fallback;
  }

  function showBanner(message, isError) {
    if (!teamStatus) return;
    teamStatus.textContent = message;
    teamStatus.classList.remove('is-hidden');
    teamStatus.classList.toggle('is-error', Boolean(isError));
  }

  function clearBanner() {
    if (!teamStatus) return;
    teamStatus.textContent = '';
    teamStatus.classList.add('is-hidden');
    teamStatus.classList.remove('is-error');
  }

  function setError(el, message) {
    if (!el) return;
    if (!message) {
      el.textContent = '';
      el.classList.add('is-hidden');
      return;
    }
    el.textContent = message;
    el.classList.remove('is-hidden');
  }

  function extractErrorMessage(payload, fallback) {
    if (payload && typeof payload === 'object') {
      if (payload.error && typeof payload.error === 'object' && typeof payload.error.message === 'string') {
        return payload.error.message;
      }
      if (typeof payload.error === 'string' && payload.error.trim()) {
        return payload.error.trim();
      }
      if (typeof payload.message === 'string' && payload.message.trim()) {
        return payload.message.trim();
      }
    }
    return fallback;
  }

  function formatRoleLabel(role) {
    if (!role) return 'Unknown';
    return role.charAt(0).toUpperCase() + role.slice(1);
  }

  function syncDeactivatedDisclosure() {
    if (!deactivatedToggle || !deactivatedList) return;
    deactivatedToggle.setAttribute('aria-expanded', deactivatedExpanded ? 'true' : 'false');
    deactivatedToggle.textContent =
      (deactivatedExpanded ? 'Hide deactivated (' : 'Show deactivated (') +
      lastDeactivatedCount +
      ')';
    deactivatedList.hidden = !deactivatedExpanded;
  }

  async function toggleUserActive(user, btn) {
    clearBanner();
    btn.disabled = true;
    const nextActive = !user.active;

    try {
      const res = await window.fetch('/api/users/' + encodeURIComponent(user.id), {
        method: 'PATCH',
        credentials: 'same-origin',
        headers: {
          'Content-Type': 'application/json',
          Accept: 'application/json',
          'X-CSRF-Token': csrfToken,
        },
        body: JSON.stringify({ active: nextActive }),
      });

      let payload = null;
      try {
        payload = await res.json();
      } catch (_) {
        // Ignore non-JSON body.
      }

      if (!res.ok) {
        const msg = extractErrorMessage(payload, 'Unable to update account status.');
        showBanner(msg, true);
        showToast(msg, 'error');
        btn.disabled = false;
        return;
      }

      showToast(
        nextActive
          ? user.display_name + ' restored.'
          : user.display_name + ' deactivated.',
        'success'
      );
      await loadUsers();
    } catch (err) {
      const msg = formatNetworkError(err, 'Network error while updating account status.');
      showBanner(msg, true);
      showToast(msg, 'error');
      btn.disabled = false;
    }
  }

  function renderDeactivated(deactivatedUsers) {
    if (!deactivatedSection || !deactivatedToggle || !deactivatedList) {
      return;
    }

    lastDeactivatedCount = deactivatedUsers.length;
    deactivatedList.textContent = '';

    if (deactivatedUsers.length === 0) {
      deactivatedExpanded = false;
      deactivatedSection.classList.add('is-hidden');
      deactivatedToggle.setAttribute('aria-expanded', 'false');
      deactivatedToggle.textContent = '';
      deactivatedList.hidden = true;
      return;
    }

    deactivatedSection.classList.remove('is-hidden');
    syncDeactivatedDisclosure();

    deactivatedUsers.forEach((user) => {
      const row = document.createElement('div');
      row.className = 'team-deactivated-row';
      row.dataset.userId = String(user.id);

      const meta = document.createElement('div');
      meta.className = 'team-deactivated-meta';

      const nameStrong = document.createElement('strong');
      nameStrong.textContent = user.display_name || user.username;
      meta.appendChild(nameStrong);

      const usernameSpan = document.createElement('span');
      usernameSpan.className = 'reference';
      usernameSpan.textContent = '@' + (user.username || '');
      meta.appendChild(usernameSpan);

      const roleBadge = document.createElement('span');
      roleBadge.className = 'user-role-badge';
      roleBadge.dataset.role = user.role || 'viewer';
      roleBadge.textContent = formatRoleLabel(user.role);
      meta.appendChild(roleBadge);

      const restoreBtn = document.createElement('button');
      restoreBtn.type = 'button';
      restoreBtn.className = 'button-secondary action-btn';
      restoreBtn.textContent = 'Restore';
      restoreBtn.addEventListener('click', () => toggleUserActive(user, restoreBtn));

      row.appendChild(meta);
      row.appendChild(restoreBtn);
      deactivatedList.appendChild(row);
    });
  }

  function renderUsers(users) {
    tbody.textContent = '';

    const activeUsers = users.filter((u) => u && u.active !== false);
    const deactivatedUsers = users.filter((u) => u && u.active === false);

    if (teamCount) {
      const count = activeUsers.length;
      teamCount.textContent = count === 1 ? '1 active member' : count + ' active members';
    }

    if (!activeUsers.length) {
      const emptyRow = document.createElement('tr');
      const emptyCell = document.createElement('td');
      emptyCell.colSpan = colCount;
      emptyCell.className = 'empty-cell';
      emptyCell.textContent = 'No active team members found.';
      emptyRow.appendChild(emptyCell);
      tbody.appendChild(emptyRow);
    } else {
      activeUsers.forEach((user) => {
        const isSelf =
          currentUsername !== '' &&
          String(user.username || '').trim().toLowerCase() === currentUsername;

        const tr = document.createElement('tr');
        tr.dataset.userId = String(user.id);

        // Name cell
        const nameTd = document.createElement('td');
        const nameStrong = document.createElement('strong');
        nameStrong.textContent = user.display_name || user.username;
        nameTd.appendChild(nameStrong);
        if (isSelf) {
          const youTag = document.createElement('span');
          youTag.className = 'note';
          youTag.textContent = ' (you)';
          nameTd.appendChild(youTag);
        }
        tr.appendChild(nameTd);

        // Username cell
        const usernameTd = document.createElement('td');
        usernameTd.className = 'reference';
        usernameTd.textContent = user.username || '';
        tr.appendChild(usernameTd);

        // Role cell
        const roleTd = document.createElement('td');
        const roleBadge = document.createElement('span');
        roleBadge.className = 'user-role-badge';
        roleBadge.dataset.role = user.role || 'viewer';
        roleBadge.textContent = formatRoleLabel(user.role);
        roleTd.appendChild(roleBadge);
        tr.appendChild(roleTd);

        if (isAdmin) {
          // Actions cell
          const actionsTd = document.createElement('td');
          actionsTd.className = 'cell-actions';

          if (isSelf) {
            const dash = document.createElement('span');
            dash.className = 'muted-hint';
            dash.textContent = '—';
            actionsTd.appendChild(dash);
          } else {
            const deactivateBtn = document.createElement('button');
            deactivateBtn.type = 'button';
            deactivateBtn.className = 'button-secondary action-btn';
            deactivateBtn.textContent = 'Deactivate';
            deactivateBtn.addEventListener('click', () => toggleUserActive(user, deactivateBtn));
            actionsTd.appendChild(deactivateBtn);
          }

          tr.appendChild(actionsTd);
        }

        tbody.appendChild(tr);
      });
    }

    if (isAdmin) {
      renderDeactivated(deactivatedUsers);
    }
  }

  async function loadUsers() {
    try {
      const res = await window.fetch('/api/users', {
        method: 'GET',
        credentials: 'same-origin',
        headers: {
          Accept: 'application/json',
        },
      });

      let payload = null;
      try {
        payload = await res.json();
      } catch (_) {
        // Ignore non-JSON body.
      }

      if (!res.ok) {
        const msg = extractErrorMessage(payload, 'Unable to load team directory.');
        showBanner(msg, true);
        tbody.textContent = '';
        const errRow = document.createElement('tr');
        const errCell = document.createElement('td');
        errCell.colSpan = colCount;
        errCell.className = 'empty-cell';
        errCell.textContent = msg;
        errRow.appendChild(errCell);
        tbody.appendChild(errRow);
        if (isAdmin) {
          renderDeactivated([]);
        }
        return;
      }

      const users = Array.isArray(payload && payload.users) ? payload.users : [];
      renderUsers(users);
    } catch (err) {
      showBanner(
        formatNetworkError(err, 'Unable to reach the server to load team members.'),
        true
      );
    }
  }

  function clearInviteBanner() {
    if (!inviteBanner) return;
    inviteBanner.classList.add('is-hidden');
    if (inviteMsg) inviteMsg.textContent = '';
    if (inviteUrlInput) inviteUrlInput.value = '';
  }

  function showInviteBanner(message, rawUrl) {
    if (!inviteBanner || !inviteUrlInput) return;
    let fullUrl = rawUrl || '';
    if (fullUrl.startsWith('/') && window.location && window.location.origin) {
      fullUrl = window.location.origin + fullUrl;
    }
    if (inviteMsg) {
      inviteMsg.textContent = message;
    }
    inviteUrlInput.value = fullUrl;
    inviteBanner.classList.remove('is-hidden');
  }

  if (inviteCopyBtn && inviteUrlInput) {
    inviteCopyBtn.addEventListener('click', async () => {
      const value = inviteUrlInput.value;
      if (!value) return;
      try {
        if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
          await navigator.clipboard.writeText(value);
        } else {
          inviteUrlInput.focus();
          inviteUrlInput.select();
          document.execCommand('copy');
        }
        showToast('Invite link copied to clipboard.', 'success');
      } catch (_) {
        inviteUrlInput.focus();
        inviteUrlInput.select();
        showToast('Select and copy the invite link above.', 'info');
      }
    });
  }

  function openInviteModal() {
    if (!inviteModal) return;
    setError(createError, '');
    if (!inviteModal.open) {
      inviteModal.showModal();
    }
    if (displayNameInput) {
      displayNameInput.focus();
    }
  }

  function closeInviteModal() {
    if (inviteModal && inviteModal.open) {
      inviteModal.close();
    }
  }

  if (openInviteBtn) {
    openInviteBtn.addEventListener('click', openInviteModal);
  }
  if (closeInviteBtn) {
    closeInviteBtn.addEventListener('click', closeInviteModal);
  }
  if (cancelInviteBtn) {
    cancelInviteBtn.addEventListener('click', closeInviteModal);
  }
  if (inviteModal) {
    inviteModal.addEventListener('click', (event) => {
      if (event.target === inviteModal) {
        closeInviteModal();
      }
    });
  }

  if (deactivatedToggle) {
    deactivatedToggle.addEventListener('click', () => {
      deactivatedExpanded = !deactivatedExpanded;
      syncDeactivatedDisclosure();
    });
  }

  if (createForm) {
    createForm.addEventListener('submit', async (event) => {
      event.preventDefault();
      setError(createError, '');
      clearBanner();

      const displayName = displayNameInput ? displayNameInput.value.trim() : '';
      const username = usernameInput ? usernameInput.value.trim() : '';
      const email = emailInput ? emailInput.value.trim() : '';
      const role = isAdmin && roleSelect ? roleSelect.value : 'contractor';

      if (!displayName) {
        setError(createError, 'Display name is required.');
        return;
      }
      if (!username) {
        setError(createError, 'Username is required.');
        return;
      }
      if (!email) {
        setError(createError, 'Email address is required.');
        return;
      }

      if (createSubmit) {
        createSubmit.disabled = true;
      }

      try {
        const res = await window.fetch('/api/users', {
          method: 'POST',
          credentials: 'same-origin',
          headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
            'X-CSRF-Token': csrfToken,
          },
          body: JSON.stringify({
            display_name: displayName,
            username,
            email,
            role,
          }),
        });

        let payload = null;
        try {
          payload = await res.json();
        } catch (_) {
          // Ignore non-JSON body.
        }

        if (!res.ok) {
          setError(
            createError,
            extractErrorMessage(payload, 'Unable to create team member.')
          );
          if (createSubmit) {
            createSubmit.disabled = false;
          }
          return;
        }

        createForm.reset();
        if (roleSelect) {
          roleSelect.value = 'contractor';
        }
        closeInviteModal();

        if (payload && typeof payload.invite_url === 'string' && payload.invite_url) {
          if (payload.email_sent) {
            showInviteBanner(
              'Invite emailed to ' + email + '. You can also copy the link below:',
              payload.invite_url
            );
            showToast('Invite emailed to ' + email + '.', 'success');
          } else {
            showInviteBanner(
              'Invite link ready for ' + displayName + ' (set SMTP_* in .env to email automatically):',
              payload.invite_url
            );
            showToast('Invite link created for ' + displayName + '.', 'success');
          }
        } else {
          clearInviteBanner();
          showToast('Added ' + displayName + ' to the team.', 'success');
        }
        await loadUsers();
      } catch (err) {
        setError(
          createError,
          formatNetworkError(err, 'Network error while creating team member.')
        );
      } finally {
        if (createSubmit) {
          createSubmit.disabled = false;
        }
      }
    });
  }

  loadUsers();
})();
