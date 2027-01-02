(() => {
  const TOKENS = {
    surface: "#1e1e2e",
    raised: "#2a2b3d",
    line: "#313244",
    fg: "#cdd6f4",
    muted: "#a6adc8",
    subtle: "#7f849c",
    accent: "#bd93f9",
    accentFill: "rgba(189, 147, 249, 0.09)",
    warning: "#f9e2af",
    problem: "#f38ba8",
    success: "#a6e3a1",
    font: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace',
  };

  function formatAxisCAD(value) {
    const neg = value < 0;
    const abs = Math.abs(value);
    const str = abs.toLocaleString("en-CA", {
      minimumFractionDigits: abs >= 1000 || abs === 0 ? 0 : 2,
      maximumFractionDigits: abs >= 1000 ? 0 : 2,
    });
    return (neg ? "-$" : "$") + str;
  }

  function initChart(canvas) {
    if (typeof window.Chart === "undefined" || canvas.dataset.chartInit === "true") return;
    let payload;
    try {
      payload = JSON.parse(canvas.dataset.chart || "{}");
    } catch (_) {
      return;
    }
    if (!Array.isArray(payload.labels) || payload.labels.length === 0) return;
    canvas.dataset.chartInit = "true";

    const lowestIdx = payload.lowestIndex ?? -1;
    const paymentIdx = payload.paymentIndex ?? -1;
    const cushion = typeof payload.cushion === "number" ? payload.cushion : null;

    const overlaysPlugin = {
      id: "voltrOverlays",
      beforeDatasetsDraw(chart) {
        const { ctx, chartArea, scales } = chart;
        if (!chartArea || !scales.y || !scales.x) return;
        const { left, right, top, bottom } = chartArea;

        ctx.save();
        // Zero baseline
        const zeroY = scales.y.getPixelForValue(0);
        if (zeroY >= top && zeroY <= bottom) {
          ctx.beginPath();
          ctx.strokeStyle = TOKENS.subtle;
          ctx.lineWidth = 1;
          ctx.moveTo(left, Math.round(zeroY) + 0.5);
          ctx.lineTo(right, Math.round(zeroY) + 0.5);
          ctx.stroke();
        }

        // Cushion dashed line
        if (cushion !== null) {
          const cushionY = scales.y.getPixelForValue(cushion);
          if (cushionY >= top && cushionY <= bottom) {
            ctx.beginPath();
            ctx.strokeStyle = TOKENS.warning;
            ctx.lineWidth = 1;
            ctx.setLineDash([4, 4]);
            ctx.moveTo(left, Math.round(cushionY) + 0.5);
            ctx.lineTo(right, Math.round(cushionY) + 0.5);
            ctx.stroke();
            ctx.setLineDash([]);
          }
        }

        // Next card payment vertical marker
        if (paymentIdx >= 0 && paymentIdx < payload.labels.length) {
          const payX = scales.x.getPixelForValue(paymentIdx);
          ctx.beginPath();
          ctx.strokeStyle = TOKENS.subtle;
          ctx.lineWidth = 1;
          ctx.setLineDash([3, 3]);
          ctx.moveTo(Math.round(payX) + 0.5, top);
          ctx.lineTo(Math.round(payX) + 0.5, bottom);
          ctx.stroke();
          ctx.setLineDash([]);
        }
        ctx.restore();
      },
      afterDatasetsDraw(chart) {
        const active = chart.tooltip && chart.tooltip.getActiveElements
          ? chart.tooltip.getActiveElements()
          : [];
        if (!active || active.length === 0) return;
        const { ctx, chartArea } = chart;
        const x = active[0].element.x;
        ctx.save();
        ctx.beginPath();
        ctx.strokeStyle = "rgba(205, 214, 244, 0.35)";
        ctx.lineWidth = 1;
        ctx.moveTo(Math.round(x) + 0.5, chartArea.top);
        ctx.lineTo(Math.round(x) + 0.5, chartArea.bottom);
        ctx.stroke();
        ctx.restore();
      },
    };

    const pointRadii = payload.labels.map((_, i) => (i === lowestIdx ? 4.5 : 0));
    const pointBg = payload.labels.map((_, i) => (i === lowestIdx ? TOKENS.fg : TOKENS.accent));
    const pointBorder = payload.labels.map(() => TOKENS.surface);

    const minVal = Math.min(0, ...payload.balances);
    const maxVal = Math.max(0, cushion || 0, ...payload.balances);
    const span = maxVal - minVal || 100;

    new window.Chart(canvas, {
      type: "line",
      data: {
        labels: payload.labels,
        datasets: [
          {
            label: "Projected chequing",
            data: payload.balances,
            stepped: "before",
            borderColor: TOKENS.accent,
            borderWidth: 2,
            backgroundColor: TOKENS.accentFill,
            fill: "origin",
            pointRadius: pointRadii,
            pointBackgroundColor: pointBg,
            pointBorderColor: pointBorder,
            pointBorderWidth: 2,
            pointHoverRadius: 5,
            pointHoverBackgroundColor: TOKENS.accent,
            pointHoverBorderColor: TOKENS.surface,
            pointHoverBorderWidth: 2,
            clip: false,
          },
        ],
      },
      options: {
        responsive: true,
        maintainAspectRatio: false,
        animation: false,
        interaction: {
          mode: "index",
          intersect: false,
        },
        layout: {
          padding: { top: 4, right: 6, bottom: 0, left: 0 },
        },
        scales: {
          x: {
            grid: { display: false },
            border: { display: false },
            ticks: {
              color: TOKENS.subtle,
              font: { family: TOKENS.font, size: 11 },
              maxRotation: 0,
              autoSkip: true,
              maxTicksLimit: 6,
            },
          },
          y: {
            suggestedMin: minVal,
            suggestedMax: maxVal + span * 0.06,
            border: { display: false },
            grid: {
              color: TOKENS.line,
              tickLength: 0,
            },
            ticks: {
              color: TOKENS.subtle,
              font: { family: TOKENS.font, size: 11 },
              padding: 8,
              maxTicksLimit: 5,
              callback: formatAxisCAD,
            },
          },
        },
        plugins: {
          legend: { display: false },
          tooltip: {
            backgroundColor: TOKENS.raised,
            borderColor: TOKENS.line,
            borderWidth: 1,
            cornerRadius: 2,
            padding: { top: 8, right: 10, bottom: 8, left: 10 },
            displayColors: false,
            caretSize: 5,
            titleColor: TOKENS.fg,
            titleFont: { family: TOKENS.font, size: 11.5, weight: "600" },
            titleMarginBottom: 4,
            bodyColor: TOKENS.fg,
            bodyFont: { family: TOKENS.font, size: 12 },
            footerColor: TOKENS.muted,
            footerFont: { family: TOKENS.font, size: 11 },
            footerMarginTop: 6,
            callbacks: {
              title(items) {
                if (!items.length) return "";
                const i = items[0].dataIndex;
                let t = payload.labels[i];
                if (i === lowestIdx) t += " · Lowest point";
                else if (i === paymentIdx) t += " · Card payment";
                return t;
              },
              label(item) {
                const i = item.dataIndex;
                const bal = payload.balanceText[i] || "";
                const chg = payload.changes[i] || "";
                return chg ? `${bal}  (${chg})` : bal;
              },
              footer(items) {
                if (!items.length) return "";
                const i = items[0].dataIndex;
                const events = payload.events[i] || [];
                if (events.length === 0) {
                  return payload.changes[i] ? "" : "No change";
                }
                return events.map((ev) => {
                  const prefix = ev.sign === "+" ? "+" : "\u2212";
                  return `${ev.label}: ${prefix}${ev.amount}`;
                });
              },
            },
          },
        },
      },
      plugins: [overlaysPlugin],
    });
  }

  function initAll() {
    document.querySelectorAll("canvas[data-projection-chart]").forEach(initChart);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", initAll);
  } else {
    initAll();
  }
})();
