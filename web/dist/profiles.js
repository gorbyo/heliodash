// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// The user's own device profiles in Settings → Devices, from
// /api/v1/profiles. Every change is checked first and shown: what the
// profile writes and which devices it reaches. Uses fetchJSON, downloadText
// and confirmAction of app.js.
(() => {
  "use strict";

  const t = window.HelioDashI18n?.t || ((text, vars) => String(text ?? "").replace(/\{(\w+)\}/g, (match, key) => (vars && key in vars ? String(vars[key]) : match)));
  const el = (id) => document.getElementById(`profiles-${id}`);

  // checked is the change the report on the page is about.
  let checked = null;

  function node(tag, text = "", className = "") {
    const made = document.createElement(tag);
    made.textContent = text;
    if (className) made.className = className;
    return made;
  }

  function button(label, className, run) {
    const made = node("button", t(label), `action-button ${className}`.trim());
    made.type = "button";
    made.addEventListener("click", () => run().catch((error) => { el("result").textContent = error.message; }));
    return made;
  }

  const post = (step, change) => fetchJSON(`api/v1/profiles/${step}`, { method: "POST", body: JSON.stringify(change) });

  async function textOf(name, previous = false) {
    const response = await fetch(`api/v1/profiles/text?${new URLSearchParams({ name, ...(previous && { previous }) })}`);
    if (response.status === 401) window.location.reload();
    if (!response.ok) throw new Error(t((await response.json()).error));
    return response.text();
  }

  // --- the list ---

  function ownRow(profile) {
    const row = node("li", "", "own-profile");
    const about = node("div");
    const title = [profile.manufacturer, profile.model].filter(Boolean).join(" ");
    about.append(node("strong", profile.name), title ? ` ${title}` : "");
    const notes = [];
    if (!profile.saved) notes.push(t("removed"));
    if (profile.saved && profile.builtIn) notes.push(t("replaces the built-in one"));
    if (profile.abstract) notes.push(t("a base for other profiles"));
    if (profile.devices.length) notes.push(t("used by {devices}", { devices: profile.devices.join(", ") }));
    about.append(node("small", notes.join(" · ")));
    if (profile.error) about.append(node("small", profile.error, "profile-problem"));

    const actions = node("div", "", "form-actions");
    if (profile.saved) {
      actions.append(
        button("Edit", "", () => edit(profile.name, profile.name)),
        button("Download", "", async () => downloadText(`${profile.name.replace("/", "_")}.yaml`, await textOf(profile.name))),
      );
    }
    if (profile.hasPrevious) {
      actions.append(button(profile.saved ? "Previous version" : "Restore", "", () => goBack(profile.name)));
    }
    actions.append(profile.saved
      ? button("Remove", "danger", () => remove(profile))
      : button("Delete for good", "danger", () => forget(profile)));
    row.append(about, actions);
    return row;
  }

  async function load() {
    const [own, all] = await Promise.all([fetchJSON("api/v1/profiles/own"), fetchJSON("api/v1/profiles")]);
    el("list").replaceChildren(...own.profiles.map(ownRow));
    el("none").hidden = own.profiles.length > 0;
    const chosen = el("source").value;
    el("source").replaceChildren(...all.profiles.map((entry) => new Option(entry.name, entry.name, false, entry.name === chosen)));
  }

  // --- the editor ---

  function dropReport() {
    checked = null;
    el("report").hidden = true;
  }

  async function edit(source, name, previous = false) {
    el("text").value = await textOf(source, previous);
    el("name").value = name;
    el("result").textContent = "";
    dropReport();
    el("editor").open = true;
    el("name").focus();
  }

  // goBack opens the previous version, checked but not saved yet.
  async function goBack(name) {
    await edit(name, name, true);
    await checkEditor();
    el("result").textContent = t("The previous version of {name} is open, but not saved yet.", { name });
  }

  // nameFrom suggests a name for a file: its manufacturer and the file's own.
  function nameFrom(fileName, text) {
    const part = (value) => value.toLowerCase().replace(/[^a-z0-9_-]+/g, "_").replace(/^_+|_+$/g, "");
    const vendor = part((text.match(/^manufacturer:\s*["']?([^"'#\n]+)/m) || [])[1] || "");
    const model = part(fileName.replace(/\.(ya?ml|txt)$/i, ""));
    return vendor && model ? `${vendor}/${model}` : model;
  }

  async function openFile() {
    const [file] = el("file").files;
    if (!file) return;
    if (file.size > 512 * 1024) {
      el("result").textContent = t("The profile cannot be read, or is larger than 512 KB.");
    } else {
      const text = await file.text();
      el("text").value = text;
      el("name").value = nameFrom(file.name, text);
      el("result").textContent = "";
    }
    el("file").value = "";
    dropReport();
  }

  // --- the check ---

  const hex = (address) => `0x${address.toString(16).toUpperCase().padStart(4, "0")}`;
  const CHANGES = { new: "new", changed: "changed" };

  function allowed(point) {
    if (point.options?.length) return point.options.map((option) => t(option)).join(", ");
    if (point.min === 0 && point.max === 0) return t("any value");
    return `${point.min}–${point.max}${point.unit ? ` ${point.unit}` : ""}`;
  }

  function writableTable(points) {
    const table = node("table", "", "raw-data-table");
    const head = node("thead");
    const headRow = node("tr");
    headRow.append(...["Setting", "Address", "Allowed values"].map((label) => node("th", t(label))));
    head.append(headRow);
    const body = node("tbody");
    for (const point of points) {
      const row = node("tr");
      const name = node("td", t(point.name));
      name.title = point.id;
      if (point.action) name.append(" ", node("small", t("command")));
      if (point.change) name.append(" ", node("span", t(CHANGES[point.change]), "profile-badge"));
      const address = node("td");
      address.append(node("code", hex(point.address)));
      row.append(name, address, node("td", allowed(point)));
      body.append(row);
    }
    table.append(head, body);
    return table;
  }

  function breakText(broken) {
    return broken.device
      ? t("{device} would be left without its profile: {error}", { device: broken.device, error: broken.error })
      : t("The profile {name} would stop loading: {error}", { name: broken.name, error: broken.error });
  }

  function renderReport(report) {
    const lines = [];
    const say = (text, className = "") => lines.push(node("p", text, className));
    const kind = report.kind ? ` (${t(report.kind)})` : "";
    lines.push(node("h3", `${report.name}: ${[report.manufacturer, report.model].filter(Boolean).join(" ")}${kind}`));
    say(t("Points: {points}. Requests per poll: {fast} fast, {slow} slow.", { points: report.points, fast: report.fastReads, slow: report.slowReads }));
    if (report.unchanged) say(t("This text is saved already."));
    if (report.abstract) {
      say(t("A base for other profiles: it cannot be chosen for a device."));
    } else if (!report.devices.length) {
      say(t("No device uses it yet: after saving, choose it as the model of a device."));
    }
    if (report.devices.length) say(t("Used at once by: {devices}", { devices: report.devices.join(", ") }), "profile-warning");
    report.breaks.forEach((broken) => say(breakText(broken), "profile-problem"));

    if (!report.writable.length) {
      say(t("The profile only reads: it can change no setting of the device."), "profile-good");
    } else {
      say(t("The profile lets HelioDash write to the device ({count}). Compare the addresses and the limits with the manufacturer's document: a wrong one can damage the equipment.", { count: report.writable.length }), "profile-warning");
      if (report.writesBefore) say(t("Registers written before every write, such as an unlock: {count}.", { count: report.writesBefore }));
    }
    if (report.features.includes("clock")) say(t("HelioDash can set the clock of the device."));
    if (report.features.includes("storm_charge")) say(t("HelioDash can charge the battery from the grid with the device."));
    if (report.writable.length) {
      const scroll = node("div", "", "table-wrap");
      scroll.append(writableTable(report.writable));
      lines.push(scroll);
    }
    el("report-text").replaceChildren(...lines);
    el("replace-row").hidden = !report.replacesBuiltIn;
    el("replace").checked = false;
    el("replace-text").textContent = t("Use it instead of the built-in {name}, which HelioDash updates no longer reach", { name: report.name });
    allowApply(report);
    el("report").hidden = false;
    el("report").scrollIntoView({ block: "nearest" });
  }

  function allowApply(report) {
    el("apply").disabled = report.unchanged || report.breaks.some((broken) => broken.device) || (report.replacesBuiltIn && !el("replace").checked);
  }

  async function check(change) {
    dropReport();
    el("result").textContent = t("Loading…");
    const report = await post("check", change);
    checked = { change, report };
    el("result").textContent = "";
    renderReport(report);
  }

  const checkEditor = () => check({ action: "save", name: el("name").value.trim(), text: el("text").value });

  async function apply(change) {
    const report = await post("apply", change);
    dropReport();
    // What was removed does not stay in the editor, to be saved again by
    // mistake; a text under another name does.
    if (change.action === "remove" && el("name").value.trim().toLowerCase() === report.name) {
      el("name").value = "";
      el("text").value = "";
      el("editor").open = false;
    }
    el("result").textContent = change.action === "remove"
      ? t("{name} removed", { name: report.name })
      : t("{name} saved", { name: report.name });
    // app.js reads the profiles again for the lists of the devices.
    window.dispatchEvent(new CustomEvent("heliodash:profiles"));
    await load();
  }

  async function remove(profile) {
    const change = { action: "remove", name: profile.name };
    const report = await post("check", change);
    const messages = report.breaks.map(breakText);
    if (report.breaks.some((broken) => broken.device)) {
      el("result").textContent = messages.join(" ");
      return;
    }
    if (report.devices.length) messages.push(t("These devices go back to the built-in profile: {devices}", { devices: report.devices.join(", ") }));
    messages.push(t("The last version is kept and can be restored, unless you delete it for good."));
    const answer = await confirmAction(t("Remove the profile {name}?", { name: profile.name }), t("Remove"), messages, t("Delete for good, without a version to restore"));
    if (answer) await apply({ ...change, forever: answer === "option" });
  }

  // forget deletes the version kept of a removed profile.
  async function forget(profile) {
    if (await confirmAction(t("Delete {name} for good?", { name: profile.name }), t("Delete for good"), [t("It can no longer be restored.")])) {
      await apply({ action: "remove", name: profile.name, forever: true });
    }
  }

  // guard runs a step and shows its error by the buttons.
  const guard = (run) => async (event) => {
    event.preventDefault();
    try {
      await run();
    } catch (error) {
      el("result").textContent = error.message;
    }
  };

  el("open").addEventListener("click", guard(() => {
    const source = el("source").value;
    return edit(source, "");
  }));
  el("pick").addEventListener("click", () => el("file").click());
  el("file").addEventListener("change", guard(openFile));
  el("form").addEventListener("submit", guard(checkEditor));
  el("form").addEventListener("input", (event) => {
    if (event.target === el("text") || event.target === el("name")) dropReport();
  });
  el("replace").addEventListener("change", () => checked && allowApply(checked.report));
  el("apply").addEventListener("click", guard(() => apply({ ...checked.change, replaceBuiltIn: el("replace").checked })));

  // The list is read whenever the settings open, on any of their tabs and in
  // any mode: the card may be shown later without the event. A guest has no
  // settings.
  window.addEventListener("heliodash:tab", ({ detail }) => {
    if (detail === "settings" && !document.body.classList.contains("role-guest")) load().catch((error) => { el("result").textContent = error.message; });
  });
})();
