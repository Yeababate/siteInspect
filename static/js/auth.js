(() => {
  'use strict';

  function getCSRFToken() {
    const meta = document.querySelector('meta[name="csrf-token"]');
    return meta ? meta.getAttribute('content') || '' : '';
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

  // ---------------------------------------------------------------------------
  // 1. Shared sign-out handler (runs on every authenticated page)
  // ---------------------------------------------------------------------------
  const signoutBtn = document.getElementById('signout-btn');
  if (signoutBtn) {
    signoutBtn.addEventListener('click', async () => {
      signoutBtn.disabled = true;
      try {
        await window.fetch('/api/auth/logout', {
          method: 'POST',
          credentials: 'same-origin',
          headers: {
            'X-CSRF-Token': getCSRFToken(),
            Accept: 'application/json',
          },
        });
      } catch (_) {
        // Redirect to login even if the network request fails.
      } finally {
        if (window.SiteInspect && typeof window.SiteInspect.clearDeviceData === 'function') {
          window.SiteInspect.clearDeviceData();
        }
        window.location.assign('/login');
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 3. Inline error banner helper for login / setup forms
  // ---------------------------------------------------------------------------
  const authError = document.getElementById('auth-error');

  function showAuthError(message) {
    if (!authError) return;
    authError.textContent = message;
    authError.classList.remove('is-hidden');
  }

  function clearAuthError() {
    if (!authError) return;
    authError.textContent = '';
    authError.classList.add('is-hidden');
  }

  // ---------------------------------------------------------------------------
  // 4. Login form (#login-form)
  // ---------------------------------------------------------------------------
  const loginForm = document.getElementById('login-form');
  if (loginForm) {
    const usernameInput = document.getElementById('login-username');
    const passwordInput = document.getElementById('login-password');
    const submitBtn = document.getElementById('login-submit');

    loginForm.addEventListener('submit', async (event) => {
      event.preventDefault();
      clearAuthError();

      const username = usernameInput ? usernameInput.value.trim() : '';
      const password = passwordInput ? passwordInput.value : '';

      if (!username || !password) {
        showAuthError('Please enter both your username and password.');
        return;
      }

      if (submitBtn) {
        submitBtn.disabled = true;
      }

      try {
        const res = await window.fetch('/api/auth/login', {
          method: 'POST',
          credentials: 'same-origin',
          headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
            'X-CSRF-Token': getCSRFToken(),
          },
          body: JSON.stringify({ username, password }),
        });

        let payload = null;
        try {
          payload = await res.json();
        } catch (_) {
          // Response may not be JSON.
        }

        if (!res.ok) {
          showAuthError(
            extractErrorMessage(payload, 'Invalid username or password.')
          );
          if (submitBtn) {
            submitBtn.disabled = false;
          }
          return;
        }

        window.location.assign('/overview');
      } catch (_) {
        showAuthError('Unable to reach the server. Please try again.');
        if (submitBtn) {
          submitBtn.disabled = false;
        }
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 5. First-run setup form (#setup-form)
  // ---------------------------------------------------------------------------
  const setupForm = document.getElementById('setup-form');
  if (setupForm) {
    const displayNameInput = document.getElementById('setup-display-name');
    const usernameInput = document.getElementById('setup-username');
    const emailInput = document.getElementById('setup-email');
    const passwordInput = document.getElementById('setup-password');
    const confirmInput = document.getElementById('setup-password-confirm');
    const submitBtn = document.getElementById('setup-submit');

    setupForm.addEventListener('submit', async (event) => {
      event.preventDefault();
      clearAuthError();

      const displayName = displayNameInput ? displayNameInput.value.trim() : '';
      const username = usernameInput ? usernameInput.value.trim() : '';
      const email = emailInput ? emailInput.value.trim() : '';
      const password = passwordInput ? passwordInput.value : '';
      const confirm = confirmInput ? confirmInput.value : '';

      if (!displayName) {
        showAuthError('Display name is required.');
        return;
      }
      if (!username) {
        showAuthError('Username is required.');
        return;
      }
      if (password.length < 8) {
        showAuthError('Password must be at least 8 characters.');
        return;
      }
      if (password !== confirm) {
        showAuthError('Passwords do not match.');
        return;
      }

      if (submitBtn) {
        submitBtn.disabled = true;
      }

      try {
        const res = await window.fetch('/api/auth/setup', {
          method: 'POST',
          credentials: 'same-origin',
          headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
            'X-CSRF-Token': getCSRFToken(),
          },
          body: JSON.stringify({
            display_name: displayName,
            username,
            email,
            password,
          }),
        });

        let payload = null;
        try {
          payload = await res.json();
        } catch (_) {
          // Response may not be JSON.
        }

        if (!res.ok) {
          showAuthError(
            extractErrorMessage(payload, 'Unable to create Admin account.')
          );
          if (submitBtn) {
            submitBtn.disabled = false;
          }
          return;
        }

        window.location.assign('/overview');
      } catch (_) {
        showAuthError('Unable to reach the server. Please try again.');
        if (submitBtn) {
          submitBtn.disabled = false;
        }
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 5b. Forgot password form (#forgot-form)
  // ---------------------------------------------------------------------------
  const forgotForm = document.getElementById('forgot-form');
  if (forgotForm) {
    const identifierInput = document.getElementById('forgot-identifier');
    const submitBtn = document.getElementById('forgot-submit');
    const authSuccess = document.getElementById('auth-success');

    const clearAuthSuccess = () => {
      if (!authSuccess) return;
      authSuccess.textContent = '';
      authSuccess.classList.add('is-hidden');
    };

    const showAuthSuccess = (message) => {
      if (!authSuccess) return;
      authSuccess.textContent = message;
      authSuccess.classList.remove('is-hidden');
    };

    forgotForm.addEventListener('submit', async (event) => {
      event.preventDefault();
      clearAuthError();
      clearAuthSuccess();

      const identifier = identifierInput ? identifierInput.value.trim() : '';
      if (!identifier) {
        showAuthError('Please enter your email address or username.');
        return;
      }

      if (submitBtn) {
        submitBtn.disabled = true;
      }

      try {
        const res = await window.fetch('/api/auth/forgot-password', {
          method: 'POST',
          credentials: 'same-origin',
          headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
            'X-CSRF-Token': getCSRFToken(),
          },
          body: JSON.stringify({ identifier }),
        });

        let payload = null;
        try {
          payload = await res.json();
        } catch (_) {
          // Response may not be JSON.
        }

        if (!res.ok) {
          showAuthError(
            extractErrorMessage(payload, 'Unable to process password reset request.')
          );
          if (submitBtn) {
            submitBtn.disabled = false;
          }
          return;
        }

        forgotForm.reset();
        showAuthSuccess(
          (payload && typeof payload.message === 'string' && payload.message) ||
            'If an active account with that email exists, a password reset link has been sent.'
        );
      } catch (_) {
        showAuthError('Unable to reach the server. Please try again.');
      } finally {
        if (submitBtn) {
          submitBtn.disabled = false;
        }
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 5c. Reset password (#reset-form) & Accept invite (#invite-form)
  // ---------------------------------------------------------------------------
  function wireTokenPasswordForm(opts) {
    const form = document.getElementById(opts.formId);
    if (!form) return;

    const tokenInput = document.getElementById(opts.tokenId);
    const passwordInput = document.getElementById(opts.passwordId);
    const confirmInput = document.getElementById(opts.confirmId);
    const submitBtn = document.getElementById(opts.submitId);

    form.addEventListener('submit', async (event) => {
      event.preventDefault();
      clearAuthError();

      const token = tokenInput ? tokenInput.value.trim() : '';
      const password = passwordInput ? passwordInput.value : '';
      const confirm = confirmInput ? confirmInput.value : '';

      if (!token) {
        showAuthError(opts.missingTokenMsg);
        return;
      }
      if (password.length < 8) {
        showAuthError('Password must be at least 8 characters.');
        return;
      }
      if (password !== confirm) {
        showAuthError('Passwords do not match.');
        return;
      }

      if (submitBtn) {
        submitBtn.disabled = true;
      }

      try {
        const res = await window.fetch(opts.endpoint, {
          method: 'POST',
          credentials: 'same-origin',
          headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
            'X-CSRF-Token': getCSRFToken(),
          },
          body: JSON.stringify({ token, password }),
        });

        let payload = null;
        try {
          payload = await res.json();
        } catch (_) {
          // Response may not be JSON.
        }

        if (!res.ok) {
          showAuthError(extractErrorMessage(payload, opts.fallbackError));
          if (submitBtn) {
            submitBtn.disabled = false;
          }
          return;
        }

        window.location.assign('/overview');
      } catch (_) {
        showAuthError('Unable to reach the server. Please try again.');
        if (submitBtn) {
          submitBtn.disabled = false;
        }
      }
    });
  }

  wireTokenPasswordForm({
    formId: 'reset-form',
    tokenId: 'reset-token',
    passwordId: 'reset-password',
    confirmId: 'reset-password-confirm',
    submitId: 'reset-submit',
    endpoint: '/api/auth/reset-password',
    missingTokenMsg: 'This password reset link is missing or invalid.',
    fallbackError: 'Unable to reset password.',
  });

  wireTokenPasswordForm({
    formId: 'invite-form',
    tokenId: 'invite-token',
    passwordId: 'invite-password',
    confirmId: 'invite-password-confirm',
    submitId: 'invite-submit',
    endpoint: '/api/auth/accept-invite',
    missingTokenMsg: 'This invite link is missing or invalid.',
    fallbackError: 'Unable to accept invite.',
  });

  // ---------------------------------------------------------------------------
  // 6. Shared Project Switcher & New Project Dialog (#project-switcher)
  // ---------------------------------------------------------------------------
  function showToastMessage(message, isError) {
    if (window.SiteInspect && typeof window.SiteInspect.showToast === 'function') {
      window.SiteInspect.showToast(message, isError ? 'error' : 'success');
      return;
    }
    const region = document.getElementById('toast-region');
    if (!region) return;
    const toast = document.createElement('div');
    toast.className = isError ? 'toast toast-error' : 'toast';
    toast.setAttribute('role', isError ? 'alert' : 'status');
    toast.textContent = message;
    region.appendChild(toast);
    window.setTimeout(() => {
      toast.remove();
    }, 4000);
  }

  function ensureNewProjectDialog() {
    let dialog = document.getElementById('new-project-dialog');
    if (dialog) {
      return dialog;
    }

    dialog = document.createElement('dialog');
    dialog.id = 'new-project-dialog';
    dialog.className = 'modal modal-compact';
    dialog.setAttribute('aria-labelledby', 'new-project-title');

    const card = document.createElement('div');
    card.className = 'modal-card';

    const header = document.createElement('div');
    header.className = 'modal-header';

    const title = document.createElement('h2');
    title.id = 'new-project-title';
    title.textContent = 'New project';

    const closeBtn = document.createElement('button');
    closeBtn.id = 'new-project-close';
    closeBtn.className = 'icon-button';
    closeBtn.type = 'button';
    closeBtn.setAttribute('aria-label', 'Close new project dialog');
    closeBtn.textContent = '×';

    header.appendChild(title);
    header.appendChild(closeBtn);

    const copy = document.createElement('p');
    copy.className = 'modal-copy';
    copy.textContent = 'Create a dedicated workspace for a site, building, or inspection phase.';

    const errEl = document.createElement('p');
    errEl.id = 'new-project-error';
    errEl.className = 'form-error is-hidden';
    errEl.setAttribute('role', 'alert');

    const form = document.createElement('form');
    form.id = 'new-project-form';
    form.className = 'modal-form';
    form.noValidate = true;

    const nameField = document.createElement('div');
    nameField.className = 'field';
    const nameLabel = document.createElement('label');
    nameLabel.setAttribute('for', 'new-project-name');
    nameLabel.textContent = 'Project name';
    const nameInput = document.createElement('input');
    nameInput.id = 'new-project-name';
    nameInput.name = 'name';
    nameInput.type = 'text';
    nameInput.maxLength = 120;
    nameInput.placeholder = 'e.g. Tower B — West Wing';
    nameInput.required = true;
    nameField.appendChild(nameLabel);
    nameField.appendChild(nameInput);

    const codeField = document.createElement('div');
    codeField.className = 'field';
    const codeLabel = document.createElement('label');
    codeLabel.setAttribute('for', 'new-project-code');
    codeLabel.appendChild(document.createTextNode('Project code '));
    const codeOpt = document.createElement('span');
    codeOpt.className = 'label-optional';
    codeOpt.textContent = '(optional)';
    codeLabel.appendChild(codeOpt);
    const codeInput = document.createElement('input');
    codeInput.id = 'new-project-code';
    codeInput.name = 'code';
    codeInput.type = 'text';
    codeInput.maxLength = 40;
    codeInput.placeholder = 'e.g. TWR-B';
    codeField.appendChild(codeLabel);
    codeField.appendChild(codeInput);

    const locField = document.createElement('div');
    locField.className = 'field';
    const locLabel = document.createElement('label');
    locLabel.setAttribute('for', 'new-project-location');
    locLabel.appendChild(document.createTextNode('Location / Address '));
    const locOpt = document.createElement('span');
    locOpt.className = 'label-optional';
    locOpt.textContent = '(optional)';
    locLabel.appendChild(locOpt);
    const locInput = document.createElement('input');
    locInput.id = 'new-project-location';
    locInput.name = 'location';
    locInput.type = 'text';
    locInput.maxLength = 160;
    locInput.placeholder = 'e.g. 120 Harbor Blvd';
    locField.appendChild(locLabel);
    locField.appendChild(locInput);

    const footer = document.createElement('div');
    footer.className = 'modal-footer';

    const cancelBtn = document.createElement('button');
    cancelBtn.id = 'new-project-cancel';
    cancelBtn.className = 'button-secondary';
    cancelBtn.type = 'button';
    cancelBtn.textContent = 'Cancel';

    const submitBtn = document.createElement('button');
    submitBtn.id = 'new-project-submit';
    submitBtn.className = 'button';
    submitBtn.type = 'submit';
    submitBtn.textContent = 'Create project';

    footer.appendChild(cancelBtn);
    footer.appendChild(submitBtn);

    form.appendChild(nameField);
    form.appendChild(codeField);
    form.appendChild(locField);
    form.appendChild(footer);

    card.appendChild(header);
    card.appendChild(copy);
    card.appendChild(errEl);
    card.appendChild(form);
    dialog.appendChild(card);

    document.body.appendChild(dialog);
    return dialog;
  }

  function wireNewProjectDialog(dialog, onCancel) {
    if (!dialog || dialog.dataset.wired === 'true') {
      return;
    }
    dialog.dataset.wired = 'true';

    const form = dialog.querySelector('#new-project-form') || dialog.querySelector('form');
    const errEl = dialog.querySelector('#new-project-error');
    const closeBtn = dialog.querySelector('#new-project-close');
    const cancelBtn = dialog.querySelector('#new-project-cancel');
    const submitBtn = dialog.querySelector('#new-project-submit');
    const nameInput = dialog.querySelector('#new-project-name') || (form ? form.elements.namedItem('name') : null);
    const codeInput = dialog.querySelector('#new-project-code') || (form ? form.elements.namedItem('code') : null);
    const locInput = dialog.querySelector('#new-project-location') || (form ? form.elements.namedItem('location') : null);

    let created = false;

    const showErr = (msg) => {
      if (!errEl) return;
      errEl.textContent = msg;
      errEl.classList.remove('is-hidden');
    };

    const clearErr = () => {
      if (!errEl) return;
      errEl.textContent = '';
      errEl.classList.add('is-hidden');
    };

    const closeDialog = () => {
      if (dialog.open) {
        dialog.close();
      }
    };

    if (closeBtn) {
      closeBtn.addEventListener('click', closeDialog);
    }
    if (cancelBtn) {
      cancelBtn.addEventListener('click', closeDialog);
    }
    dialog.addEventListener('click', (event) => {
      if (event.target === dialog) {
        closeDialog();
      }
    });
    dialog.addEventListener('close', () => {
      clearErr();
      if (!created && typeof onCancel === 'function') {
        onCancel();
      }
    });

    if (form) {
      form.addEventListener('submit', async (event) => {
        event.preventDefault();
        clearErr();

        const name = nameInput ? String(nameInput.value || '').trim() : '';
        const code = codeInput ? String(codeInput.value || '').trim() : '';
        const location = locInput ? String(locInput.value || '').trim() : '';

        if (!name) {
          showErr('Project name is required.');
          if (nameInput) nameInput.focus();
          return;
        }

        if (submitBtn) {
          submitBtn.disabled = true;
        }

        try {
          const res = await window.fetch('/api/projects', {
            method: 'POST',
            credentials: 'same-origin',
            headers: {
              'Content-Type': 'application/json',
              Accept: 'application/json',
              'X-CSRF-Token': getCSRFToken(),
            },
            body: JSON.stringify({ name, code, location }),
          });

          let payload = null;
          try {
            payload = await res.json();
          } catch (_) {
            // Response may not be JSON.
          }

          if (!res.ok) {
            showErr(extractErrorMessage(payload, 'Unable to create project.'));
            if (submitBtn) {
              submitBtn.disabled = false;
            }
            return;
          }

          created = true;
          window.location.reload();
        } catch (_) {
          showErr('Unable to reach the server. Please try again.');
          if (submitBtn) {
            submitBtn.disabled = false;
          }
        }
      });
    }
  }

  const projectSwitcher = document.getElementById('project-switcher');
  if (projectSwitcher) {
    let previousProjectValue = projectSwitcher.value;

    const existingDialog = document.getElementById('new-project-dialog');
    if (existingDialog) {
      wireNewProjectDialog(existingDialog, () => {
        projectSwitcher.value = previousProjectValue;
      });
    }

    projectSwitcher.addEventListener('change', async () => {
      const selected = projectSwitcher.value;

      if (selected === '__new__') {
        const dialog = ensureNewProjectDialog();
        wireNewProjectDialog(dialog, () => {
          projectSwitcher.value = previousProjectValue;
        });
        const form = dialog.querySelector('#new-project-form') || dialog.querySelector('form');
        if (form) {
          form.reset();
        }
        const errEl = dialog.querySelector('#new-project-error');
        if (errEl) {
          errEl.textContent = '';
          errEl.classList.add('is-hidden');
        }
        const submitBtn = dialog.querySelector('#new-project-submit');
        if (submitBtn) {
          submitBtn.disabled = false;
        }
        if (typeof dialog.showModal === 'function') {
          dialog.showModal();
        } else {
          dialog.setAttribute('open', 'open');
        }
        const nameInput = dialog.querySelector('#new-project-name');
        if (nameInput) {
          nameInput.focus();
        }
        return;
      }

      const projectId = Number.parseInt(selected, 10);
      if (!Number.isFinite(projectId) || projectId <= 0) {
        projectSwitcher.value = previousProjectValue;
        return;
      }

      projectSwitcher.disabled = true;
      try {
        const res = await window.fetch('/api/projects/select', {
          method: 'POST',
          credentials: 'same-origin',
          headers: {
            'Content-Type': 'application/json',
            Accept: 'application/json',
            'X-CSRF-Token': getCSRFToken(),
          },
          body: JSON.stringify({ project_id: projectId }),
        });

        if (!res.ok) {
          let payload = null;
          try {
            payload = await res.json();
          } catch (_) {
            // Non-JSON error response.
          }
          showToastMessage(
            extractErrorMessage(payload, 'Unable to switch project.'),
            true
          );
          projectSwitcher.value = previousProjectValue;
          projectSwitcher.disabled = false;
          return;
        }

        previousProjectValue = selected;
        window.location.reload();
      } catch (_) {
        showToastMessage('Unable to reach the server. Please try again.', true);
        projectSwitcher.value = previousProjectValue;
        projectSwitcher.disabled = false;
      }
    });
  }

  // ---------------------------------------------------------------------------
  // 7. Workspace Sidebar Toggle & Collapse (#app-sidebar)
  // ---------------------------------------------------------------------------
  function initSidebar() {
    const sidebar = document.getElementById('app-sidebar');
    if (!sidebar) {
      return;
    }

    const toggleBtn = document.getElementById('sidebar-toggle-btn');
    const closeBtn = document.getElementById('sidebar-close-btn');
    const backdrop = document.getElementById('sidebar-backdrop');
    const mobileQuery = window.matchMedia('(max-width: 960px)');
    const STORAGE_KEY = 'siteinspect.sidebarCollapsed';

    function syncAria() {
      if (!toggleBtn) return;
      const expanded = mobileQuery.matches
        ? document.body.classList.contains('is-sidebar-open')
        : !document.body.classList.contains('is-sidebar-collapsed');
      toggleBtn.setAttribute('aria-expanded', expanded ? 'true' : 'false');
    }

    function closeMobileDrawer(restoreFocus) {
      document.body.classList.remove('is-sidebar-open');
      if (backdrop) {
        backdrop.hidden = true;
      }
      syncAria();
      if (restoreFocus && toggleBtn) {
        toggleBtn.focus();
      }
    }

    if (!mobileQuery.matches) {
      try {
        if (window.localStorage.getItem(STORAGE_KEY) === '1') {
          document.body.classList.add('is-sidebar-collapsed');
        }
      } catch (_) {
        // Ignore storage errors in restricted environments.
      }
    }
    syncAria();

    if (toggleBtn) {
      toggleBtn.addEventListener('click', () => {
        if (mobileQuery.matches) {
          const open = document.body.classList.toggle('is-sidebar-open');
          if (backdrop) {
            backdrop.hidden = !open;
          }
        } else {
          const collapsed = document.body.classList.toggle('is-sidebar-collapsed');
          try {
            window.localStorage.setItem(STORAGE_KEY, collapsed ? '1' : '0');
          } catch (_) {
            // Ignore storage errors in restricted environments.
          }
        }
        syncAria();
      });
    }

    if (closeBtn) {
      closeBtn.addEventListener('click', () => closeMobileDrawer(false));
    }

    if (backdrop) {
      backdrop.addEventListener('click', () => closeMobileDrawer(false));
    }

    document.addEventListener('keydown', (event) => {
      if (event.key === 'Escape' && document.body.classList.contains('is-sidebar-open')) {
        closeMobileDrawer(true);
      }
    });

    const handleBreakpointChange = (event) => {
      if (!event.matches) {
        document.body.classList.remove('is-sidebar-open');
        if (backdrop) {
          backdrop.hidden = true;
        }
        try {
          if (window.localStorage.getItem(STORAGE_KEY) === '1') {
            document.body.classList.add('is-sidebar-collapsed');
          }
        } catch (_) {
          // Ignore storage errors.
        }
      }
      syncAria();
    };

    if (typeof mobileQuery.addEventListener === 'function') {
      mobileQuery.addEventListener('change', handleBreakpointChange);
    } else if (typeof mobileQuery.addListener === 'function') {
      mobileQuery.addListener(handleBreakpointChange);
    }
  }

  // ---------------------------------------------------------------------------
  // 8. Password Reveal Toggles & Self-Service Change Password Dialog
  // ---------------------------------------------------------------------------
  const SVG_NS = 'http://www.w3.org/2000/svg';

  function createSvgEl(tag, attrs) {
    const el = document.createElementNS(SVG_NS, tag);
    Object.keys(attrs).forEach((key) => {
      el.setAttribute(key, attrs[key]);
    });
    return el;
  }

  function createPasswordToggleButton() {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.className = 'password-toggle-btn';
    btn.setAttribute('aria-label', 'Show password');
    btn.setAttribute('aria-pressed', 'false');

    const baseSvgAttrs = {
      viewBox: '0 0 24 24',
      width: '16',
      height: '16',
      fill: 'none',
      stroke: 'currentColor',
      'stroke-width': '1.75',
      'stroke-linecap': 'round',
      'stroke-linejoin': 'round',
      'aria-hidden': 'true',
    };

    const eyeSvg = createSvgEl('svg', Object.assign({ class: 'icon-eye' }, baseSvgAttrs));
    eyeSvg.appendChild(createSvgEl('path', { d: 'M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z' }));
    eyeSvg.appendChild(createSvgEl('circle', { cx: '12', cy: '12', r: '3' }));

    const eyeOffSvg = createSvgEl('svg', Object.assign({ class: 'icon-eye-off' }, baseSvgAttrs));
    eyeOffSvg.appendChild(
      createSvgEl('path', { d: 'M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94' })
    );
    eyeOffSvg.appendChild(
      createSvgEl('path', { d: 'M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19' })
    );
    eyeOffSvg.appendChild(createSvgEl('line', { x1: '1', y1: '1', x2: '23', y2: '23' }));

    btn.appendChild(eyeSvg);
    btn.appendChild(eyeOffSvg);
    return btn;
  }

  function wirePasswordToggles(root) {
    if (!root || typeof root.querySelectorAll !== 'function') {
      return;
    }
    const buttons = root.querySelectorAll('.password-toggle-btn');
    buttons.forEach((btn) => {
      if (btn.dataset.pwWired === '1') {
        return;
      }
      btn.dataset.pwWired = '1';
      btn.addEventListener('click', () => {
        const wrapper = btn.closest('.password-field');
        const input = wrapper ? wrapper.querySelector('input') : null;
        if (!input) {
          return;
        }
        const reveal = input.type === 'password';
        input.type = reveal ? 'text' : 'password';
        btn.setAttribute('aria-pressed', reveal ? 'true' : 'false');
        btn.setAttribute('aria-label', reveal ? 'Hide password' : 'Show password');
        input.focus();
      });
    });
  }

  function resetPasswordToggles(root) {
    if (!root || typeof root.querySelectorAll !== 'function') {
      return;
    }
    root.querySelectorAll('.password-field input').forEach((input) => {
      input.type = 'password';
    });
    root.querySelectorAll('.password-toggle-btn').forEach((btn) => {
      btn.setAttribute('aria-pressed', 'false');
      btn.setAttribute('aria-label', 'Show password');
    });
  }

  function ensureChangePasswordDialog() {
    let dialog = document.getElementById('change-password-dialog');
    if (dialog) {
      return dialog;
    }

    dialog = document.createElement('dialog');
    dialog.id = 'change-password-dialog';
    dialog.className = 'modal modal-compact';
    dialog.setAttribute('aria-labelledby', 'change-pw-title');

    const card = document.createElement('div');
    card.className = 'modal-card';

    const header = document.createElement('div');
    header.className = 'modal-header';

    const title = document.createElement('h2');
    title.id = 'change-pw-title';
    title.textContent = 'Change password';

    const closeBtn = document.createElement('button');
    closeBtn.id = 'change-pw-close';
    closeBtn.className = 'icon-button';
    closeBtn.type = 'button';
    closeBtn.setAttribute('aria-label', 'Close change password dialog');
    closeBtn.textContent = '×';

    header.appendChild(title);
    header.appendChild(closeBtn);

    const copy = document.createElement('p');
    copy.className = 'modal-copy';
    copy.textContent = 'Update your account password. Must be at least 8 characters.';

    const errEl = document.createElement('p');
    errEl.id = 'change-pw-error';
    errEl.className = 'form-error is-hidden';
    errEl.setAttribute('role', 'alert');

    const form = document.createElement('form');
    form.id = 'change-pw-form';
    form.className = 'modal-form';
    form.noValidate = true;

    function createPasswordField(id, name, labelText, autocompleteValue, minLength) {
      const field = document.createElement('div');
      field.className = 'field';
      const label = document.createElement('label');
      label.setAttribute('for', id);
      label.textContent = labelText;
      const pwWrap = document.createElement('div');
      pwWrap.className = 'password-field';
      const input = document.createElement('input');
      input.id = id;
      input.name = name;
      input.type = 'password';
      input.autocomplete = autocompleteValue;
      input.required = true;
      if (minLength) {
        input.minLength = minLength;
      }
      pwWrap.appendChild(input);
      pwWrap.appendChild(createPasswordToggleButton());
      field.appendChild(label);
      field.appendChild(pwWrap);
      return field;
    }

    form.appendChild(
      createPasswordField('change-pw-current', 'current_password', 'Current password', 'current-password', 0)
    );
    form.appendChild(
      createPasswordField('change-pw-new', 'new_password', 'New password', 'new-password', 8)
    );
    form.appendChild(
      createPasswordField('change-pw-confirm', 'confirm_password', 'Confirm new password', 'new-password', 8)
    );

    const footer = document.createElement('div');
    footer.className = 'modal-footer';

    const cancelBtn = document.createElement('button');
    cancelBtn.id = 'change-pw-cancel';
    cancelBtn.className = 'button-secondary';
    cancelBtn.type = 'button';
    cancelBtn.textContent = 'Cancel';

    const submitBtn = document.createElement('button');
    submitBtn.id = 'change-pw-submit';
    submitBtn.className = 'button';
    submitBtn.type = 'submit';
    submitBtn.textContent = 'Update password';

    footer.appendChild(cancelBtn);
    footer.appendChild(submitBtn);
    form.appendChild(footer);

    card.appendChild(header);
    card.appendChild(copy);
    card.appendChild(errEl);
    card.appendChild(form);
    dialog.appendChild(card);

    document.body.appendChild(dialog);
    wirePasswordToggles(dialog);
    return dialog;
  }

  function wireChangePasswordDialog(dialog) {
    if (!dialog || dialog.dataset.wired === 'true') {
      return;
    }
    dialog.dataset.wired = 'true';

    const form = dialog.querySelector('#change-pw-form');
    const errEl = dialog.querySelector('#change-pw-error');
    const closeBtn = dialog.querySelector('#change-pw-close');
    const cancelBtn = dialog.querySelector('#change-pw-cancel');
    const submitBtn = dialog.querySelector('#change-pw-submit');
    const currentInput = dialog.querySelector('#change-pw-current');
    const newInput = dialog.querySelector('#change-pw-new');
    const confirmInput = dialog.querySelector('#change-pw-confirm');

    const showErr = (msg) => {
      if (!errEl) return;
      errEl.textContent = msg;
      errEl.classList.remove('is-hidden');
    };

    const clearErr = () => {
      if (!errEl) return;
      errEl.textContent = '';
      errEl.classList.add('is-hidden');
    };

    const closeDialog = () => {
      if (typeof dialog.close === 'function' && dialog.open) {
        dialog.close();
      } else {
        dialog.removeAttribute('open');
      }
    };

    if (closeBtn) {
      closeBtn.addEventListener('click', closeDialog);
    }
    if (cancelBtn) {
      cancelBtn.addEventListener('click', closeDialog);
    }
    dialog.addEventListener('click', (event) => {
      if (event.target === dialog) {
        closeDialog();
      }
    });
    dialog.addEventListener('close', () => {
      clearErr();
      if (form) {
        form.reset();
      }
      resetPasswordToggles(dialog);
      if (submitBtn) {
        submitBtn.disabled = false;
      }
    });

    if (form) {
      form.addEventListener('submit', async (event) => {
        event.preventDefault();
        clearErr();

        const currentPassword = currentInput ? currentInput.value : '';
        const newPassword = newInput ? newInput.value : '';
        const confirmPassword = confirmInput ? confirmInput.value : '';

        if (!currentPassword) {
          showErr('Current password is required.');
          if (currentInput) currentInput.focus();
          return;
        }
        if (newPassword.length < 8) {
          showErr('New password must be at least 8 characters.');
          if (newInput) newInput.focus();
          return;
        }
        if (newPassword !== confirmPassword) {
          showErr('New passwords do not match.');
          if (confirmInput) confirmInput.focus();
          return;
        }

        if (submitBtn) {
          submitBtn.disabled = true;
        }

        try {
          const res = await window.fetch('/api/auth/password', {
            method: 'POST',
            credentials: 'same-origin',
            headers: {
              'Content-Type': 'application/json',
              Accept: 'application/json',
              'X-CSRF-Token': getCSRFToken(),
            },
            body: JSON.stringify({
              current_password: currentPassword,
              new_password: newPassword,
            }),
          });

          if (!res.ok) {
            let payload = null;
            try {
              payload = await res.json();
            } catch (_) {
              // Response may not be JSON.
            }
            showErr(extractErrorMessage(payload, 'Unable to update password.'));
            if (submitBtn) {
              submitBtn.disabled = false;
            }
            return;
          }

          form.reset();
          closeDialog();
          showToastMessage('Password updated.', false);
        } catch (_) {
          showErr('Unable to reach the server. Please try again.');
          if (submitBtn) {
            submitBtn.disabled = false;
          }
        }
      });
    }
  }

  function initChangePassword() {
    const triggerBtn = document.getElementById('change-password-btn');
    if (!triggerBtn) {
      return;
    }

    triggerBtn.addEventListener('click', () => {
      const dialog = ensureChangePasswordDialog();
      wireChangePasswordDialog(dialog);

      const form = dialog.querySelector('#change-pw-form');
      if (form) {
        form.reset();
      }
      resetPasswordToggles(dialog);
      const errEl = dialog.querySelector('#change-pw-error');
      if (errEl) {
        errEl.textContent = '';
        errEl.classList.add('is-hidden');
      }
      const submitBtn = dialog.querySelector('#change-pw-submit');
      if (submitBtn) {
        submitBtn.disabled = false;
      }

      if (typeof dialog.showModal === 'function') {
        dialog.showModal();
      } else {
        dialog.setAttribute('open', 'open');
      }

      const currentInput = dialog.querySelector('#change-pw-current');
      if (currentInput) {
        currentInput.focus();
      }
    });
  }

  function initSharedShell() {
    wirePasswordToggles(document);
    initSidebar();
    initChangePassword();
    if (window.SiteInspect && typeof window.SiteInspect.initNetworkBanner === 'function') {
      window.SiteInspect.initNetworkBanner();
    }
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', initSharedShell);
  } else {
    initSharedShell();
  }

  if ('serviceWorker' in navigator) {
    window.addEventListener('load', () => {
      navigator.serviceWorker.register('/sw.js').then((reg) => {
        if (window.SiteInspect) {
          window.SiteInspect.swStatus = { state: 'registered', scope: reg.scope };
        }
      }).catch((err) => {
        console.warn('SiteInspect service worker registration failed:', err);
        if (window.SiteInspect) {
          window.SiteInspect.swStatus = {
            state: 'failed',
            error: String((err && err.message) || err),
          };
        }
      });
    });
  }
})();
