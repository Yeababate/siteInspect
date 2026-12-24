(() => {
  'use strict';

  function clamp(value, min, max) {
    return Math.min(Math.max(value, min), max);
  }

  function toPercent(raw) {
    const parsed = Number.parseFloat(raw);
    if (!Number.isFinite(parsed)) {
      return 0;
    }
    const pct = parsed >= 0 && parsed <= 1 ? parsed * 100 : parsed;
    return clamp(pct, 0, 100);
  }

  function positionReportPins() {
    const pins = document.querySelectorAll('.report-pin[data-x][data-y]');
    for (const pin of pins) {
      const xPct = toPercent(pin.dataset.x);
      const yPct = toPercent(pin.dataset.y);
      pin.style.left = xPct + '%';
      pin.style.top = yPct + '%';
    }
  }

  function parseUTCTimestamp(raw) {
    const value = String(raw || '').trim();
    if (!value) {
      return null;
    }

    // Handle "YYYY-MM-DD HH:MM UTC", SQLite "YYYY-MM-DD HH:MM:SS", or ISO/RFC3339 without numeric offset.
    const utcMatch = value.match(
      /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?(?:\s*UTC|Z)?$/i
    );
    if (utcMatch) {
      const year = Number.parseInt(utcMatch[1], 10);
      const month = Number.parseInt(utcMatch[2], 10);
      const day = Number.parseInt(utcMatch[3], 10);
      const hour = Number.parseInt(utcMatch[4], 10);
      const minute = Number.parseInt(utcMatch[5], 10);
      const second = utcMatch[6] ? Number.parseInt(utcMatch[6], 10) : 0;

      const parsed = new Date(Date.UTC(year, month - 1, day, hour, minute, second));
      if (
        Number.isNaN(parsed.getTime()) ||
        parsed.getUTCFullYear() !== year ||
        parsed.getUTCMonth() !== month - 1 ||
        parsed.getUTCDate() !== day ||
        parsed.getUTCHours() !== hour ||
        parsed.getUTCMinutes() !== minute ||
        parsed.getUTCSeconds() !== second
      ) {
        return null;
      }
      return parsed;
    }

    // Handle RFC3339 timestamps with explicit timezone offsets (e.g. +02:00, -05:00).
    if (/[+-]\d{2}:?\d{2}$/.test(value)) {
      const ms = Date.parse(value);
      if (Number.isFinite(ms)) {
        return new Date(ms);
      }
    }

    return null;
  }

  function formatLocalTimes() {
    const timeEls = document.querySelectorAll('.js-local-time[data-utc]');
    if (!timeEls.length || typeof Intl === 'undefined' || typeof Intl.DateTimeFormat !== 'function') {
      return;
    }

    let formatter;
    try {
      formatter = new Intl.DateTimeFormat(undefined, {
        year: 'numeric',
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        timeZoneName: 'short',
      });
    } catch (_) {
      return;
    }

    for (const el of timeEls) {
      const raw = (el.dataset.utc || el.textContent || '').trim();
      if (!raw) continue;
      const parsed = parseUTCTimestamp(raw);
      if (!parsed) continue;
      try {
        el.textContent = formatter.format(parsed);
        el.setAttribute('title', raw);
        el.setAttribute('datetime', parsed.toISOString());
      } catch (_) {
        // Keep original UTC text if formatting fails.
      }
    }
  }

  const printBtn = document.getElementById('report-print-btn');
  if (printBtn) {
    printBtn.addEventListener('click', () => {
      window.print();
    });
  }

  positionReportPins();
  formatLocalTimes();
})();
