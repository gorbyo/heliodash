// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// The batteries of a group side by side, on the group's tab. The status
// lists each with partOf, its battery metrics and its cells' voltages.
// Uses escapeHTML, valueText and balanceVerdict of app.js.
(() => {
  "use strict";

  const t = window.HelioDashI18n?.t || ((text) => text);
  const panel = document.getElementById("group-batteries-panel");
  const table = document.getElementById("group-batteries-table");
  const hint = document.getElementById("group-batteries-hint");
  const balance = document.getElementById("group-batteries-balance");
  const first = document.getElementById("group-batteries-first");
  const cells = document.getElementById("group-cells");
  const cellsTable = document.getElementById("group-cells-table");

  // Below this current, in A, its shares say nothing: a BMS reads a few
  // amperes only roughly.
  const SHARE_FROM = 5;

  const metric = (battery, id) => {
    const item = (battery.battery || []).find((value) => value.canonical === id);
    const number = Number(item?.value);
    return item && Number.isFinite(number) ? { number, unit: item.unit || "", text: valueText(item) } : null;
  };

  // cellsOf returns the voltages of a battery's cells by the cell's number.
  const cellsOf = (battery) => (battery.battery || [])
    .map((item) => ({ cell: Number(/^cell_(\d+)_voltage$/.exec(item.id)?.[1]), volts: Number(item.value) }))
    .filter((item) => item.cell && item.volts > 0);

  // cellExtremes returns the lowest and highest cell with their numbers, or
  // what the BMS says of them where it does not give each cell.
  function cellExtremes(battery) {
    const cells = cellsOf(battery);
    if (cells.length) {
      return {
        min: cells.reduce((low, item) => (item.volts < low.volts ? item : low)),
        max: cells.reduce((high, item) => (item.volts > high.volts ? item : high)),
      };
    }
    const min = metric(battery, "battery_cell_voltage_min");
    const max = metric(battery, "battery_cell_voltage_max");
    return min && max ? { min: { volts: min.number }, max: { volts: max.number } } : null;
  }

  const answers = (battery) => Boolean(battery.service?.connected);
  const millivolts = (volts) => `${Math.round(volts * 1000)} mV`;
  const rangeOf = (numbers) => Math.max(...numbers) - Math.min(...numbers);

  // difference is the range of a row over the batteries that answer, in the
  // digits that number is shown with; empty unless two of them have it.
  function difference(batteries, read, show) {
    const numbers = batteries.filter(answers).map(read).filter((number) => number != null);
    return numbers.length > 1 ? show(rangeOf(numbers)) : "";
  }

  function metricRow(batteries, label, id, digits) {
    const values = batteries.map((battery) => metric(battery, id));
    const unit = values.find(Boolean)?.unit;
    return {
      label,
      cells: values.map((value) => value?.text ?? null),
      difference: difference(batteries, (battery) => metric(battery, id)?.number,
        (range) => `${range.toFixed(digits)}${unit ? ` ${unit}` : ""}`),
    };
  }

  // currentRow names the direction when all batteries share it, and gives
  // the shares of the current in place of a difference.
  function currentRow(batteries) {
    const values = batteries.map((battery) => metric(battery, "battery_current"));
    const live = values.filter((value, index) => value && answers(batteries[index])).map((value) => value.number);
    const total = live.reduce((sum, number) => sum + number, 0);
    const oneWay = live.length > 0 && total !== 0 && live.every((number) => number * total >= 0);
    let label = "Current";
    if (oneWay) {
      label = total > 0 ? "Discharge current" : "Charge current";
    }
    const shares = oneWay && live.length === batteries.length && live.length > 1 && Math.abs(total) >= SHARE_FROM
      ? `${live.map((number) => Math.round((number / total) * 100)).join(" / ")} %`
      : "";
    return {
      kind: "current",
      label,
      cells: values.map((value) => value && (oneWay ? `${Math.abs(value.number).toFixed(2)} ${value.unit}` : value.text)),
      difference: shares,
    };
  }

  function cellRows(batteries) {
    const extremes = new Map(batteries.map((battery) => [battery, cellExtremes(battery)]));
    const cellText = (item) => `${item.volts.toFixed(3)} V${item.cell ? ` (${item.cell})` : ""}`;
    const row = (label, end) => ({
      label,
      cells: batteries.map((battery) => extremes.get(battery) && cellText(extremes.get(battery)[end])),
      difference: difference(batteries, (battery) => extremes.get(battery)?.[end].volts, millivolts),
    });
    return [
      row("Lowest cell", "min"),
      row("Highest cell", "max"),
      {
        kind: "cells",
        label: "Cell spread",
        cells: batteries.map((battery) => {
          const ends = extremes.get(battery);
          return ends && millivolts(ends.max.volts - ends.min.volts);
        }),
        difference: "",
      },
    ];
  }

  function rowsOf(batteries) {
    return [
      { ...metricRow(batteries, "Charge level", "battery_soc", 1), kind: "charge" },
      currentRow(batteries),
      metricRow(batteries, "Remaining", "battery_remaining_capacity", 2),
      metricRow(batteries, "Voltage", "battery_voltage", 2),
      ...cellRows(batteries),
      { ...metricRow(batteries, "Temperature", "battery_temperature", 1), kind: "temperature" },
      metricRow(batteries, "Battery health", "battery_soh", 1),
      metricRow(batteries, "Cycles", "battery_cycles", 0),
    ].filter((row) => row.cells.some((cell) => cell != null));
  }

  function headCell(battery) {
    const name = escapeHTML(battery.name || battery.id);
    return answers(battery)
      ? `<th scope="col">${name}</th>`
      : `<th scope="col" class="silent" title="${escapeHTML(battery.service?.lastError || "")}">${name}<small>${escapeHTML(t("not answering"))}</small></th>`;
  }

  // renderHint tells of the batteries a group reports while some of them are
  // not read on their own.
  function renderHint(device, added) {
    const count = device.groupMembers?.count || 0;
    hint.hidden = count < 2 || added >= count;
    if (!hint.hidden) {
      hint.firstElementChild.textContent = t("Batteries in the group: {count}. Each can be read on its own and compared.", { count });
    }
  }

  // renderBalance says over the table whether the batteries work evenly. The
  // table shows this moment and the verdict the last minutes, so it tells
  // its time.
  function renderBalance(status, device) {
    const verdict = balanceVerdict(status, device);
    balance.hidden = !verdict;
    balance.className = `battery-balance ${verdict?.level || ""}`;
    balance.textContent = verdict ? [verdict.text, verdict.measured].filter(Boolean).join(" · ") : "";
  }

  // marksOf returns the classes of a row's cells and of its difference, for
  // what the balance found there: a battery's own cells are marked at the
  // battery, the rest at the difference, or at the battery while the row
  // shows none.
  function marksOf(row, batteries, findings) {
    const marks = { cells: batteries.map((battery) => (answers(battery) ? "" : "silent")), difference: "" };
    for (const finding of findings.filter((item) => item.kind === row.kind)) {
      const index = batteries.findIndex((battery) => battery.id === finding.battery);
      if (row.difference) {
        marks.difference = finding.level;
      } else if (index >= 0 && answers(batteries[index])) {
        marks.cells[index] = finding.level;
      }
    }
    return marks;
  }

  // cellColumn returns a battery's cells as table cells by their number, the
  // highest and the lowest marked; all that share the voltage are.
  function cellColumn(battery) {
    const cells = cellsOf(battery);
    const volts = cells.map((item) => item.volts);
    const [low, high] = [Math.min(...volts), Math.max(...volts)];
    return new Map(cells.map((item) => {
      const end = low === high || !answers(battery) ? "" : item.volts === high ? "high" : item.volts === low ? "low" : "";
      const mark = end && `<span class="cell-mark" title="${escapeHTML(t(end === "high" ? "Highest cell" : "Lowest cell"))}">${end === "high" ? "▲" : "▼"}</span> `;
      return [item.cell, `<td class="${answers(battery) ? end : "silent"}">${mark}${escapeHTML(`${item.volts.toFixed(3)} V`)}</td>`];
    }));
  }

  // temperaturesOf returns the readings of a battery's cell sensors in one
  // text, or null where its BMS gives none.
  function temperaturesOf(battery) {
    const items = (battery.battery || []).filter((item) => /^cell_temperature_\d+$/.test(item.id) && Number.isFinite(Number(item.value)));
    return items.length ? `${items.map((item) => Number(item.value).toFixed(1)).join(" / ")} °C` : null;
  }

  // renderCells lists every cell of the batteries that report them.
  function renderCells(batteries) {
    const columns = batteries.map(cellColumn);
    const numbers = [...new Set(columns.flatMap((column) => [...column.keys()]))].sort((a, b) => a - b);
    cells.hidden = numbers.length === 0;
    if (cells.hidden) {
      return;
    }
    const temperatures = batteries.map(temperaturesOf);
    const temperatureRow = temperatures.some(Boolean)
      ? `<tr><th scope="row">${escapeHTML(t("Cell temperatures"))}</th>${temperatures.map((text, index) => `<td class="sensors${answers(batteries[index]) ? "" : " silent"}">${escapeHTML(text ?? "–")}</td>`).join("")}</tr>`
      : "";
    cellsTable.innerHTML = `
      <thead><tr><td></td>${batteries.map(headCell).join("")}</tr></thead>
      <tbody>${numbers.map((number) => `<tr><th scope="row">${number}</th>${columns.map((column) => column.get(number) || "<td>–</td>").join("")}</tr>`).join("")}${temperatureRow}</tbody>`;
  }

  // render shows the batteries of the device, or nothing where it has none.
  function render(status, device) {
    const read = (status.devices || []).filter((item) => item.partOf === device.id);
    renderHint(device, read.length);
    const batteries = device.firstBattery
      ? [{ id: device.id, name: t("First battery"), service: device.service, battery: device.firstBattery }, ...read]
      : read;
    first.hidden = !device.firstBattery;
    panel.hidden = batteries.length === 0;
    if (panel.hidden) {
      return;
    }
    renderBalance(status, device);
    renderCells(batteries);
    const findings = device.balance?.findings || [];
    const compared = batteries.length > 1;
    const bodyRow = (row) => {
      const marks = marksOf(row, batteries, findings);
      const cells = row.cells.map((cell, index) => `<td class="${marks.cells[index]}">${escapeHTML(cell ?? "–")}</td>`).join("");
      const last = compared ? `<td class="difference ${marks.difference}">${escapeHTML(row.difference)}</td>` : "";
      return `<tr><th scope="row">${escapeHTML(t(row.label))}</th>${cells}${last}</tr>`;
    };
    table.innerHTML = `
      <thead><tr><td></td>${batteries.map(headCell).join("")}${compared ? `<th scope="col">${escapeHTML(t("Difference"))}</th>` : ""}</tr></thead>
      <tbody>${rowsOf(batteries).map(bodyRow).join("")}</tbody>`;
  }

  window.HelioDashBatteries = { render };
})();
