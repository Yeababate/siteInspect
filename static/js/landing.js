(() => {
  'use strict';

  function initTabShowcases() {
    const groups = document.querySelectorAll('[data-sa-tabs]');
    groups.forEach((group) => {
      const triggers = Array.from(group.querySelectorAll('[data-tab-trigger]'));
      const panels = Array.from(group.querySelectorAll('[data-tab-panel]'));
      if (triggers.length === 0 || panels.length === 0) {
        return;
      }

      function activateTab(targetId) {
        triggers.forEach((trigger) => {
          const active = trigger.getAttribute('data-tab-trigger') === targetId;
          trigger.classList.toggle('is-active', active);
          trigger.setAttribute('aria-selected', active ? 'true' : 'false');
        });
        panels.forEach((panel) => {
          const active = panel.getAttribute('data-tab-panel') === targetId;
          panel.classList.toggle('is-active', active);
          panel.hidden = !active;
        });
      }

      triggers.forEach((trigger, index) => {
        trigger.addEventListener('click', () => {
          const targetId = trigger.getAttribute('data-tab-trigger');
          if (targetId !== null) {
            activateTab(targetId);
          }
        });

        trigger.addEventListener('keydown', (event) => {
          let nextIndex = -1;
          if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
            nextIndex = (index + 1) % triggers.length;
          } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
            nextIndex = (index - 1 + triggers.length) % triggers.length;
          } else if (event.key === 'Home') {
            nextIndex = 0;
          } else if (event.key === 'End') {
            nextIndex = triggers.length - 1;
          }
          if (nextIndex >= 0) {
            event.preventDefault();
            const nextTrigger = triggers[nextIndex];
            const targetId = nextTrigger.getAttribute('data-tab-trigger');
            if (targetId !== null) {
              activateTab(targetId);
              nextTrigger.focus();
            }
          }
        });
      });
    });
  }

  function initMobileNav() {
    const toggle = document.getElementById('sa-nav-toggle');
    const menu = document.getElementById('sa-nav-menu');
    if (!toggle || !menu) {
      return;
    }

    function setOpen(open, restoreFocus) {
      menu.classList.toggle('is-open', open);
      toggle.classList.toggle('is-open', open);
      toggle.setAttribute('aria-expanded', open ? 'true' : 'false');
      if (!open && restoreFocus) {
        toggle.focus();
      }
    }

    toggle.addEventListener('click', () => {
      const isOpen = menu.classList.contains('is-open');
      setOpen(!isOpen, false);
    });

    menu.querySelectorAll('a').forEach((link) => {
      link.addEventListener('click', () => {
        setOpen(false, false);
      });
    });

    document.addEventListener('keydown', (event) => {
      if (event.key === 'Escape' && menu.classList.contains('is-open')) {
        setOpen(false, true);
      }
    });
  }

  function initHeroVideoMotion() {
    const video = document.querySelector('.sa-hero-video');
    if (!video) {
      return;
    }

    const prefersReducedMotion = Boolean(
      window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches
    );
    const saveData = Boolean(navigator.connection && navigator.connection.saveData);

    if (prefersReducedMotion || saveData) {
      video.pause();
      video.removeAttribute('autoplay');
    }
  }

  function init() {
    initTabShowcases();
    initMobileNav();
    initHeroVideoMotion();
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})();
