// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// The backup card of Settings → General: it downloads a backup and restores
// one in two steps, a check that changes nothing and the restore itself. Uses
// fetchJSON, setDefinitionList, escapeHTML and confirmAction of app.js.
(() => {
  "use strict";

  const t = window.HelioDashI18n?.t || ((text, vars) => String(text ?? "").replace(/\|.*$/, "").replace(/\{(\w+)\}/g, (match, key) => (vars && key in vars ? String(vars[key]) : match)));

  // How long a restore may keep HelioDash from answering.
  const RESTORE_WAIT_MS = 90000;

  // secretName names a setting whose secret a backup left out.
  function secretName(key) {
    const bus = /^buses\[(.+)\]\.api_key$/.exec(key);
    if (bus) {
      return t("API key of the connection {id}", { id: bus[1] });
    }
    return t({
      "mqtt.password": "MQTT password",
      "mqtt.broker": "password in the MQTT broker's address",
      "notifications.telegram.token": "Telegram bot token",
      "notifications.webhook.url": "webhook address",
      "notifications.webhook.token": "webhook token",
      "outages.sources.url": "password in an outage calendar's address",
    }[key] || key);
  }

  function backupDate(value, withTime = true) {
    const options = { day: "2-digit", month: "2-digit", year: "numeric" };
    return new Date(value).toLocaleString(window.HelioDashI18n?.locale,
      withTime ? { ...options, hour: "2-digit", minute: "2-digit" } : options);
  }

  async function backupError(response) {
    if (response.status === 401) window.location.reload();
    const payload = await response.json().catch(() => ({}));
    return new Error(t(payload.error) || t("Request failed: {status}", { status: response.status }));
  }

  async function downloadBackup() {
    const button = document.getElementById("backup-download");
    const result = document.getElementById("backup-download-result");
    button.disabled = true;
    result.textContent = t("Preparing the backup…");
    try {
      const secrets = document.getElementById("backup-secrets").checked;
      const response = await fetch(`api/v1/backup${secrets ? "?secrets=1" : ""}`);
      if (!response.ok) throw await backupError(response);
      const name = /filename="([^"]+)"/.exec(response.headers.get("Content-Disposition") || "")?.[1];
      const link = document.createElement("a");
      link.href = URL.createObjectURL(await response.blob());
      link.download = name || "heliodash-backup.tar.gz";
      link.click();
      window.setTimeout(() => URL.revokeObjectURL(link.href), 60000);
      result.textContent = t("Downloaded: {name}", { name: link.download });
    } catch (error) {
      result.textContent = error.message;
    } finally {
      button.disabled = false;
    }
  }

  function showPlan(plan) {
    const none = t("none|backup");
    const rows = [
      ["Made", `${backupDate(plan.manifest.created)} · HelioDash ${plan.manifest.version}`],
      ["Devices", plan.devices.join(", ") || none],
      ["Own profiles", plan.manifest.profiles || none],
      ["History", plan.historyFrom
        ? `${backupDate(plan.historyFrom, false)} – ${backupDate(plan.historyTo, false)}` : none],
    ];
    if (plan.missing?.length) {
      rows.push(["To enter again", plan.missing.map(secretName).join(", ")]);
    }
    setDefinitionList("backup-plan-list", rows);
    document.getElementById("backup-plan").hidden = false;
  }

  // checkBackup uploads the file and shows what it holds; it returns the plan,
  // or null when the file is no good.
  async function checkBackup(file) {
    const result = document.getElementById("backup-restore-result");
    document.getElementById("backup-plan").hidden = true;
    result.textContent = t("Checking the file…");
    try {
      const response = await fetch("api/v1/backup/check", {
        method: "POST", headers: { "Content-Type": "application/gzip" }, body: file,
      });
      if (!response.ok) throw await backupError(response);
      const plan = await response.json();
      result.textContent = t("The file is whole: {name}", { name: file.name });
      showPlan(plan);
      return plan;
    } catch (error) {
      result.textContent = error.message;
      return null;
    }
  }

  async function restoreBackup(plan) {
    const confirmed = await confirmAction(t("Restore the backup?"), t("Restore"), [
      t("The settings, the profiles and the history of this HelioDash are replaced by those of {date}. The present ones are kept in the backups folder.", { date: backupDate(plan.manifest.created) }),
      t("HelioDash restarts in information mode. If it still runs on another machine for the same devices, stop it there before you turn the full mode on."),
    ]);
    if (!confirmed) return;
    const result = document.getElementById("backup-restore-result");
    const button = document.getElementById("backup-restore");
    button.disabled = true;
    try {
      const before = await fetchJSON("api/v1/backup/restore");
      await fetchJSON("api/v1/backup/restore", { method: "POST", body: JSON.stringify({ id: plan.id }) });
      result.textContent = t("Restoring, HelioDash restarts…");
      await restoreEnd(before?.time);
      window.location.hash = "settings/general";
      window.location.reload();
    } catch (error) {
      result.textContent = error.message;
      button.disabled = false;
    }
  }

  // restoreEnd waits until HelioDash answers with a result later than before.
  async function restoreEnd(before) {
    const deadline = Date.now() + RESTORE_WAIT_MS;
    while (Date.now() < deadline) {
      await new Promise((resolve) => window.setTimeout(resolve, 1000));
      try {
        const done = await (await fetch("api/v1/backup/restore")).json();
        if (done?.time && done.time !== before) return;
      } catch {
        // It is restarting.
      }
    }
    throw new Error(t("HelioDash does not answer after the restart. Look at its log."));
  }

  // showRestored says how the last restore went, until HelioDash is restarted.
  async function showRestored() {
    const done = await fetchJSON("api/v1/backup/restore").catch(() => null);
    if (!done) return;
    const lines = done.error
      ? [t("The backup was not restored, everything is as before: {error}", { error: t(done.error) })]
      : [t("The backup of {date} is restored. HelioDash was started in information mode.", { date: backupDate(done.created) })];
    if (done.missing?.length) {
      lines.push(t("Enter again in Settings: {list}", { list: done.missing.map(secretName).join(", ") }));
    }
    if (done.kept) {
      lines.push(t("The data from before are in {folder}", { folder: `backups/${done.kept}` }));
    }
    const note = document.getElementById("backup-done");
    note.classList.toggle("failed", Boolean(done.error));
    note.innerHTML = lines.map((line) => `<p>${escapeHTML(line)}</p>`).join("");
    note.hidden = false;
  }

  const file = document.getElementById("backup-file");
  let plan = null;
  document.getElementById("backup-download").addEventListener("click", downloadBackup);
  document.getElementById("backup-choose").addEventListener("click", () => file.click());
  file.addEventListener("change", async () => {
    if (!file.files.length) return;
    plan = await checkBackup(file.files[0]);
    // So that the same file can be chosen again.
    file.value = "";
  });
  document.getElementById("backup-restore").addEventListener("click", () => plan && restoreBackup(plan));
  window.addEventListener("heliodash:tab", ({ detail }) => {
    if (detail === "settings" && !document.body.classList.contains("role-guest")) showRestored();
  });
})();
