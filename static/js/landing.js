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

  function initHeroCoordinates() {
    if (window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      return;
    }
    const hero = document.querySelector('.sa-hero-video-holder');
    const coordX = hero ? hero.querySelector('[data-coord-x]') : null;
    const coordY = hero ? hero.querySelector('[data-coord-y]') : null;
    if (!hero || !coordX || !coordY) {
      return;
    }
    const baseX = parseFloat(coordX.textContent) || 51.8652;
    const baseY = parseFloat(coordY.textContent) || 0.3915;
    hero.addEventListener('pointermove', (event) => {
      const rect = hero.getBoundingClientRect();
      if (!rect.width || !rect.height) {
        return;
      }
      const nx = (event.clientX - rect.left) / rect.width - 0.5;
      const ny = (event.clientY - rect.top) / rect.height - 0.5;
      coordX.textContent = (baseX + nx * 0.008).toFixed(4);
      coordY.textContent = (baseY + ny * 0.008).toFixed(4);
    });
  }

  function init() {
    initTabShowcases();
    initMobileNav();
    initHeroCoordinates();
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})();
