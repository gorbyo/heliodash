// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// History tab: power, battery and daily energy charts from /api/v1/history.
// Charts are plain SVG; every chart has a crosshair or per-bar tooltip, and
// the daily energy also has a table view.
(() => {
  "use strict";

  const SVG_NS = "http://www.w3.org/2000/svg";
  // t translates the labels; see i18n.js.
  const t = window.HelioDashI18n?.t || ((text, vars) => String(text ?? "").replace(/\|.*$/, "").replace(/\{(\w+)\}/g, (match, key) => (vars && key in vars ? String(vars[key]) : match)));
  const HISTORY_REFRESH_MS = 60_000;
  const TIME_ZONE = Intl.DateTimeFormat().resolvedOptions().timeZone;

  // Series colors: the first three are validated as a set for the dark
  // surface (CVD and normal-vision separation, all pairs); battery has
  // charts of its own.
  const COLORS = {
    pv: "#e76624",
    load: "#00a888",
    grid: "#338ced",
    battery: "#9887ef",
    outage: "#ef5350",
  };

  const POWER_SERIES = [
    { id: "pv_power", label: t("PV"), color: COLORS.pv },
    { id: "load_power", label: t("Load"), color: COLORS.load },
    { id: "grid_power", label: t("Grid"), color: COLORS.grid },
  ];
  const BATTERY_SERIES = [{ id: "battery_power", label: t("Battery"), color: COLORS.battery }];
  const SOC_SERIES = [{ id: "battery_soc", label: t("SOC"), color: COLORS.battery }];

  // Bars show the three flows; the tooltip and the table add the battery
  // and export counters.
  const ENERGY_BARS = [
    { id: "pv_energy_total", label: t("PV"), color: COLORS.pv },
    { id: "load_energy_total", label: t("Load"), color: COLORS.load },
    { id: "grid_import_energy_total", label: t("Grid import"), color: COLORS.grid },
  ];
  const ENERGY_EXTRA = [
    { id: "grid_export_energy_total", label: t("Grid export") },
    { id: "battery_charge_energy_total", label: t("Battery charge") },
    { id: "battery_discharge_energy_total", label: t("Battery discharge") },
  ];

  // Two series of one kind, such as PV1 and PV2: the strongest-separated
  // pair of the palette, told apart further by legend and end labels.
  const PAIR = ["#e76624", "#338ced"];

  // DEVICE_CHARTS are the 24-hour charts of a device tab by device kind;
  // a chart without data is left out.
  const DEVICE_CHARTS = {
    inverter: [
      { title: t("Power"), unit: "W", endLabels: true, series: POWER_SERIES },
      { title: t("PV inputs"), unit: "W", endLabels: true, series: [
        { id: "pv1_power", label: t("PV1"), color: PAIR[0] },
        { id: "pv2_power", label: t("PV2"), color: PAIR[1] },
      ] },
      { title: t("Battery voltage"), unit: "V", series: [{ id: "battery_voltage", label: t("Voltage"), color: COLORS.battery }] },
    ],
    battery: [
      { title: t("State of charge"), unit: "%", fixed: [0, 100], series: SOC_SERIES },
      { title: t("Battery power"), unit: "W", series: BATTERY_SERIES },
      { title: t("Cell voltage"), unit: "V", endLabels: true, series: [
        { id: "battery_cell_voltage_max", label: t("Max"), color: PAIR[0] },
        { id: "battery_cell_voltage_min", label: t("Min"), color: PAIR[1] },
      ] },
    ],
    meter: [
      { title: t("Power"), unit: "W", series: [{ id: "grid_power", label: t("Grid"), color: COLORS.grid }] },
      { title: t("Voltage"), unit: "V", series: [{ id: "grid_voltage", label: t("Voltage"), color: COLORS.grid }] },
    ],
  };
  DEVICE_CHARTS.other = DEVICE_CHARTS.meter;

  const RANGES = {
    "24h": { span: 24 * 3600, days: 7 },
    "7d": { span: 7 * 24 * 3600, days: 14 },
    "30d": { span: 30 * 24 * 3600, days: 30 },
  };

  const state = {
    // Not remembered: a device's charts look like the system's, and one
    // chosen long ago would pass for them.
    source: "system",
    range: localStorage.getItem("heliodashHistoryRange") || "24h",
    active: false,
    timer: null,
    loading: false,
    eventKind: "",
    changeKind: "",
  };
  if (!RANGES[state.range]) {
    state.range = "24h";
  }

  const $ = (id) => document.getElementById(id);
  const els = {
    source: $("history-source"),
    status: $("history-status"),
    power: $("history-power-chart"),
    powerLegend: $("history-power-legend"),
    battery: $("history-battery-chart"),
    soc: $("history-soc-chart"),
    socNote: $("history-soc-note"),
    energy: $("history-energy-chart"),
    energyLegend: $("history-energy-legend"),
    energyTable: $("history-energy-table"),
    eventPanel: $("history-event-panel"),
    eventFilter: $("history-event-filter"),
    eventTable: $("history-event-table"),
    changePanel: $("history-change-panel"),
    changeFilter: $("history-change-filter"),
    changeTable: $("history-change-table"),
    outageSummary: $("history-outage-summary"),
    costPanel: $("history-cost-panel"),
    costNote: $("history-cost-note"),
    costSummary: $("history-cost-summary"),
    costTable: $("history-cost-table"),
  };

  const numberFmt = new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 });
  const kwhFmt = new Intl.NumberFormat(undefined, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  const timeFmt = new Intl.DateTimeFormat(window.HelioDashI18n?.locale, { hour: "2-digit", minute: "2-digit" });
  const dayFmt = new Intl.DateTimeFormat(window.HelioDashI18n?.locale, { day: "numeric", month: "short" });
  const fullFmt = new Intl.DateTimeFormat(window.HelioDashI18n?.locale, { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
  const changeFmt = new Intl.DateTimeFormat(window.HelioDashI18n?.locale, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit" });
  const dateFmt = new Intl.DateTimeFormat(window.HelioDashI18n?.locale, { weekday: "short", day: "numeric", month: "short" });

  function svg(tag, attrs = {}) {
    const node = document.createElementNS(SVG_NS, tag);
    for (const [key, value] of Object.entries(attrs)) {
      node.setAttribute(key, value);
    }
    return node;
  }

  function html(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
  }

  // niceTicks returns round tick values covering [lo, hi].
  function niceTicks(lo, hi, count = 5) {
    if (lo === hi) {
      hi = lo + 1;
    }
    const raw = (hi - lo) / count;
    const magnitude = 10 ** Math.floor(Math.log10(raw));
    const step = [1, 2, 2.5, 5, 10].map((m) => m * magnitude).find((s) => s >= raw);
    const start = Math.floor(lo / step) * step;
    const end = Math.ceil(hi / step) * step;
    const ticks = [];
    for (let v = start; v <= end + step / 2; v += step) {
      ticks.push(Math.round(v * 1e6) / 1e6);
    }
    return ticks;
  }

  // tickFormat returns a formatter with as many decimals as the tick step
  // needs: 0.2-kWh ticks must not all read 0.
  function tickFormat(ticks) {
    const step = ticks.length > 1 ? Math.abs(ticks[1] - ticks[0]) : 1;
    const decimals = step >= 1 ? 0 : Math.min(Math.ceil(-Math.log10(step) - 1e-9), 3);
    const format = new Intl.NumberFormat(undefined, { minimumFractionDigits: decimals, maximumFractionDigits: decimals });
    return (v) => format.format(v);
  }

  // timeTicks returns at most maxTicks local-time ticks between from and to,
  // in seconds.
  function timeTicks(from, to, maxTicks) {
    const hour = 3600;
    const span = to - from;
    const steps = [hour, 2 * hour, 3 * hour, 6 * hour, 12 * hour, 24 * hour, 2 * 24 * hour, 7 * 24 * hour];
    const step = steps.find((s) => span / s <= maxTicks) || steps[steps.length - 1];
    const ticks = [];
    const cursor = new Date(from * 1000);
    cursor.setMinutes(0, 0, 0);
    if (step >= 24 * hour) {
      cursor.setHours(0);
    } else {
      cursor.setHours(Math.ceil(cursor.getHours() / (step / hour)) * (step / hour));
    }
    while (cursor.getTime() / 1000 <= to) {
      const t = cursor.getTime() / 1000;
      if (t >= from) ticks.push(t);
      if (step >= 24 * hour) {
        cursor.setDate(cursor.getDate() + step / (24 * hour));
      } else {
        cursor.setHours(cursor.getHours() + step / hour);
      }
    }
    return { ticks, daily: step >= 24 * hour };
  }

  function formatValue(value, unit) {
    if (value === null || value === undefined || Number.isNaN(value)) return "–";
    if (unit === "kWh") return `${kwhFmt.format(value)} kWh`;
    return `${numberFmt.format(value)} ${unit}`;
  }

  function showEmpty(el, message) {
    el.replaceChildren(html("p", "history-empty", message));
  }

  function renderLegend(el, series) {
    el.replaceChildren(
      ...series.map((s) => {
        const item = html("li");
        const swatch = html("span", "history-swatch");
        swatch.style.background = s.color;
        item.append(swatch, document.createTextNode(s.label));
        return item;
      }),
    );
  }

  // nearest returns the point of a sorted series closest to t, if within
  // maxGap seconds.
  function nearest(points, t, maxGap) {
    let lo = 0;
    let hi = points.length - 1;
    if (hi < 0) return null;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (points[mid][0] < t) lo = mid + 1;
      else hi = mid;
    }
    const candidates = [points[lo], points[lo - 1]].filter(Boolean);
    let best = null;
    for (const p of candidates) {
      if (!best || Math.abs(p[0] - t) < Math.abs(best[0] - t)) best = p;
    }
    return best && Math.abs(best[0] - t) <= maxGap ? best : null;
  }

  function tooltipRows(tooltip, title, rows) {
    tooltip.replaceChildren(html("strong", "", title));
    for (const row of rows) {
      const line = html("div", "history-tooltip-row");
      const swatch = html("span", "history-swatch");
      if (row.color) swatch.style.background = row.color;
      else swatch.classList.add("history-swatch-none");
      line.append(swatch, html("span", "", row.label), html("b", "", row.value));
      tooltip.append(line);
    }
  }

  function placeTooltip(el, tooltip, x, y) {
    tooltip.hidden = false;
    const width = tooltip.offsetWidth;
    const left = x + 14 + width > el.clientWidth ? x - 14 - width : x + 14;
    tooltip.style.left = `${Math.max(4, left)}px`;
    tooltip.style.top = `${Math.max(4, y)}px`;
  }

  // lineChart's value axis starts at zero only when the data is near it, so
  // a voltage that moves by a few volts stays readable.
  function autoFloor(series) {
    let lo = Infinity;
    let hi = -Infinity;
    for (const s of series) for (const [, v] of s.points || []) { lo = Math.min(lo, v); hi = Math.max(hi, v); }
    return lo > 0 && lo > (hi - lo) * 2;
  }

  // lineChart draws series of [t, v] points on one value axis, with a
  // crosshair tooltip and labels at the line ends.
  function lineChart(el, { series, from, to, step, unit, fixed, endLabels, floating, outages = [] }) {
    const withData = series.filter((s) => s.points && s.points.length);
    if (!withData.length) {
      showEmpty(el, t("No history for this range yet."));
      return;
    }
    const width = Math.max(el.clientWidth, 320);
    const height = el.classList.contains("history-chart-small") ? 200 : 280;
    // End labels need room for the longest series name, about 7 px a
    // character at the label's 12 px.
    const endRoom = 16 + 7 * Math.max(0, ...series.map((s) => s.label.length));
    const margin = { top: 26, right: endLabels ? Math.max(64, endRoom) : 16, bottom: 28, left: 56 };
    const plotW = width - margin.left - margin.right;
    const plotH = height - margin.top - margin.bottom;

    let lo = fixed ? fixed[0] : Infinity;
    let hi = fixed ? fixed[1] : -Infinity;
    if (!fixed) {
      for (const s of withData) {
        for (const [, v] of s.points) {
          lo = Math.min(lo, v);
          hi = Math.max(hi, v);
        }
      }
      if (!floating) {
        lo = Math.min(lo, 0);
        hi = Math.max(hi, 0);
      }
    }
    const yTicks = niceTicks(lo, hi);
    const tickLabel = tickFormat(yTicks);
    const yLo = fixed ? fixed[0] : yTicks[0];
    const yHi = fixed ? fixed[1] : yTicks[yTicks.length - 1];
    const x = (t) => margin.left + ((t - from) / (to - from)) * plotW;
    const y = (v) => margin.top + (1 - (v - yLo) / (yHi - yLo || 1)) * plotH;

    const root = svg("svg", { viewBox: `0 0 ${width} ${height}`, width, height, role: "img", "aria-label": t("{series} over time", { series: series.map((s) => s.label).join(", ") }) });
    const grid = svg("g", { class: "history-grid" });
    for (const v of yTicks) {
      if (v < yLo || v > yHi) continue;
      grid.append(svg("line", { x1: margin.left, x2: margin.left + plotW, y1: y(v), y2: y(v), class: v === 0 ? "history-zero" : "" }));
      const label = svg("text", { x: margin.left - 8, y: y(v) + 4, "text-anchor": "end" });
      label.textContent = tickLabel(v);
      grid.append(label);
    }
    const unitLabel = svg("text", { x: margin.left - 8, y: 12, "text-anchor": "end", class: "history-unit" });
    unitLabel.textContent = unit;
    grid.append(unitLabel);

    const { ticks, daily } = timeTicks(from, to, Math.max(Math.floor(plotW / 90), 2));
    for (const t of ticks) {
      // A label that would run past either edge is left out.
      if (x(t) > width - 32 || x(t) < margin.left + 16) continue;
      const label = svg("text", { x: x(t), y: height - 8, "text-anchor": "middle" });
      label.textContent = daily ? dayFmt.format(new Date(t * 1000)) : timeFmt.format(new Date(t * 1000));
      grid.append(label);
    }
    root.append(grid);
    for (const outage of outages) {
      const left = x(Math.max(outage.start, from));
      const right = x(Math.min(outage.end ?? to, to));
      root.append(svg("rect", { x: left, y: margin.top, width: Math.max(right - left, 1), height: plotH, class: "history-outage" }));
    }

    // A step without data breaks the line.
    const maxGap = step * 1.5;
    const ends = [];
    for (const s of withData) {
      let d = "";
      const pts = s.points;
      pts.forEach(([t, v], i) => {
        const starts = i === 0 || t - pts[i - 1][0] > maxGap;
        const ends = i === pts.length - 1 || pts[i + 1][0] - t > maxGap;
        d += `${starts ? "M" : "L"}${x(t).toFixed(1)},${y(v).toFixed(1)}`;
        if (starts && ends) {
          // A point without neighbours draws no line; mark it.
          root.append(svg("circle", { cx: x(t), cy: y(v), r: 2.5, fill: s.color }));
        }
      });
      root.append(svg("path", { d, class: "history-line", stroke: s.color }));
      const last = s.points[s.points.length - 1];
      ends.push({ s, y: y(last[1]) });
    }

    if (endLabels && withData.length > 1) {
      // Spread the end labels so they do not overlap: push them apart
      // downwards, then, where that runs past the plot's foot, back up.
      const gap = 13;
      ends.sort((a, b) => a.y - b.y);
      for (let i = 1; i < ends.length; i++) {
        ends[i].y = Math.max(ends[i].y, ends[i - 1].y + gap);
      }
      const last = ends.length - 1;
      ends[last].y = Math.min(ends[last].y, margin.top + plotH);
      for (let i = last - 1; i >= 0; i--) {
        ends[i].y = Math.min(ends[i].y, ends[i + 1].y - gap);
      }
      for (const end of ends) {
        const label = svg("text", { x: margin.left + plotW + 8, y: end.y + 4, class: "history-end-label" });
        label.textContent = end.s.label;
        root.append(label);
      }
    }

    const cross = svg("line", { y1: margin.top, y2: margin.top + plotH, class: "history-crosshair", visibility: "hidden" });
    const dots = withData.map((s) => svg("circle", { r: 4, fill: s.color, class: "history-dot", visibility: "hidden" }));
    root.append(cross, ...dots);
    const hit = svg("rect", { x: margin.left, y: margin.top, width: plotW, height: plotH, class: "history-hit" });
    root.append(hit);

    const tooltip = html("div", "history-tooltip");
    tooltip.hidden = true;

    const hide = () => {
      cross.setAttribute("visibility", "hidden");
      dots.forEach((dot) => dot.setAttribute("visibility", "hidden"));
      tooltip.hidden = true;
    };
    hit.addEventListener("pointermove", (event) => {
      const box = root.getBoundingClientRect();
      const px = ((event.clientX - box.left) / box.width) * width;
      const t = from + ((px - margin.left) / plotW) * (to - from);
      let at = null;
      const rows = withData.map((s, i) => {
        const p = nearest(s.points, t, step);
        if (p) {
          at = at === null || Math.abs(p[0] - t) < Math.abs(at - t) ? p[0] : at;
          dots[i].setAttribute("cx", x(p[0]));
          dots[i].setAttribute("cy", y(p[1]));
          dots[i].setAttribute("visibility", "visible");
        } else {
          dots[i].setAttribute("visibility", "hidden");
        }
        return { color: s.color, label: s.label, value: p ? formatValue(p[1], unit) : "–" };
      });
      if (at === null) {
        hide();
        return;
      }
      if (outages.some((o) => o.start < at + step && (o.end ?? to) > at)) {
        rows.push({ color: COLORS.outage, label: t("No grid power"), value: "" });
      }
      cross.setAttribute("x1", x(at));
      cross.setAttribute("x2", x(at));
      cross.setAttribute("visibility", "visible");
      tooltipRows(tooltip, fullFmt.format(new Date(at * 1000)), rows);
      placeTooltip(el, tooltip, (x(at) / width) * el.clientWidth, margin.top);
    });
    hit.addEventListener("pointerleave", hide);

    el.replaceChildren(root, tooltip);
  }

  // barChart draws grouped bars of the daily energy, one group per day.
  function barChart(el, days) {
    const anyData = days.some((day) => ENERGY_BARS.some((s) => day.energy[s.id] !== undefined));
    if (!anyData) {
      showEmpty(el, t("No daily energy yet: it needs the total counters of at least one day."));
      return;
    }
    const width = Math.max(el.clientWidth, 320);
    const height = 260;
    const margin = { top: 26, right: 16, bottom: 28, left: 56 };
    const plotW = width - margin.left - margin.right;
    const plotH = height - margin.top - margin.bottom;

    let hi = 0;
    for (const day of days) {
      for (const s of ENERGY_BARS) hi = Math.max(hi, day.energy[s.id] || 0);
    }
    const yTicks = niceTicks(0, hi || 1);
    const tickLabel = tickFormat(yTicks);
    const yHi = yTicks[yTicks.length - 1];
    const y = (v) => margin.top + (1 - v / yHi) * plotH;

    const root = svg("svg", { viewBox: `0 0 ${width} ${height}`, width, height, role: "img", "aria-label": t("Energy per day") });
    const grid = svg("g", { class: "history-grid" });
    for (const v of yTicks) {
      grid.append(svg("line", { x1: margin.left, x2: margin.left + plotW, y1: y(v), y2: y(v), class: v === 0 ? "history-zero" : "" }));
      const label = svg("text", { x: margin.left - 8, y: y(v) + 4, "text-anchor": "end" });
      label.textContent = tickLabel(v);
      grid.append(label);
    }
    const unitLabel = svg("text", { x: margin.left - 8, y: 12, "text-anchor": "end", class: "history-unit" });
    unitLabel.textContent = "kWh";
    grid.append(unitLabel);
    root.append(grid);

    const groupW = plotW / days.length;
    const gap = 2;
    const inner = Math.max(groupW * 0.72, ENERGY_BARS.length * 3);
    const barW = Math.max((inner - gap * (ENERGY_BARS.length - 1)) / ENERGY_BARS.length, 1);
    const labelEvery = Math.ceil(days.length / Math.max(Math.floor(plotW / 56), 1));
    const tooltip = html("div", "history-tooltip");
    tooltip.hidden = true;

    days.forEach((day, i) => {
      const gx = margin.left + i * groupW + (groupW - inner) / 2;
      const group = svg("g", { class: "history-bar-group" });
      ENERGY_BARS.forEach((s, k) => {
        const v = day.energy[s.id];
        if (v === undefined || v <= 0) return;
        const bx = gx + k * (barW + gap);
        const top = y(v);
        const h = y(0) - top;
        const r = Math.min(4, barW / 2, h);
        // Rounded at the data end, square on the baseline.
        const d = `M${bx},${y(0)}V${top + r}Q${bx},${top} ${bx + r},${top}H${bx + barW - r}Q${bx + barW},${top} ${bx + barW},${top + r}V${y(0)}Z`;
        group.append(svg("path", { d, fill: s.color }));
      });
      const hit = svg("rect", { x: margin.left + i * groupW, y: margin.top, width: groupW, height: plotH, class: "history-hit" });
      group.append(hit);
      hit.addEventListener("pointerenter", () => {
        group.classList.add("hover");
        const date = new Date(`${day.date}T12:00:00`);
        tooltipRows(tooltip, dateFmt.format(date), [
          ...ENERGY_BARS.map((s) => ({ color: s.color, label: s.label, value: formatValue(day.energy[s.id], "kWh") })),
          ...ENERGY_EXTRA.map((s) => ({ label: s.label, value: formatValue(day.energy[s.id], "kWh") })),
        ]);
        placeTooltip(el, tooltip, ((margin.left + (i + 0.5) * groupW) / width) * el.clientWidth, margin.top);
      });
      hit.addEventListener("pointerleave", () => {
        group.classList.remove("hover");
        tooltip.hidden = true;
      });
      root.append(group);
      if (i % labelEvery === 0) {
        const label = svg("text", { x: margin.left + (i + 0.5) * groupW, y: height - 8, "text-anchor": "middle", class: "history-axis-label" });
        label.textContent = dayFmt.format(new Date(`${day.date}T12:00:00`));
        root.append(label);
      }
    });

    el.replaceChildren(root, tooltip);
  }

  function renderEnergyTable(days) {
    const columns = [...ENERGY_BARS, ...ENERGY_EXTRA];
    const head = html("thead");
    const headRow = html("tr");
    headRow.append(html("th", "", t("Day")), ...columns.map((c) => html("th", "", t("{label}, kWh", { label: c.label }))));
    head.append(headRow);
    const body = html("tbody");
    for (const day of [...days].reverse()) {
      const row = html("tr");
      row.append(html("td", "", dateFmt.format(new Date(`${day.date}T12:00:00`))));
      for (const c of columns) {
        const v = day.energy[c.id];
        row.append(html("td", "", v === undefined ? "–" : kwhFmt.format(v)));
      }
      body.append(row);
    }
    els.energyTable.className = "raw-data-table";
    els.energyTable.replaceChildren(head, body);
  }

  const moneyFmt = new Intl.NumberFormat(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 });

  // renderCost shows the grid import by tariff zone and its cost: this
  // month and today, and a row per day.
  function renderCost(report) {
    els.costPanel.hidden = !report;
    if (!report) {
      return;
    }
    const money = (v) => `${moneyFmt.format(v)} ${report.currency || ""}`.trim();
    const zones = (total) => (report.hasNight
      ? t("day {day} kWh · night {night} kWh", { day: kwhFmt.format(total.dayKwh), night: kwhFmt.format(total.nightKwh) })
      : t("{kwh} kWh", { kwh: kwhFmt.format(total.dayKwh + total.nightKwh) }));
    const tile = (label, total) => {
      const tileEl = html("div", "kpi grid");
      tileEl.append(html("span", "kpi-label", label), html("strong", "kpi-value", money(total.cost)), html("span", "kpi-label", zones(total)));
      return tileEl;
    };
    els.costSummary.replaceChildren(tile(t("This month"), report.month), tile(t("Today"), report.today));
    els.costNote.textContent = report.hasNight
      ? t("Grid import by tariff zone; now: {zone}.", { zone: t(report.zone === "night" ? "night zone" : "day zone") })
      : t("Grid import at one price.");

    const head = html("thead");
    const headRow = html("tr");
    const columns = report.hasNight ? [t("Day, kWh"), t("Night, kWh")] : [t("Import, kWh")];
    headRow.append(html("th", "", t("Day")), ...columns.map((c) => html("th", "", c)), html("th", "", t("Cost, {currency}", { currency: report.currency || "" })));
    head.append(headRow);
    const body = html("tbody");
    for (const day of [...report.days].reverse()) {
      const row = html("tr");
      const date = dateFmt.format(new Date(`${day.date}T12:00:00`));
      row.append(html("td", "", day.partial && !day.noData ? `${date} *` : date));
      if (day.noData) {
        row.append(...Array.from({ length: columns.length + 1 }, () => html("td", "", "–")));
        body.append(row);
        continue;
      }
      if (report.hasNight) {
        row.append(html("td", "", kwhFmt.format(day.dayKwh)), html("td", "", kwhFmt.format(day.nightKwh)));
      } else {
        row.append(html("td", "", kwhFmt.format(day.dayKwh + day.nightKwh)));
      }
      row.append(html("td", "", moneyFmt.format(day.cost)));
      body.append(row);
    }
    const foot = html("tfoot");
    if (report.days.some((day) => day.partial && !day.noData)) {
      const note = html("tr");
      const cell = html("td", "", t("* Part of the day has no counter data."));
      cell.colSpan = columns.length + 2;
      note.append(cell);
      foot.append(note);
    }
    els.costTable.className = "raw-data-table";
    els.costTable.replaceChildren(head, body, foot);
  }

  // outageLength shows seconds as hours and minutes.
  function outageLength(seconds) {
    const total = Math.round(seconds / 60);
    const vars = { hours: Math.floor(total / 60), minutes: total % 60 };
    return vars.hours ? t("{hours} h {minutes} min", vars) : t("{minutes} min", vars);
  }

  // EVENT_KINDS name the events; RESULTS and TRIGGERS a storm charge's end
  // and start.
  const EVENT_KINDS = { outage: "Power outage", charge: "Storm charge", fault: "Device fault", offline: "Device not answering" };
  const EVENT_LASTS = { outage: "still off", charge: "still charging", fault: "still there", offline: "still not answering" };
  const TRIGGERS = { manual: "by hand", night: "at night", outage: "before an outage" };
  const RESULTS = {
    reached: "target reached",
    reached_voltage: "charge voltage reached",
    timeout: "time ran out",
    cancelled: "cancelled",
    grid_lost: "grid lost",
    device_lost: "the device stopped answering",
    start_failed: "could not start",
    fault: "stopped by a device fault",
    error: "stopped with an error",
  };

  function eventDetails(event) {
    if (event.kind === "outage") {
      return event.planned === undefined ? "–" : t(event.planned ? "by schedule" : "off schedule");
    }
    if (event.kind !== "charge") {
      return [event.name || event.source, event.detail && t("code: {code}", { code: event.detail })].filter(Boolean).join(" · ");
    }
    return [
      TRIGGERS[event.trigger] && t(TRIGGERS[event.trigger]),
      event.targetSoc && t("to {soc}%", { soc: event.targetSoc }),
      RESULTS[event.result] && t(RESULTS[event.result]),
      event.detail && `(${event.detail})`,
    ].filter(Boolean).join(" · ") || "–";
  }

  // renderEvents shows this month's outages in short and a row for each of
  // the last events. Events is null without a history of them.
  function renderEvents(events, now) {
    els.eventPanel.hidden = !events;
    if (!events) return;
    const month = new Date(now * 1000);
    month.setDate(1);
    month.setHours(0, 0, 0, 0);
    const monthStart = month.getTime() / 1000;
    // An outage across midnight of the 1st counts with its part in the month.
    const lengths = events.filter((e) => e.kind === "outage")
      .map((o) => (o.end ?? now) - Math.max(o.start, monthStart)).filter((s) => s > 0);
    const total = lengths.reduce((a, b) => a + b, 0);
    const tile = (label, value) => {
      const tileEl = html("div", "kpi grid");
      tileEl.append(html("span", "kpi-label", label), html("strong", "kpi-value", value));
      return tileEl;
    };
    els.outageSummary.replaceChildren(
      tile(t("Outages this month"), String(lengths.length)),
      tile(t("Without grid power"), outageLength(total)),
      tile(t("Longest"), lengths.length ? outageLength(Math.max(...lengths)) : "–"),
    );

    // The filter offers the kinds there are, if more than one.
    const kinds = Object.keys(EVENT_KINDS).filter((kind) => events.some((e) => e.kind === kind));
    if (!kinds.includes(state.eventKind)) state.eventKind = "";
    els.eventFilter.replaceChildren(...(kinds.length < 2 ? [] : ["", ...kinds]).map((kind) => {
      const on = kind === state.eventKind;
      const button = html("button", `action-button${on ? " primary" : ""}`, t(kind ? EVENT_KINDS[kind] : "All events"));
      button.type = "button";
      button.setAttribute("aria-pressed", String(on));
      button.addEventListener("click", () => {
        state.eventKind = kind;
        renderEvents(events, now);
      });
      return button;
    }));

    const shown = events.filter((e) => EVENT_KINDS[e.kind] && (!state.eventKind || e.kind === state.eventKind));
    if (!shown.length) {
      els.eventTable.replaceChildren(html("caption", "history-empty", t("No events yet.")));
      return;
    }
    const head = html("thead");
    const headRow = html("tr");
    headRow.append(...[t("Event"), t("Start"), t("End"), t("Duration"), t("Battery"), t("Details")].map((label) => html("th", "", label)));
    head.append(headRow);
    const body = html("tbody");
    const at = (seconds, approx) => `${approx ? "≈ " : ""}${fullFmt.format(new Date(seconds * 1000))}`;
    const soc = (v) => (v === undefined ? "–" : `${numberFmt.format(v)}%`);
    for (const e of shown) {
      const row = html("tr");
      const battery = e.startSoc === undefined && e.endSoc === undefined ? "–" : `${soc(e.startSoc)} → ${e.end === null ? "…" : soc(e.endSoc)}`;
      row.append(
        html("td", "", t(EVENT_KINDS[e.kind])),
        html("td", "", at(e.start, e.startApprox)),
        html("td", "", e.end === null ? t(EVENT_LASTS[e.kind]) : at(e.end, e.endApprox)),
        html("td", "", `${e.startApprox || e.endApprox ? "≈ " : ""}${outageLength((e.end ?? now) - e.start)}`),
        html("td", "", battery),
        html("td", "", eventDetails(e)),
      );
      body.append(row);
    }
    els.eventTable.className = "raw-data-table";
    els.eventTable.replaceChildren(head, body);
  }

  // CHANGE_KINDS name the entries of the audit log, ORIGINS what asked for
  // them and WRITE_RESULTS how a write to a device went.
  const CHANGE_KINDS = { write: "Devices", config: "HelioDash settings" };
  const ORIGINS = { panel: "Panel", mqtt: "MQTT", storm_charge: "Storm charge", clock_sync: "Clock correction" };
  const WRITE_RESULTS = {
    confirmed: "confirmed",
    sent: "sent",
    not_sent: "not sent",
    failed: "failed",
    followed: "changed by the device along with it",
  };

  // profileOf is the name of the device profile a change is about, if any.
  const profileOf = (change) => (change.kind === "config" && /^profiles\[(.+)\]$/.exec(change.item)?.[1]) || "";

  function profileVersion(version) {
    if (!version) return t("none");
    if (version === "deleted") return t("deleted for good");
    return version === "built-in" ? t("built-in") : version.replace(/^own /, `${t("own version")} `);
  }

  // changeValues shows a change as "old → new". The configuration leaves out
  // what is as by default, so a switch that is not there is off.
  function changeValues(change) {
    if (change.kind === "config") {
      if (!change.old && !change.new) return t("changed");
      if (profileOf(change)) return `${profileVersion(change.old)} → ${profileVersion(change.new)}`;
      const other = (v) => (v === "true" ? "false" : "");
      const setting = (v) => ({ true: t("on"), false: t("off"), "": t("not set") })[v] ?? v;
      return `${setting(change.old || other(change.new))} → ${setting(change.new || other(change.old))}`;
    }
    const value = (v) => (v ? `${t(v)}${change.unit ? ` ${change.unit}` : ""}` : "–");
    return change.old ? `${value(change.old)} → ${value(change.new)}` : value(change.new);
  }

  // renderChanges shows the audit log, a row an entry; changes is null where
  // there is none to see.
  function renderChanges(changes) {
    els.changePanel.hidden = !changes;
    if (!changes) return;
    const kinds = Object.keys(CHANGE_KINDS).filter((kind) => changes.some((c) => c.kind === kind));
    if (!kinds.includes(state.changeKind)) state.changeKind = "";
    els.changeFilter.replaceChildren(...(kinds.length < 2 ? [] : ["", ...kinds]).map((kind) => {
      const on = kind === state.changeKind;
      const button = html("button", `action-button${on ? " primary" : ""}`, t(kind ? CHANGE_KINDS[kind] : "All events"));
      button.type = "button";
      button.setAttribute("aria-pressed", String(on));
      button.addEventListener("click", () => {
        state.changeKind = kind;
        renderChanges(changes);
      });
      return button;
    }));
    const shown = changes.filter((c) => !state.changeKind || c.kind === state.changeKind);
    if (!shown.length) {
      els.changeTable.replaceChildren(html("caption", "history-empty", t("No changes yet.")));
      return;
    }
    const head = html("thead");
    const headRow = html("tr");
    headRow.append(...[t("Time"), t("Device"), t("Setting"), t("Value"), t("Changed by"), t("Result")].map((label) => html("th", "", label)));
    head.append(headRow);
    const body = html("tbody");
    for (const c of shown) {
      const problem = c.result === "failed" || c.result === "not_sent";
      const result = [WRITE_RESULTS[c.result] && t(WRITE_RESULTS[c.result]), c.detail].filter(Boolean).join(": ");
      const row = html("tr");
      const item = html("td", "", c.name ? t(c.name) : profileOf(c) ? t("Profile {name}", { name: profileOf(c) }) : c.item);
      item.title = c.item;
      row.append(
        html("td", "", changeFmt.format(new Date(c.time * 1000))),
        html("td", "", c.kind === "config" ? "HelioDash" : deviceName(c.source) || c.device || c.source),
        item,
        html("td", "", changeValues(c)),
        html("td", "", t(ORIGINS[c.origin] || c.origin)),
        html("td", `change-detail${problem ? " change-problem" : ""}`, result || t("saved")),
      );
      body.append(row);
    }
    els.changeTable.className = "raw-data-table";
    els.changeTable.replaceChildren(head, body);
  }

  // deviceName is a device's name now, if it is still configured and the
  // status has come.
  function deviceName(id) {
    const devices = (typeof latestStatus !== "undefined" && latestStatus?.devices) || [];
    return devices.find((d) => d.id === id)?.name;
  }

  // loadChanges returns the audit log of the chosen source, all of it for the
  // system. A guest has none.
  async function loadChanges(from, to) {
    if (typeof isGuest === "function" && isGuest()) return null;
    const source = state.source === "system" ? "" : encodeURIComponent(state.source);
    return (await getJSON(`api/v1/changes?source=${source}&from=${from}&to=${to}`)).changes;
  }

  // loadEvents returns the events between from and to, the latest first.
  async function loadEvents(from, to) {
    return (await getJSON(`api/v1/events?from=${from}&to=${to}`)).events;
  }

  // loadCost returns the cost report, or null without a tariff.
  async function loadCost(days) {
    const response = await fetch(`api/v1/tariff/cost?days=${days}`);
    if (response.status === 404) return null;
    if (response.status === 401) window.location.reload();
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || t("Request failed: {status}", { status: response.status }));
    return payload;
  }

  function renderSources() {
    const status = typeof latestStatus !== "undefined" ? latestStatus : null;
    // The same tabs as in Live data and Controls.
    const devices = status ? stationDevices(status) : [];
    const options = [{ id: "system", name: t("System") }, ...devices.map((d) => ({ id: d.id, name: deviceLabel(d) }))];
    if (!options.some((o) => o.id === state.source)) {
      state.source = "system";
    }
    const current = [...els.source.options].map((o) => `${o.value}:${o.text}`).join("|");
    if (current !== options.map((o) => `${o.id}:${o.name}`).join("|")) {
      els.source.replaceChildren(...options.map((o) => new Option(o.name, o.id)));
    }
    els.source.value = state.source;
    if (typeof syncDeviceSwitch === "function") syncDeviceSwitch(els.source);
    const device = devices.find((d) => d.id === state.source);
    renderSOCNote(status, device);
    // The headings name the device: the picker is out of sight by the charts.
    document.querySelectorAll(".history-device").forEach((el) => {
      el.textContent = device ? `· ${device.name || device.id}` : "";
    });
  }

  // renderSOCNote says when the charge shown is an inverter's own guess: in
  // the custom and counter modes the inverters only see the battery voltage.
  function renderSOCNote(status, device) {
    const inverter = device && (!device.kind || device.kind === "inverter");
    const guessed = inverter && (status.batteryMode === "custom" || status.batteryMode === "counter");
    els.socNote.textContent = guessed
      ? t("Estimated from the voltage. More accurate: System.")
      : t("Average per step.");
  }

  async function getJSON(url) {
    const response = await fetch(url);
    // A 401 means the session has ended: the reload shows the login form.
    if (response.status === 401) window.location.reload();
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || t("Request failed: {status}", { status: response.status }));
    return payload;
  }

  async function load() {
    if (state.loading) return;
    state.loading = true;
    renderSources();
    const range = RANGES[state.range];
    const to = Math.floor(Date.now() / 1000);
    const from = to - range.span;
    const points = Math.min(Math.max(Math.round(els.power.clientWidth / 2), 200), 1500);
    const source = encodeURIComponent(state.source);
    const metrics = [...POWER_SERIES, ...BATTERY_SERIES, ...SOC_SERIES].map((s) => s.id).join(",");
    els.status.textContent = t("Loading…");
    try {
      // The cost is the installation's, shown with the system only.
      const [history, energy, cost, events, changes] = await Promise.all([
        getJSON(`api/v1/history?source=${source}&metrics=${metrics}&from=${from}&to=${to}&points=${points}`),
        getJSON(`api/v1/history/energy?source=${source}&days=${range.days}&tz=${encodeURIComponent(TIME_ZONE)}`),
        state.source === "system" ? loadCost(range.days).catch(() => null) : Promise.resolve(null),
        // 31 days reach back to the start of any month.
        loadEvents(to - 31 * 24 * 3600, to).catch(() => null),
        loadChanges(to - 31 * 24 * 3600, to).catch(() => null),
      ]);
      renderChanges(changes);
      renderEvents(state.source === "system" ? events : null, to);
      renderCost(cost);
      const pick = (list) => list.map((s) => ({ ...s, points: history.series[s.id]?.points || [] }));
      const common = { from: history.from, to: history.to, step: history.step, outages: (events || []).filter((o) => o.kind === "outage" && (o.end ?? to) > from) };
      renderLegend(els.powerLegend, common.outages.length ? [...POWER_SERIES, { label: t("No grid power"), color: COLORS.outage }] : POWER_SERIES);
      lineChart(els.power, { ...common, series: pick(POWER_SERIES), unit: "W", endLabels: true });
      lineChart(els.battery, { ...common, series: pick(BATTERY_SERIES), unit: "W" });
      lineChart(els.soc, { ...common, series: pick(SOC_SERIES), unit: "%", fixed: [0, 100] });
      renderLegend(els.energyLegend, ENERGY_BARS);
      barChart(els.energy, energy.days);
      renderEnergyTable(energy.days);
      const stepText = history.step >= 3600 ? t("{n} h", { n: history.step / 3600 }) : t("{n} min", { n: history.step / 60 });
      els.status.textContent = t("Step {step} · updated {time}", { step: stepText, time: timeFmt.format(new Date()) });
    } catch (error) {
      els.status.textContent = error.message;
      for (const el of [els.power, els.battery, els.soc, els.energy]) showEmpty(el, error.message);
    } finally {
      state.loading = false;
    }
  }

  function setActive(active) {
    state.active = active;
    window.clearInterval(state.timer);
    state.timer = null;
    if (active) {
      load();
      state.timer = window.setInterval(load, HISTORY_REFRESH_MS);
    }
  }

  function selectRange(range) {
    state.range = range;
    localStorage.setItem("heliodashHistoryRange", range);
    document.querySelectorAll("[data-history-range]").forEach((button) => {
      const on = button.dataset.historyRange === range;
      button.setAttribute("aria-pressed", String(on));
      button.classList.toggle("primary", on);
    });
  }

  // cellBars draws each cell's deviation from the cells' average, in mV:
  // the cells' voltages differ by millivolts, so bars from 0 V would all look
  // alike and a cut axis would misstate their lengths.
  function cellBars(el, cells) {
    const volts = cells.map((c) => c.v);
    const avg = volts.reduce((a, b) => a + b, 0) / volts.length;
    const dev = cells.map((c) => ({ ...c, mv: (c.v - avg) * 1000 }));
    const width = Math.max(el.clientWidth, 320);
    const height = 200;
    const margin = { top: 26, right: 16, bottom: 28, left: 56 };
    const plotW = width - margin.left - margin.right;
    const plotH = height - margin.top - margin.bottom;
    const extent = Math.max(...dev.map((c) => Math.abs(c.mv)), 1);
    const yTicks = niceTicks(-extent, extent, 4);
    const yLo = yTicks[0];
    const yHi = yTicks[yTicks.length - 1];
    const y = (v) => margin.top + (1 - (v - yLo) / (yHi - yLo)) * plotH;
    const tickLabel = tickFormat(yTicks);

    const root = svg("svg", { viewBox: `0 0 ${width} ${height}`, width, height, role: "img", "aria-label": t("Cell voltage deviation from the average") });
    const grid = svg("g", { class: "history-grid" });
    for (const v of yTicks) {
      grid.append(svg("line", { x1: margin.left, x2: margin.left + plotW, y1: y(v), y2: y(v), class: v === 0 ? "history-zero" : "" }));
      const label = svg("text", { x: margin.left - 8, y: y(v) + 4, "text-anchor": "end" });
      label.textContent = (v > 0 ? "+" : "") + tickLabel(v);
      grid.append(label);
    }
    const unitLabel = svg("text", { x: margin.left - 8, y: 12, "text-anchor": "end", class: "history-unit" });
    unitLabel.textContent = "mV";
    grid.append(unitLabel);
    root.append(grid);

    const slot = plotW / dev.length;
    const barW = Math.max(Math.min(slot - 2, 28), 2);
    const tooltip = html("div", "history-tooltip");
    tooltip.hidden = true;
    const hi = Math.max(...volts);
    const lo = Math.min(...volts);
    dev.forEach((cell, i) => {
      const bx = margin.left + i * slot + (slot - barW) / 2;
      const top = Math.min(y(cell.mv), y(0));
      const h = Math.max(Math.abs(y(cell.mv) - y(0)), 1);
      root.append(svg("rect", { x: bx, y: top, width: barW, height: h, rx: Math.min(3, barW / 2), fill: COLORS.battery }));
      if (dev.length <= 24 || i % 2 === 0) {
        const label = svg("text", { x: bx + barW / 2, y: height - 8, "text-anchor": "middle", class: "history-axis-label" });
        label.textContent = String(cell.n);
        root.append(label);
      }
      const hit = svg("rect", { x: margin.left + i * slot, y: margin.top, width: slot, height: plotH, class: "history-hit" });
      hit.addEventListener("pointerenter", () => {
        const sign = cell.mv >= 0 ? "+" : "";
        const mark = cell.v === hi ? ` · ${t("highest")}` : cell.v === lo ? ` · ${t("lowest")}` : "";
        tooltipRows(tooltip, `${t("Cell {n}", { n: cell.n })}${mark}`, [
          { color: COLORS.battery, label: t("Voltage"), value: `${cell.v.toFixed(3)} V` },
          { label: t("From average"), value: `${sign}${cell.mv.toFixed(0)} mV` },
        ]);
        placeTooltip(el, tooltip, ((margin.left + (i + 0.5) * slot) / width) * el.clientWidth, margin.top);
      });
      hit.addEventListener("pointerleave", () => { tooltip.hidden = true; });
      root.append(hit);
    });
    el.replaceChildren(root, tooltip);
    return { avg, spread: (hi - lo) * 1000 };
  }

  // showDeviceCharts fills container with the last 24 hours of a device and,
  // for a battery with per-cell voltages, its cells now. The cells follow
  // every call; the history loads again only for another device or after
  // HISTORY_REFRESH_MS, as the panel calls this on every status refresh.
  const deviceCharts = { id: "", at: 0, loading: false, history: null, cells: null };
  async function showDeviceCharts(container, device, telemetry = []) {
    if (deviceCharts.id !== device.id || !container.contains(deviceCharts.history)) {
      deviceCharts.id = device.id;
      deviceCharts.at = 0;
      deviceCharts.history = html("div", "device-charts-history");
      deviceCharts.history.append(html("p", "history-empty", t("Loading the last 24 hours…")));
      deviceCharts.cells = html("div", "device-chart");
      deviceCharts.cells.hidden = true;
      container.replaceChildren(deviceCharts.history, deviceCharts.cells);
    }
    showCells(deviceCharts.cells, telemetry);

    const now = Date.now();
    if (deviceCharts.loading || now - deviceCharts.at < HISTORY_REFRESH_MS) return;
    const specs = DEVICE_CHARTS[device.kind] || DEVICE_CHARTS.inverter;
    const area = deviceCharts.history;
    deviceCharts.loading = true;
    deviceCharts.at = now;
    try {
      const to = Math.floor(now / 1000);
      const ids = [...new Set(specs.flatMap((spec) => spec.series.map((s) => s.id)))].join(",");
      const history = await getJSON(`api/v1/history?source=${encodeURIComponent(device.id)}&metrics=${ids}&from=${to - 24 * 3600}&to=${to}&points=360`);
      if (area !== deviceCharts.history) return;
      const charts = specs
        .map((spec) => ({ spec, series: spec.series.map((s) => ({ ...s, points: history.series[s.id]?.points || [] })) }))
        .filter((chart) => chart.series.some((s) => s.points.length));
      if (!charts.length) {
        area.replaceChildren(html("p", "history-empty", t("No history for this device yet.")));
        return;
      }
      const blocks = charts.map(({ spec, series }) => {
        const block = html("div", "device-chart");
        const head = html("div", "device-chart-head");
        head.append(html("h3", "", t("{title}, last 24 h", { title: spec.title })));
        const withData = series.filter((s) => s.points.length);
        if (withData.length > 1) {
          const legend = html("ul", "history-legend");
          renderLegend(legend, withData);
          head.append(legend);
        }
        const chart = html("div", "history-chart history-chart-small");
        block.append(head, chart);
        return { block, chart, spec, series };
      });
      area.replaceChildren(...blocks.map((b) => b.block));
      for (const { chart, spec, series } of blocks) {
        lineChart(chart, {
          from: history.from, to: history.to, step: history.step, series, unit: spec.unit,
          fixed: spec.fixed, endLabels: spec.endLabels, floating: !spec.fixed && autoFloor(series),
        });
      }
    } catch (error) {
      area.replaceChildren(html("p", "history-empty", error.message));
    } finally {
      deviceCharts.loading = false;
    }
  }

  // showCells draws the cells of a battery whose BMS reports each cell's
  // voltage (cell_<n>_voltage), or hides the block.
  function showCells(block, telemetry) {
    const cells = telemetry
      .map((item) => ({ m: /^cell_(\d+)_voltage$/.exec(item.id), item }))
      .filter(({ m, item }) => m && Number.isFinite(Number(item.value)) && Number(item.value) > 0)
      .map(({ m, item }) => ({ n: Number(m[1]), v: Number(item.value) }))
      .sort((a, b) => a.n - b.n);
    block.hidden = cells.length < 2;
    if (block.hidden) return;
    if (!block.firstChild) {
      const head = html("div", "device-chart-head");
      head.append(html("h3", "", t("Cells now")), html("span", "device-chart-note", ""));
      block.append(head, html("div", "history-chart history-chart-small"));
    }
    const { avg, spread } = cellBars(block.lastChild, cells);
    block.querySelector(".device-chart-note").textContent = t("average {avg} V · spread {spread} mV", { avg: avg.toFixed(3), spread: spread.toFixed(0) });
  }
  // renderSources runs again on each status: after a reload on this view
  // the first load comes before the status names the devices.
  window.HelioDashHistory = { showDeviceCharts, renderSources };

  function init() {
    selectRange(state.range);
    document.querySelectorAll("[data-history-range]").forEach((button) => {
      button.addEventListener("click", () => {
        selectRange(button.dataset.historyRange);
        load();
      });
    });
    els.source.addEventListener("change", () => {
      state.source = els.source.value;
      load();
    });
    window.addEventListener("heliodash:tab", (event) => setActive(event.detail === "history"));
    let resizeTimer = null;
    window.addEventListener("resize", () => {
      if (!state.active) return;
      window.clearTimeout(resizeTimer);
      resizeTimer = window.setTimeout(load, 250);
    });
    if (document.getElementById("view-history").classList.contains("active")) {
      setActive(true);
    }
  }

  init();
})();
