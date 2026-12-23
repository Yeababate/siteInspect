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

  const printBtn = document.getElementById('report-print-btn');
  if (printBtn) {
    printBtn.addEventListener('click', () => {
      window.print();
    });
  }

  positionReportPins();
})();
