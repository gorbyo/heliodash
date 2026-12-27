// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// The settings of the whole station on Controls → System: the device storm
// charge runs on and the automatic correction of the clocks. Each is saved
// on its own into the configuration as it is now, so that what is typed and
// not saved in Settings stays.
// Uses fetchJSON, loadStatus, stationDevices, clockMaxDriftSeconds,
// defaultClockMaxDriftSeconds and latestConfig of app.js.
(() => {
  "use strict";

  const t = window.HelioDashI18n?.t || ((text) => text);
  const el = (id) => document.getElementById(id);
  const device = el("storm-device");
  const auto = el("clock-sync-auto");
  const maxDrift = el("clock-sync-max-drift");
  const forms = { device: el("storm-device-form"), clock: el("clock-sync-form") };

  // edited says which forms hold a choice not saved yet, which a refresh
  // must not undo.
  const edited = { device: false, clock: false };

  const capable = (status) => stationDevices(status).filter((item) => item.gridCharge);
  const clocks = (status) => stationDevices(status).filter((item) => (item.features || []).includes("clock"));

  function setEdited(name, on) {
    edited[name] = on;
    forms[name].querySelector("[type=submit]").disabled = !on;
  }

  // available reports whether the station has anything to show here.
  function available(status) {
    return capable(status).length > 0 || clocks(status).length > 0;
  }

  function renderDevice(status) {
    const chosen = latestConfig?.stormCharge?.device || "";
    const devices = capable(status);
    // With one device there is no choice, unless the settings name another.
    el("storm-device-panel").hidden = devices.length < 2 && !chosen;
    if (edited.device || document.activeElement === device) {
      return;
    }
    const options = devices.map((item) => new Option(item.name || item.id, item.id));
    if (chosen && !devices.some((item) => item.id === chosen)) {
      const named = (status.devices || []).find((item) => item.id === chosen);
      options.push(new Option(named?.name || chosen, chosen));
    }
    device.replaceChildren(new Option(t("Automatic: the first device that offers it"), ""), ...options);
    device.value = chosen;
  }

  function renderClock(status) {
    el("clock-sync-panel").hidden = clocks(status).length === 0;
    if (edited.clock || forms.clock.contains(document.activeElement)) {
      return;
    }
    auto.checked = Boolean(latestConfig?.clockSync?.auto);
    maxDrift.value = clockMaxDriftSeconds(latestConfig?.clockSync?.maxDrift);
  }

  function render(status) {
    if (status && latestConfig) {
      renderDevice(status);
      renderClock(status);
    }
  }

  // save changes one part of the configuration on the server, and of the
  // copy the Settings form starts from.
  async function save(name, change) {
    const result = forms[name].querySelector(".save-result");
    result.textContent = t("Saving...");
    try {
      const cfg = await fetchJSON("api/v1/config");
      change(cfg);
      await fetchJSON("api/v1/config", { method: "PUT", body: JSON.stringify(cfg) });
      change(latestConfig);
      setEdited(name, false);
      result.textContent = t("Configuration saved.");
      await loadStatus();
    } catch (error) {
      result.textContent = error.message;
    }
  }

  // clockSync leaves the default limit out, so the YAML keeps no clock_sync
  // section until it differs from the defaults.
  function clockSync() {
    const seconds = Number(maxDrift.value);
    return {
      auto: auto.checked || undefined,
      maxDrift: seconds && seconds !== defaultClockMaxDriftSeconds ? `${seconds}s` : undefined,
    };
  }

  for (const name of Object.keys(forms)) {
    forms[name].addEventListener("input", () => {
      forms[name].querySelector(".save-result").textContent = "";
      setEdited(name, true);
    });
  }
  forms.device.addEventListener("submit", (event) => {
    event.preventDefault();
    const chosen = device.value || undefined;
    save("device", (cfg) => { cfg.stormCharge = { ...cfg.stormCharge, device: chosen }; });
  });
  forms.clock.addEventListener("submit", (event) => {
    event.preventDefault();
    const wanted = clockSync();
    save("clock", (cfg) => { cfg.clockSync = wanted; });
  });

  window.HelioDashStation = { available, render };
})();
