// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Register reader of Tools → Registers: any registers of the selected device
// from /api/v1/registers, for those who write a profile. It only reads.
// Uses copyText and dateLocale of app.js.
(() => {
  "use strict";

  const t = window.HelioDashI18n?.t || ((text, vars) => String(text ?? "").replace(/\{(\w+)\}/g, (match, key) => (vars && key in vars ? String(vars[key]) : match)));
  const el = (id) => document.getElementById(`registers-${id}`);
  const block = el("block");

  let device = null;
  let reading = null;
  // before holds the word of each address from the reads before the latest
  // one, to show what changed; it starts anew for another device or table.
  let before = new Map();
  let known = new Map();
  let knownFor = "";

  const hex = (number) => Number(number).toString(16).toUpperCase().padStart(4, "0");

  // parseAddress takes 0xE009, E009 or 57353; digits alone are decimal, as
  // the hint under the field shows.
  function parseAddress(text) {
    const value = text.trim();
    let number = NaN;
    if (/^\d+$/.test(value)) {
      number = parseInt(value, 10);
    } else if (/^(0x)?[0-9a-f]+$/i.test(value)) {
      number = parseInt(value.replace(/^0x/i, ""), 16);
    }
    return number <= 0xffff ? number : NaN;
  }

  function showAddress() {
    const text = el("address").value;
    const address = parseAddress(text);
    el("address-hint").textContent = !text.trim() ? "" : Number.isNaN(address)
      ? t("The address must be from 0 to 65535 (0xFFFF).")
      : `0x${hex(address)} = ${address}`;
  }

  // shown is the word at index as the chosen kind of value.
  function shown(words, index, kind) {
    const word = words[index];
    const next = words[index + 1];
    switch (kind) {
      case "signed":
        return String(word > 0x7fff ? word - 0x10000 : word);
      case "long-high":
        return next === undefined ? "-" : String(word * 0x10000 + next);
      case "long-low":
        return next === undefined ? "-" : String(next * 0x10000 + word);
      case "text":
        return [word >> 8, word & 0xff].map((code) => (code > 31 && code < 127 ? String.fromCharCode(code) : "·")).join("");
      default:
        return String(word);
    }
  }

  function pointText(point) {
    if (point.rendered) return `${t(point.rendered)}${point.unit ? ` ${point.unit}` : ""}`;
    return point.count > 1 ? t("needs {count} registers", { count: point.count }) : "";
  }

  function pointsAt(address) {
    return reading.points.filter((point) => point.address === address);
  }

  function cell(tag, text, className) {
    const node = document.createElement(tag);
    node.textContent = text;
    if (className) node.className = className;
    return node;
  }

  function render() {
    el("results").hidden = !reading;
    if (!reading) {
      el("body").replaceChildren();
      return;
    }
    const kind = el("kind").value;
    el("body").replaceChildren(...reading.words.map((word, index) => {
      const address = reading.address + index;
      const row = document.createElement("tr");
      const old = before.get(address);
      const changed = old !== undefined && old !== word;
      row.classList.toggle("register-changed", changed);
      const value = cell("td", shown(reading.words, index, kind), "raw-value");
      if (changed) value.append(" ", cell("small", t("was {value}", { value: shown([old], 0, kind.startsWith("long") ? "" : kind) })));
      const addressCell = document.createElement("td");
      addressCell.append(cell("code", `0x${hex(address)}`, "raw-address"), " ", cell("small", address));
      const hexCell = document.createElement("td");
      hexCell.append(cell("code", hex(word)));
      const name = document.createElement("td");
      pointsAt(address).forEach((point) => {
        const line = cell("div", t(point.name));
        const text = pointText(point);
        if (text) line.append(": ", cell("strong", text));
        line.title = point.id;
        name.append(line);
      });
      row.append(addressCell, hexCell, value, name);
      return row;
    }));
  }

  function asText() {
    const kind = el("kind").value;
    const lines = reading.words.map((word, index) => {
      const address = reading.address + index;
      const points = pointsAt(address).map((point) => `${point.id}${point.rendered ? ` = ${point.rendered}${point.unit ? ` ${point.unit}` : ""}` : ""}`);
      return [`0x${hex(address)}`, hex(word), shown(reading.words, index, kind), ...points].join("  ");
    });
    return [`# ${device.profile || ""} ${reading.table} ${new Date(reading.readAt).toISOString()}`, ...lines].join("\n");
  }

  async function read(event) {
    event.preventDefault();
    const address = parseAddress(el("address").value);
    if (!device || Number.isNaN(address)) {
      showAddress();
      el("address").focus();
      return;
    }
    const table = el("input-table").checked ? "input" : "holding";
    const asked = device.id;
    el("read").disabled = true;
    el("result").textContent = t("Loading…");
    try {
      const query = new URLSearchParams({ device: asked, table, address, count: el("count").value });
      const response = await fetch(`api/v1/registers?${query}`);
      if (response.status === 401) window.location.reload();
      const data = await response.json();
      if (asked !== device.id) return;
      if (!response.ok) {
        reading = null;
        el("result").textContent = t(data.error);
        el("result").title = data.detail || "";
        render();
        return;
      }
      if (knownFor !== `${asked}/${table}`) {
        knownFor = `${asked}/${table}`;
        known = new Map();
      }
      before = new Map(known);
      data.words.forEach((word, index) => known.set(data.address + index, word));
      reading = { ...data, table };
      el("result").textContent = t("Read at {time}", { time: new Date(data.readAt).toLocaleTimeString(dateLocale) });
      el("result").title = "";
      render();
    } catch (error) {
      el("result").textContent = error.message;
    } finally {
      el("read").disabled = false;
    }
  }

  // app.js tells which device is selected.
  window.addEventListener("heliodash:device", ({ detail }) => {
    const changed = device?.id !== detail?.id;
    device = detail;
    if (!changed) return;
    el("device").textContent = device ? device.name || device.id : "";
    el("result").textContent = "";
    reading = null;
    render();
  });

  // An address in the table of parameters opens the reader with it.
  document.getElementById("raw-data-body").addEventListener("click", (event) => {
    const button = event.target.closest("[data-register]");
    if (!button) return;
    setGroupTab("tools", "registers");
    el("address").value = `0x${hex(button.dataset.register)}`;
    el("count").value = button.dataset.count;
    el("input-table").checked = button.dataset.table === "input";
    el("more").open = el("input-table").checked;
    showAddress();
    block.scrollIntoView({ block: "center" });
    el("read").focus({ preventScroll: true });
  });

  el("form").addEventListener("submit", read);
  el("address").addEventListener("input", showAddress);
  el("kind").addEventListener("change", render);
  el("copy").addEventListener("click", async () => {
    await copyText(asText());
    el("result").textContent = t("Copied");
  });
})();
