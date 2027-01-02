// Portions derived from SPDG/srne-inverter-to-mqtt, Copyright 2026 Tomasz Skręt / SPDG (Apache-2.0).
// Modified for HelioDash; Copyright 2026 Oleh Horbachov (gorbyo), licensed under AGPL-3.0-only (see LICENSE, NOTICE).

const REFRESH_INTERVAL_MS = 5_000;

// t translates interface text, point names, sections and text values; see
// i18n.js.
const t = window.HelioDashI18n?.t || ((text, vars) => String(text ?? "").replace(/\|.*$/, "").replace(/\{(\w+)\}/g, (match, key) => (vars && key in vars ? String(vars[key]) : match)));
// dateLocale formats dates in the panel's language.
const dateLocale = window.HelioDashI18n?.locale;
// tValue translates a text value, flag by flag for a list of flags.
const tValue = window.HelioDashI18n?.tValue || ((text) => String(text ?? ""));

const fmt = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });
let latestStatus = null;
let latestConfig = null;
let profileCatalog = null;
let refreshTimer = null;
let haYamlMode = localStorage.getItem("srneHaYamlMode") || "dashboard";
// haTab is what the Home Assistant YAML shows: "system", the HelioDash System
// device, or "device", the selected device.
let haTab = localStorage.getItem("heliodashHaTab") || "system";
let rawDataItems = [];
let rawDataPaused = false;
const controlDrafts = new Map();
// selectedDeviceId is the device shown in telemetry, RAW data and controls;
// empty selects the first configured device.
let selectedDeviceId = localStorage.getItem("heliodashDevice") || "";
// liveTab is the Live data tab shown: "system" or a device ID. Like History
// and Controls, the view opens on the whole system each time.
let liveTab = "system";
// controlsTab is what Controls shows: "system", the charge from the grid, or
// "device", the selected device.
let controlsTab = "system";

const els = {
  rail: document.getElementById("rail"),
  railToggle: document.getElementById("rail-toggle"),
  deviceTitle: document.getElementById("device-title"),
  summary: document.getElementById("summary"),
  topStatus: document.getElementById("top-status"),
  topStatusText: document.getElementById("top-status-text"),
  topStatusList: document.getElementById("top-status-list"),
  buildVersions: document.querySelectorAll(".build-version"),
  topClock: document.getElementById("top-clock"),
  powerOverview: document.getElementById("power-overview"),
  liveTabs: document.getElementById("live-tabs"),
  liveSystem: document.getElementById("live-system"),
  liveDevice: document.getElementById("live-device"),
  devicePanelTitle: document.getElementById("device-panel-title"),
  devicePanelSubtitle: document.getElementById("device-panel-subtitle"),
  devicePanelStatus: document.getElementById("device-panel-status"),
  deviceCharts: document.getElementById("device-charts"),
  energyPanel: document.getElementById("energy-panel"),
  energyRows: document.getElementById("energy-rows"),
  energyUpdated: document.getElementById("energy-updated"),
  batteryGroupsPanel: document.getElementById("battery-groups-panel"),
  batteryGroupsMode: document.getElementById("battery-groups-mode"),
  batteryGroupsGrid: document.getElementById("battery-groups-grid"),
  systemBatteryMode: document.getElementById("system-battery-mode"),
  systemBatteryReserve: document.getElementById("system-battery-reserve"),
  systemBatteryCapacity: document.getElementById("system-battery-capacity"),
  systemBatteryCounterFields: document.getElementById("system-battery-counter-fields"),
  systemBatteryFullVoltage: document.getElementById("system-battery-full-voltage"),
  systemBatteryFullCurrent: document.getElementById("system-battery-full-current"),
  systemBatteryFullMinutes: document.getElementById("system-battery-full-minutes"),
  clockSyncAuto: document.getElementById("clock-sync-auto"),
  clockSyncMaxDrift: document.getElementById("clock-sync-max-drift"),
  tariffCurrency: document.getElementById("tariff-currency"),
  outagesSource: document.getElementById("outages-source"),
  outagesRegion: document.getElementById("outages-region"),
  outagesGroup: document.getElementById("outages-group"),
  outagesICalURL: document.getElementById("outages-ical-url"),
  outagesICalKind: document.getElementById("outages-ical-kind"),
  outagesWeather: document.getElementById("outages-weather"),
  siteCountry: document.getElementById("site-country"),
  outagesQueueRow: document.getElementById("outages-queue-row"),
  outagesWeatherRow: document.getElementById("outages-weather-row"),
  outagesWeatherSeverity: document.getElementById("outages-weather-severity"),
  siteLatitude: document.getElementById("site-latitude"),
  siteLongitude: document.getElementById("site-longitude"),
  outagesWeatherSite: document.getElementById("outages-weather-site"),
  outageWarnings: document.getElementById("outage-warnings"),
  nightChargeFullBeforeOutage: document.getElementById("night-charge-full-before-outage"),
  outageChargeEnabled: document.getElementById("outage-charge-enabled"),
  outageChargeTarget: document.getElementById("outage-charge-target"),
  outageChargeCurrent: document.getElementById("outage-charge-current"),
  outageChargeFinish: document.getElementById("outage-charge-finish"),
  outagePanel: document.getElementById("outage-panel"),
  outageGroup: document.getElementById("outage-group"),
  outageSummary: document.getElementById("outage-summary"),
  systemHeadline: document.getElementById("system-headline"),
  outageDays: document.getElementById("outage-days"),
  outageBattery: document.getElementById("outage-battery"),
  outageNotice: document.getElementById("outage-notice"),
  nightChargeEnabled: document.getElementById("night-charge-enabled"),
  nightChargeTarget: document.getElementById("night-charge-target"),
  nightChargeCurrent: document.getElementById("night-charge-current"),
  tariffDayPrice: document.getElementById("tariff-day-price"),
  tariffNightPrice: document.getElementById("tariff-night-price"),
  tariffNightStart: document.getElementById("tariff-night-start"),
  tariffNightEnd: document.getElementById("tariff-night-end"),
  telemetryGrid: document.getElementById("telemetry-grid"),
  telemetrySubtitle: document.getElementById("telemetry-subtitle"),
  rawDataSearch: document.getElementById("raw-data-search"),
  rawDataClear: document.getElementById("raw-data-clear"),
  rawDataPause: document.getElementById("raw-data-pause"),
  rawDataCount: document.getElementById("raw-data-count"),
  rawDataBody: document.getElementById("raw-data-body"),
  controlsGrid: document.getElementById("controls-grid"),
  maintenanceSection: document.getElementById("maintenance-section"),
  maintenanceGrid: document.getElementById("maintenance-grid"),
  writeResult: document.getElementById("write-result"),
  stormLiveBanner: document.getElementById("storm-live-banner"),
  stormLiveCurrentSOC: document.getElementById("storm-live-current-soc"),
  stormLiveTargetSOC: document.getElementById("storm-live-target-soc"),
  stormLiveLimit: document.getElementById("storm-live-limit"),
  stormLivePower: document.getElementById("storm-live-power"),
  stormLiveRemaining: document.getElementById("storm-live-remaining"),
  stormLiveDeadline: document.getElementById("storm-live-deadline"),
  stormLiveProgress: document.getElementById("storm-live-progress"),
  stormLiveCancel: document.getElementById("storm-live-cancel"),
  stormChargePanel: document.getElementById("storm-charge-panel"),
  stormChargeBadge: document.getElementById("storm-charge-badge"),
  stormChargeTitle: document.getElementById("storm-charge-title"),
  stormChargeDetail: document.getElementById("storm-charge-detail"),
  stormChargeStats: document.getElementById("storm-charge-stats"),
  stormChargeForm: document.getElementById("storm-charge-form"),
  stormTargetSOC: document.getElementById("storm-target-soc"),
  stormMaxCurrent: document.getElementById("storm-max-current"),
  stormTimeoutMinutes: document.getElementById("storm-timeout-minutes"),
  stormChargeSave: document.getElementById("storm-charge-save"),
  stormPowerPreview: document.getElementById("storm-power-preview"),
  stormPowerDetail: document.getElementById("storm-power-detail"),
  stormChargeStart: document.getElementById("storm-charge-start"),
  stormChargeCancel: document.getElementById("storm-charge-cancel"),
  stormChargeResult: document.getElementById("storm-charge-result"),
  inverterClockForm: document.getElementById("inverter-clock-form"),
  inverterClockInput: document.getElementById("inverter-clock-input"),
  inverterClockCurrent: document.getElementById("inverter-clock-current"),
  inverterClockTime: document.getElementById("inverter-clock-time"),
  inverterClockDate: document.getElementById("inverter-clock-date"),
  inverterClockStatus: document.getElementById("inverter-clock-status"),
  inverterClockResult: document.getElementById("inverter-clock-result"),
  refreshInverterClock: document.getElementById("refresh-inverter-clock"),
  useBrowserClock: document.getElementById("use-browser-clock"),
  syncInverterClock: document.getElementById("sync-inverter-clock"),
  haYaml: document.getElementById("ha-yaml"),
  settingsRuntime: document.getElementById("settings-runtime"),
  serialPorts: document.getElementById("serial-ports"),
  saveResult: document.getElementById("save-result"),
  refreshPorts: document.getElementById("refresh-ports"),
  reloadConfig: document.getElementById("reload-config"),
  configForm: document.getElementById("config-form"),
  busList: document.getElementById("bus-list"),
  deviceList: document.getElementById("device-list"),
  addBus: document.getElementById("add-bus"),
  addDevice: document.getElementById("add-device"),
  stormDevice: document.getElementById("storm-device"),
  deviceProfileHint: document.getElementById("device-profile-hint"),
  inverterClockPanel: document.getElementById("inverter-clock-panel"),
  mqttBroker: document.getElementById("mqtt-broker"),
  mqttUsername: document.getElementById("mqtt-username"),
  mqttPassword: document.getElementById("mqtt-password"),
  mqttClientID: document.getElementById("mqtt-client-id"),
  mqttTopicPrefix: document.getElementById("mqtt-topic-prefix"),
  mqttDiscoveryPrefix: document.getElementById("mqtt-discovery-prefix"),
  loggingLevel: document.getElementById("logging-level"),
  mqttRetain: document.getElementById("mqtt-retain"),
};

async function fetchJSON(url, options = {}) {
  const response = await fetch(url, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  // A 401 means the session has ended: the reload shows the login form.
  if (response.status === 401 && !url.startsWith("api/v1/auth")) {
    window.location.reload();
  }
  const payload = await response.json();
  if (!response.ok) {
    throw new Error(t(payload.error) || t("Request failed: {status}", { status: response.status }));
  }
  return payload;
}

const authEls = {
  screen: document.getElementById("auth-screen"),
  form: document.getElementById("auth-form"),
  intro: document.getElementById("auth-intro"),
  passwordRow: document.getElementById("auth-password-row"),
  password: document.getElementById("auth-password"),
  confirmRow: document.getElementById("auth-confirm-row"),
  confirm: document.getElementById("auth-confirm"),
  submit: document.getElementById("auth-submit"),
  error: document.getElementById("auth-error"),
  logout: document.getElementById("logout"),
  passwordPanel: document.getElementById("password-panel"),
  passwordForm: document.getElementById("password-form"),
  passwordCurrentRow: document.getElementById("password-current-row"),
  passwordCurrent: document.getElementById("password-current"),
  passwordNew: document.getElementById("password-new"),
  passwordRepeat: document.getElementById("password-repeat"),
  passwordSubmit: document.getElementById("password-submit"),
  passwordHint: document.getElementById("password-hint"),
  passwordResult: document.getElementById("password-result"),
  guestPanel: document.getElementById("guest-panel"),
  guestForm: document.getElementById("guest-form"),
  guestPassword: document.getElementById("guest-password"),
  guestRepeat: document.getElementById("guest-repeat"),
  guestRemove: document.getElementById("guest-remove"),
  guestState: document.getElementById("guest-state"),
  guestResult: document.getElementById("guest-result"),
  modeForm: document.getElementById("mode-form"),
  modeSave: document.getElementById("mode-save"),
  modeResult: document.getElementById("mode-result"),
  accessBadge: document.getElementById("access-badge"),
};

// sessionRole is "owner" or "guest", who the panel is open for; a guest
// only looks. currentMode is the service's mode: "information" writes
// nothing to the devices, "full" does everything.
let sessionRole = "owner";
let passwordSet = false;
let guestPasswordSet = false;
let currentMode = "full";

const isGuest = () => sessionRole === "guest";

// applyAccess shows what the role and the mode allow, and leaves a view
// they hide for the dashboard.
function applyAccess() {
  document.body.classList.toggle("role-guest", isGuest());
  document.body.classList.toggle("mode-information", currentMode === "information");
  setGroupTab("tools", groupTabs.tools);
  const badge = authEls.accessBadge;
  badge.hidden = !isGuest() && currentMode !== "information";
  badge.className = `access-badge ${isGuest() ? "guest" : "information"}`;
  badge.textContent = t(isGuest() ? "Guest: view only" : "Information mode");
  badge.title = t(isGuest()
    ? "This login only looks at the installation."
    : "HelioDash writes nothing to the devices. The owner can choose the full mode in Settings.");
  const active = document.querySelector(".rail-item.active");
  if (active && getComputedStyle(active).display === "none") {
    activateTab("live");
  }
  authEls.guestPanel.hidden = isGuest() || !authEnabled;
  authEls.guestState.textContent = t(guestPasswordSet ? "On" : "Off");
  authEls.guestState.classList.toggle("ok", guestPasswordSet);
  authEls.guestRemove.hidden = !guestPasswordSet;
  authEls.modeForm.querySelectorAll('input[name="mode"]').forEach((input) => {
    input.checked = input.value === currentMode;
  });
  authEls.modeSave.disabled = true;
}

let authEnabled = false;

async function saveMode(event) {
  event.preventDefault();
  const mode = authEls.modeForm.querySelector('input[name="mode"]:checked')?.value;
  if (!mode || mode === currentMode || !latestConfig) {
    return;
  }
  if (mode === "full" && !window.confirm(t("In the full mode HelioDash writes to the inverters. Wrong settings can damage the battery or the inverter, or void its warranty. Change them only if you know what they do. Turn the full mode on?"))) {
    applyAccess();
    return;
  }
  authEls.modeResult.textContent = t("Saving...");
  try {
    await fetchJSON("api/v1/config", { method: "PUT", body: JSON.stringify({ ...latestConfig, mode }) });
    authEls.modeResult.textContent = t("Configuration saved.");
    await Promise.all([loadConfig(), loadStatus({ forceControls: true })]);
  } catch (error) {
    authEls.modeResult.textContent = error.message;
    applyAccess();
  }
}

async function setGuestPassword(event) {
  event.preventDefault();
  const result = authEls.guestResult;
  if (authEls.guestPassword.value !== authEls.guestRepeat.value) {
    result.textContent = t("The passwords do not match.");
    return;
  }
  await sendGuestPassword(authEls.guestPassword.value);
}

async function sendGuestPassword(password) {
  const result = authEls.guestResult;
  result.textContent = t("Saving...");
  try {
    await fetchJSON("api/v1/auth/guest", { method: "POST", body: JSON.stringify({ password }) });
    authEls.guestForm.reset();
    guestPasswordSet = password !== "";
    result.textContent = t(guestPasswordSet ? "Guest password set." : "Guest access is off.");
    applyAccess();
  } catch (error) {
    result.textContent = error.message;
  }
}

function renderPasswordForm() {
  authEls.passwordCurrentRow.hidden = !passwordSet;
  authEls.passwordCurrent.required = passwordSet;
  authEls.passwordSubmit.textContent = t(passwordSet ? "Change password" : "Set password");
  authEls.passwordHint.textContent = t(passwordSet
    ? "Changing it logs out every other browser."
    : "No password is set yet: port 8080 refuses logins until you set one here.");
}

// ensureSession resolves once the browser may use the API: at once when it
// is logged in or the login is off, else after the login form, or the form
// that sets the first password, succeeds.
async function ensureSession() {
  let state;
  try {
    state = await fetchJSON("api/v1/auth");
  } catch {
    // The server is unreachable: show the panel, which reports the error.
    document.body.classList.remove("auth-pending");
    return;
  }
  // In Home Assistant's sidebar the login is Home Assistant's own.
  authEls.logout.hidden = !state.enabled || Boolean(state.homeAssistant);
  authEls.passwordPanel.hidden = !state.enabled;
  authEnabled = state.enabled;
  document.querySelector("[data-settings-tab=security]").hidden = !authEnabled;
  passwordSet = Boolean(state.passwordSet);
  renderPasswordForm();
  if (state.authenticated) {
    sessionRole = state.role || "owner";
    guestPasswordSet = Boolean(state.guestPasswordSet);
    document.body.classList.remove("auth-pending");
    return;
  }

  if (state.setupInHomeAssistant) {
    authEls.intro.textContent = t("No panel password is set yet. Open HelioDash in Home Assistant's sidebar as an administrator to set one in Settings → Security.");
    authEls.passwordRow.hidden = true;
    authEls.confirmRow.hidden = true;
    authEls.submit.hidden = true;
    authEls.screen.hidden = false;
    await new Promise(() => {});
  }

  const setup = !state.passwordSet;
  authEls.intro.textContent = t(setup
    ? "Set a password for the panel. It will be asked for in every browser that opens it."
    : "Enter the panel password.");
  authEls.passwordRow.hidden = false;
  authEls.confirmRow.hidden = !setup;
  authEls.submit.hidden = false;
  authEls.password.autocomplete = setup ? "new-password" : "current-password";
  authEls.submit.textContent = t(setup ? "Set password" : "Log in");
  authEls.screen.hidden = false;
  authEls.password.focus();

  await new Promise((resolve) => {
    authEls.form.addEventListener("submit", async (event) => {
      event.preventDefault();
      const password = authEls.password.value;
      if (setup && password !== authEls.confirm.value) {
        authEls.error.textContent = t("The passwords do not match.");
        return;
      }
      authEls.error.textContent = "";
      authEls.submit.disabled = true;
      try {
        const answer = await fetchJSON(setup ? "api/v1/auth/setup" : "api/v1/auth/login", {
          method: "POST",
          body: JSON.stringify({ password }),
        });
        sessionRole = answer.role || "owner";
        if (setup) {
          passwordSet = true;
          renderPasswordForm();
        }
        if (sessionRole === "owner") {
          guestPasswordSet = Boolean((await fetchJSON("api/v1/auth")).guestPasswordSet);
        }
        authEls.form.reset();
        authEls.screen.hidden = true;
        document.body.classList.remove("auth-pending");
        resolve();
      } catch (error) {
        authEls.error.textContent = error.message;
        authEls.password.select();
      } finally {
        authEls.submit.disabled = false;
      }
    });
  });
}

async function logout() {
  try {
    await fetchJSON("api/v1/auth/logout", { method: "POST" });
  } finally {
    window.location.reload();
  }
}

async function changePassword(event) {
  event.preventDefault();
  const result = authEls.passwordResult;
  if (authEls.passwordNew.value !== authEls.passwordRepeat.value) {
    result.textContent = t("The passwords do not match.");
    return;
  }
  result.textContent = t("Saving...");
  try {
    if (!passwordSet) {
      await fetchJSON("api/v1/auth/setup", {
        method: "POST",
        body: JSON.stringify({ password: authEls.passwordNew.value }),
      });
      passwordSet = true;
      renderPasswordForm();
      authEls.passwordForm.reset();
      result.textContent = t("Password set.");
      return;
    }
    await fetchJSON("api/v1/auth/password", {
      method: "POST",
      body: JSON.stringify({ current: authEls.passwordCurrent.value, new: authEls.passwordNew.value }),
    });
    authEls.passwordForm.reset();
    result.textContent = t("Password changed.");
  } catch (error) {
    result.textContent = error.message;
  }
}

// deviceQuery returns the query string that addresses the selected device.
function deviceQuery() {
  return selectedDeviceId ? `?device=${encodeURIComponent(selectedDeviceId)}` : "";
}

function selectDevice(id) {
  selectedDeviceId = id || "";
  if (selectedDeviceId) {
    localStorage.setItem("heliodashDevice", selectedDeviceId);
  } else {
    localStorage.removeItem("heliodashDevice");
  }
  controlDrafts.clear();
}

async function loadStatus({ forceControls = false } = {}) {
  let status;
  try {
    status = await fetchJSON(`api/v1/status${deviceQuery()}`);
  } catch (error) {
    if (!selectedDeviceId) {
      throw error;
    }
    // The selected device may have been removed from the configuration.
    selectDevice("");
    status = await fetchJSON("api/v1/status");
  }
  latestStatus = status;
  window.HelioDashHistory?.renderSources?.();
  renderStatus(status, { forceControls });
  renderOutageSummary();
  renderOutageBattery();
  refreshMemberButtons();
  if (document.activeElement !== els.stormDevice) {
    refreshStormDeviceOptions();
  }
  refreshClockSection();
  refreshChargeBasis();
  renderStormDeviceNote(status);
}

async function loadPorts() {
  els.serialPorts.innerHTML = `<li>${escapeHTML(t("Scanning..."))}</li>`;
  const ports = await fetchJSON("api/v1/serial/ports");
  renderPorts(ports);
}

async function loadConfig() {
  // The profile list is read again with the config, so profile files added
  // since the page was opened show up.
  const [cfg] = await Promise.all([fetchJSON("api/v1/config"), loadProfiles()]);
  fillConfigForm(cfg);
}

async function loadProfiles() {
  try {
    profileCatalog = await fetchJSON("api/v1/profiles");
  } catch (error) {
    profileCatalog = null;
  }
}

// Labels of the built-in profiles in the model list; other profiles show
// their model, or their name.
const profileLabels = {
  "srne/asp": "ASP / ASF, single phase (off-grid)",
  "srne/asp_sh3": "ASP / SPI H3P, three phase (off-grid)",
  "srne/hesp": "HESP, single phase (hybrid)",
  "srne/hesp_sh3": "HESP, three phase (hybrid)",
  "deye/sg_lp1": "SUN-SG LP1 (single phase, hybrid)",
  "deye/sg_lp3": "SUN-SG LP3 (three phase, hybrid, low voltage)",
  "eastron/sdm120": "Eastron SDM120 (meter)",
  "jbd/bms": "JBD smart BMS, any number of cells",
  "jbd/bms_16s": "JBD smart BMS, 16 cells",
  "jk/pb": "JK BMS (JK-PB), one battery",
  "jk/pb_listen": "JK BMS (JK-PB), battery group by RS485",
  "pace/bms": "PACE BMS over Modbus, 16 cells",
  "pace/ascii": "PACE BMS over ASCII 2.5, any number of cells",
  "pace/ascii_16s": "PACE BMS over ASCII 2.5, 16 cells",
  "rfn/bms": "RFN BMS (GSL Energy), one battery or a whole group by Modbus",
  "rfn/bms_battery": "RFN BMS (GSL Energy), battery group by CAN/RS485",
  "rfn/bms_pack": "RFN BMS (GSL Energy), battery group by RS485A/B",
  "sandisolar/offgrid": "SD-4862W (single phase, off-grid)",
  "seplos/bms_v3": "Seplos BMS V3 (POLO L), one battery",
  "seplos/bms_v3_listen": "Seplos BMS V3 (POLO L), battery group by RS485",
  "seplos/bms_v3_system": "Seplos BMS V3 (POLO L), battery group by Bluetooth",
  "voltronic/pi30": "Axpert KS, MKS, MKS II-IV, V, MS, MSX, PIP (protocol PI30)",
  "voltronic/pi30_king": "Axpert KING (protocol PI30)",
  "voltronic/pi30_max": "Axpert MAX, MAX II (protocol PI30)",
  "voltronic/pi30_vm": "Axpert VM III, VM IV (protocol PI30)",
};

const defaultProfile = "srne/asp";

function profileVendor(name) {
  return String(name || "").split("/")[0];
}

// knownProfiles lists the profiles from the server, and the selected one
// when the server does not list it, so a device keeps its profile.
function knownProfiles(selected) {
  const profiles = [...(profileCatalog?.profiles || [])];
  if (selected && !profiles.some((entry) => entry.name === selected)) {
    profiles.push({ name: selected });
  }
  return profiles;
}

// What to know of a model before its device is added, shown under it.
const profileNotes = {
  "seplos/bms_v3": "One battery over Bluetooth, alone or in a group: the slave ID is its address, 1 for the first. Over RS485 only for a battery that is not in a group: 19200 8N1, not yet checked.",
  "seplos/bms_v3_system": "One device for the whole group, over Bluetooth only, at slave ID 0. Once it is saved and answers, a button here adds each battery. No Bluetooth? Choose the model \"battery group by RS485\".",
  "seplos/bms_v3_listen": "For a battery group without Bluetooth. A bus of its own: 19200 8N1, connected to a free RS485 port of a battery, not to CAN/RS485. Add each battery as a device: slave ID 1 is the first one, 2 the second. HelioDash only listens there. Then join them with the button \"Join batteries into a group\".",
  "jk/pb": "One battery in an RS485-2 port, 115200 8N1. The slave ID is the address of its DIP switches, from 1. Not for linked batteries: its requests would meet those of the first one.",
  "jk/pb_listen": "For a battery group. A bus of its own: 115200 8N1, connected to a free RS485-2 port of a battery. Add each battery as a device: the slave ID is the address of its DIP switches, 0 for the first one. HelioDash only listens there. Then join them with the button \"Join batteries into a group\".",
  "rfn/bms": "One device for one battery or for the whole group, in the CAN/RS485 port. The cells of a group are the means of its batteries. Only this model gives the state and the faults of the BMS.",
  "rfn/bms_battery": "For a battery group, each battery on its own, in the CAN/RS485 port of the first one. A bus of its own: 9600 8N1, over a gateway with its Modbus mode off (RTU over TCP). Add each battery as a device: slave ID 0 is the first one, 1 the second. Then join them with the button \"Join batteries into a group\".",
  "rfn/bms_pack": "For a battery group whose CAN/RS485 port is taken, by an inverter for example. A bus of its own: 9600 8N1, connected to a free RS485A or RS485B port. Add each battery as a device: slave ID 0 is the first one, 1 the second. The first one is read once a minute.",
};

// Headings of the kinds of devices, in the order they are listed.
const kindHeadings = { inverter: "Inverters", battery: "Batteries", meter: "Meters", other: "Other devices" };

// The profile of a battery group that HelioDash computes from its batteries.
const batteryGroupProfile = "heliodash/battery_group";

function profileKind(name) {
  if (name === batteryGroupProfile) {
    return "battery";
  }
  const kind = profileCatalog?.profiles?.find((entry) => entry.name === name)?.kind;
  return kind in kindHeadings ? kind : "other";
}

// vendorKey names a manufacturer within a kind of devices: one that makes
// inverters and batteries is listed under both.
function vendorKey(name) {
  return `${profileKind(name)}/${profileVendor(name)}`;
}

function vendorOptions(selected) {
  const vendors = new Map();
  for (const entry of knownProfiles(selected)) {
    const key = vendorKey(entry.name);
    if (!vendors.get(key)?.manufacturer) {
      vendors.set(key, { vendor: profileVendor(entry.name), manufacturer: entry.manufacturer || "" });
    }
  }
  const chosen = vendorKey(selected);
  return Object.entries(kindHeadings).flatMap(([kind, heading]) => {
    const group = document.createElement("optgroup");
    group.label = t(heading);
    group.append(...[...vendors]
      .filter(([key]) => key.startsWith(`${kind}/`))
      .map(([key, { vendor, manufacturer }]) => new Option(manufacturer || vendor, key, false, key === chosen)));
    return group.childElementCount ? [group] : [];
  });
}

// modelOptions lists the profiles of the manufacturer with the vendorKey key.
function modelOptions(key, selected) {
  return knownProfiles(selected)
    .filter((entry) => vendorKey(entry.name) === key)
    .map((entry) => {
      const label = t(profileLabels[entry.name] || entry.model || entry.name);
      return new Option(entry.own ? `${label} · ${t("own profile")} ${entry.name}` : label, entry.name, false, entry.name === selected);
    });
}

// The devices' lists follow a change of the own profiles, keeping what is
// chosen in them.
window.addEventListener("heliodash:profiles", async () => {
  await loadProfiles();
  els.deviceList.querySelectorAll(".device-card:not(.group-card)").forEach((card) => {
    const vendor = card.querySelector("[data-field=vendor]");
    const profile = card.querySelector("[data-field=profile]");
    const chosen = profile.value;
    vendor.replaceChildren(...vendorOptions(chosen));
    profile.replaceChildren(...modelOptions(vendorKey(chosen), chosen));
  });
  refreshGroupOptions();
});

function renderProfileHint() {
  if (!els.deviceProfileHint) {
    return;
  }
  els.deviceProfileHint.textContent = profileCatalog?.profileDir
    ? t("Own profiles: {dir}/<vendor>/<model>.yaml", { dir: profileCatalog.profileDir })
    : "";
}

async function loadInverterClock() {
  if (latestStatus && !hasFeature(latestStatus, "clock")) {
    return;
  }
  renderInverterClockLoading();
  try {
    const value = await fetchJSON(`api/v1/inverter/clock${deviceQuery()}`);
    renderInverterClock(value);
  } catch (error) {
    renderInverterClockError(error);
  }
}

function renderInverterClockLoading() {
  els.inverterClockTime.textContent = "--:--:--";
  els.inverterClockDate.textContent = t("Reading inverter clock...");
  els.inverterClockCurrent.classList.remove("invalid");
  els.inverterClockStatus.textContent = t("Reading");
  els.inverterClockStatus.className = "status-pill clock-reading-status";
}

function renderInverterClock(value) {
  const pad = (part) => String(part).padStart(2, "0");
  const valid = Boolean(value.valid);
  els.inverterClockTime.textContent = valid
    ? `${pad(value.hour)}:${pad(value.minute)}:${pad(value.second)}`
    : t("Invalid clock");
  els.inverterClockDate.textContent = valid
    ? `${value.year}-${pad(value.month)}-${pad(value.day)}`
    : value.formatted || t("The inverter returned an invalid date or time.");
  els.inverterClockCurrent.classList.toggle("invalid", !valid);
  els.inverterClockStatus.textContent = valid ? t("Clock ready") : t("Invalid clock");
  els.inverterClockStatus.className = `status-pill ${valid ? "ok" : "bad"}`;
}

function renderInverterClockError(error) {
  els.inverterClockTime.textContent = t("Read failed");
  els.inverterClockDate.textContent = error.message;
  els.inverterClockCurrent.classList.add("invalid");
  els.inverterClockStatus.textContent = t("Unavailable");
  els.inverterClockStatus.className = "status-pill bad";
}

function localDateTimeInputValue(value = new Date()) {
  const pad = (part) => String(part).padStart(2, "0");
  return `${value.getFullYear()}-${pad(value.getMonth() + 1)}-${pad(value.getDate())}T${pad(value.getHours())}:${pad(value.getMinutes())}:${pad(value.getSeconds())}`;
}

// syncInverterClock has HelioDash set the clock to its own time: it takes the
// time at the write, so that none passes in between.
async function syncInverterClock() {
  els.syncInverterClock.disabled = true;
  els.inverterClockResult.textContent = t("Writing and verifying clock...");
  try {
    const value = await fetchJSON(`api/v1/inverter/clock/sync${deviceQuery()}`, { method: "POST" });
    renderInverterClock(value);
    els.inverterClockResult.textContent = t("Inverter clock updated.");
  } catch (error) {
    els.inverterClockResult.textContent = error.message;
  } finally {
    els.syncInverterClock.disabled = false;
  }
}

async function setInverterClock(event) {
  event.preventDefault();
  const dateTime = els.inverterClockInput.value;
  if (!dateTime) {
    return;
  }
  els.inverterClockResult.textContent = t("Writing and verifying clock...");
  try {
    const value = await fetchJSON(`api/v1/inverter/clock${deviceQuery()}`, {
      method: "POST",
      body: JSON.stringify({ dateTime }),
    });
    renderInverterClock(value);
    els.inverterClockResult.textContent = t("Inverter clock updated.");
  } catch (error) {
    els.inverterClockResult.textContent = error.message;
  }
}

function renderStatus(status, { forceControls = false } = {}) {
  const telemetry = status.telemetry || [];
  // The System tab shows only the metrics combined across devices; storm
  // charge falls back to the selected device's own.
  const systemMetrics = metricIndex(status.system || []);
  const byMetric = { ...metricIndex(telemetry), ...systemMetrics };

  renderDeviceSelects(status);
  renderHeader(status, systemMetrics);
  renderLiveTabs(status);
  renderPowerOverview(systemMetrics);
  renderSystemHeadline(systemMetrics);
  // The grid may have gone or come back since the schedule was read.
  if (outagesRead && els.outagePanel.hidden === outagesShown()) {
    renderOutages(outagesRead);
  }
  renderEnergy(systemMetrics, status.energyMonthSince);
  renderBatteryGroups(status);
  renderDevicePanel(status);
  renderStormCharge(status.stormCharge || {}, byMetric);
  if (els.inverterClockPanel) {
    els.inverterClockPanel.hidden = !hasFeature(status, "clock");
  }
  renderTelemetry(withoutMeanCells(status, telemetry));
  if (!rawDataPaused) {
    renderRawData(telemetry);
  }
  reconcileControlDrafts(telemetry);
  if (forceControls || (!isControlInteractionActive() && controlDrafts.size === 0)) {
    renderControls(telemetry);
  }
  renderSettings(status);
  renderHAConfig(status);
}

function renderRawData(items) {
  if (Array.isArray(items)) {
    rawDataItems = [...items].sort((left, right) => {
      const addressDifference = Number(left.address) - Number(right.address);
      return addressDifference || String(left.id).localeCompare(String(right.id));
    });
  }

  const query = String(els.rawDataSearch?.value || "").trim().toLowerCase();
  const filtered = query
    ? rawDataItems.filter((item) => rawSearchText(item).includes(query))
    : rawDataItems;

  const countText = query
    ? t("{shown} of {total} parameters", { shown: filtered.length, total: rawDataItems.length })
    : t("{count} parameters", { count: rawDataItems.length });
  els.rawDataCount.textContent = rawDataPaused ? t("{text} · paused", { text: countText }) : countText;
  els.rawDataCount.classList.toggle("paused", rawDataPaused);

  if (!filtered.length) {
    const message = rawDataItems.length ? t("No parameters match this search.") : t("Waiting for Modbus data.");
    els.rawDataBody.innerHTML = `<tr><td colspan="10" class="raw-empty">${escapeHTML(message)}</td></tr>`;
    return;
  }

  els.rawDataBody.innerHTML = filtered.map((item) => {
    const address = item.synthetic ? "-" : `0x${Number(item.address).toString(16).padStart(4, "0").toUpperCase()}`;
    const source = item.synthetic ? "Computed" : item.writeOnly ? "Control" : "Modbus";
    const sourceClass = `raw-source ${source.toLowerCase()}`;
    const access = t(item.writeOnly ? "Write only" : item.writable ? "Read / Write" : "Read only");
    const accessClass = item.writable ? "raw-access writable" : "raw-access";
    return `
      <tr>
        <td>${item.synthetic || item.writeOnly ? `<code class="raw-address">${escapeHTML(address)}</code>` : `<button class="raw-address-button" type="button" title="${escapeHTML(t("Read this register"))}" data-register="${Number(item.address)}" data-count="${item.rawWords?.length || 1}" data-table="${escapeHTML(item.table || "")}"><code class="raw-address">${escapeHTML(address)}</code></button>`}</td>
        <td class="raw-name">${escapeHTML(t(item.name))}</td>
        <td><code>${escapeHTML(item.id)}</code></td>
        <td class="raw-value">${escapeHTML(tValue(item.rendered ?? "-"))}</td>
        <td><code>${escapeHTML(rawValueText(item))}</code></td>
        <td>${escapeHTML(item.unit || "-")}</td>
        <td><span class="raw-group">${escapeHTML(t(item.group || "-"))}</span></td>
        <td><span class="${sourceClass}">${escapeHTML(t(source))}</span></td>
        <td><span class="${accessClass}">${access}</span></td>
        <td class="raw-updated">${escapeHTML(formatUpdatedAt(item.updatedAt))}</td>
      </tr>
    `;
  }).join("");
}

function rawValueText(item) {
  if (item.synthetic) {
    return "-";
  }
  if (Array.isArray(item.rawWords) && item.rawWords.length > 1) {
    return item.rawWords.map((word) => `0x${Number(word).toString(16).padStart(4, "0").toUpperCase()}`).join(" ");
  }
  return String(item.raw ?? "-");
}

function rawSearchText(item) {
  const address = Number(item.address);
  return [
    item.name,
    t(item.name),
    item.id,
    item.rendered,
    tValue(item.rendered),
    item.raw,
    item.value,
    item.unit,
    item.group,
    item.synthetic ? "computed calculated derived application" : item.writeOnly ? "control" : "modbus register",
    item.writable ? "read write writable" : "read only",
    String(address),
    `0x${address.toString(16).padStart(4, "0")}`,
  ].map((value) => String(value ?? "").toLowerCase()).join(" ");
}

// metricIndex maps canonical metric IDs (see internal/metrics) to telemetry
// items, so the dashboard works with any driver's point IDs.
function metricIndex(telemetry) {
  return Object.fromEntries(telemetry.filter((item) => item.canonical).map((item) => [item.canonical, item]));
}

function metricItems(byMetric, metrics) {
  return metrics.map((metric) => byMetric[metric]).filter(Boolean);
}

function numericValue(item) {
  return Number(item?.value ?? item?.rendered ?? 0);
}

// hasFeature reports whether the selected device offers a feature.
function hasFeature(status, feature) {
  return Array.isArray(status?.device?.features) && status.device.features.includes(feature);
}

// stormDevice returns the device storm charge runs on, if it offers it.
function stormDevice(status) {
  const device = (status?.devices || []).find((item) => item.id === status?.stormDevice);
  return device && (device.features || []).includes("storm_charge") ? device : null;
}

// stationDevices lists the devices without the batteries read inside a group,
// which have no tab, no row and no entities of their own.
function stationDevices(status) {
  return (status?.devices || []).filter((device) => !device.partOf);
}

function deviceLabel(device) {
  const name = device.name || device.id;
  return device.kind && device.kind !== "inverter" ? `${name} (${t(device.kind)})` : name;
}

// renderDeviceSelects fills the device pickers of the RAW data, Controls
// and Home Assistant views; all follow the selected device. The last of them
// starts with System, as Live data does; so does that of Controls, where a
// device can charge from the grid.
function renderDeviceSelects(status) {
  const current = status.device?.id || "";
  window.dispatchEvent(new CustomEvent("heliodash:device", { detail: status.device || null }));
  document.querySelectorAll(".view-device-select").forEach((select) => {
    const view = select.dataset.withSystem;
    const withSystem = view === "ha" || (view === "controls" && Boolean(stormDevice(status)));
    // The batteries inside a group are in RAW data only.
    const devices = view ? stationDevices(status) : status.devices || [];
    select.closest(".view-toolbar").hidden = devices.length + (view === "controls" && withSystem ? 1 : 0) < 2;
    if (select.contains(document.activeElement)) {
      return;
    }
    const tab = view === "controls" ? controlsTab : haTab;
    const system = withSystem && (tab === "system" || Boolean(status.device?.partOf));
    if (view === "controls") {
      controlsTab = system ? "system" : "device";
      renderControlsTab();
    }
    select.replaceChildren(
      ...(withSystem ? [new Option(t("System"), "system", false, system)] : []),
      ...devices.map((device) => new Option(deviceLabel(device), device.id, false, !system && device.id === current)),
    );
    syncDeviceSwitch(select);
  });
}

// renderControlsTab shows the charge from the grid or the controls of the
// selected device.
function renderControlsTab() {
  document.getElementById("controls-system").hidden = controlsTab !== "system";
  document.getElementById("controls-device").hidden = controlsTab === "system";
}

// syncDeviceSwitch shows a view's device picker as a segmented switch like
// the one of Live data: a button per option, with the device's connection
// state. The select stays, hidden, as the source of truth, so its change
// handler runs as before.
function syncDeviceSwitch(select) {
  const label = select.closest(".device-select");
  let nav = label.nextElementSibling;
  if (!nav?.classList.contains("device-switch")) {
    nav = document.createElement("nav");
    nav.className = "live-tabs device-switch";
    nav.setAttribute("role", "tablist");
    nav.setAttribute("aria-label", select.getAttribute("aria-label") || "");
    label.after(nav);
    label.hidden = true;
  }
  const options = [...select.options];
  const key = options.map((option) => `${option.value}:${option.text}`).join("|");
  if (nav.dataset.key !== key) {
    nav.dataset.key = key;
    nav.replaceChildren(...options.map((option) => {
      const button = document.createElement("button");
      button.type = "button";
      button.className = "live-tab";
      button.setAttribute("role", "tab");
      button.dataset.value = option.value;
      button.title = option.text;
      button.innerHTML = `<span class="dot"></span><span>${escapeHTML(option.text)}</span>`;
      button.addEventListener("click", () => {
        if (select.value !== option.value) {
          select.value = option.value;
          select.dispatchEvent(new Event("change"));
        }
        syncDeviceSwitch(select);
      });
      return button;
    }));
  }
  const services = new Map((latestStatus?.devices || []).map((device) => [device.id, device.service]));
  for (const button of nav.querySelectorAll("[data-value]")) {
    const active = button.dataset.value === select.value;
    button.classList.toggle("active", active);
    button.setAttribute("aria-selected", String(active));
    const service = services.get(button.dataset.value);
    button.querySelector(".dot").className = service ? `dot ${service.connected ? "ok" : "bad"}` : "dot hidden-dot";
  }
  fitTabStrip(nav);
}

// showDevice makes a device the selected one and reloads its data. An open
// device tab of Live data follows it.
function showDevice(id) {
  selectDevice(id);
  if (liveTab !== "system") {
    liveTab = id;
  }
  loadStatus({ forceControls: true })
    .then(loadInverterClock)
    .catch((error) => {
      els.summary.textContent = error.message;
    });
}

// renderLiveTabs draws the System tab and one tab per device.
function renderLiveTabs(status) {
  // A guest sees the installation as a whole, without the device tabs.
  const devices = isGuest() ? [] : stationDevices(status);
  if (liveTab !== "system" && !devices.some((device) => device.id === liveTab)) {
    liveTab = "system";
  }
  const tabs = [{ id: "system", label: t("System") }, ...devices.map((device) => ({ id: device.id, label: deviceLabel(device), service: device.service }))];
  const key = tabs.map((tab) => `${tab.id}:${tab.label}`).join("|");
  if (els.liveTabs.dataset.key !== key) {
    els.liveTabs.dataset.key = key;
    els.liveTabs.replaceChildren(...tabs.map((tab) => {
      const button = document.createElement("button");
      button.type = "button";
      button.className = "live-tab";
      button.setAttribute("role", "tab");
      button.dataset.liveTab = tab.id;
      button.title = tab.label;
      button.innerHTML = `<span class="dot"></span><span>${escapeHTML(tab.label)}</span>`;
      button.addEventListener("click", () => setLiveTab(tab.id));
      return button;
    }));
  }
  for (const button of els.liveTabs.querySelectorAll("[data-live-tab]")) {
    const tab = tabs.find((item) => item.id === button.dataset.liveTab);
    const active = button.dataset.liveTab === liveTab;
    button.classList.toggle("active", active);
    button.setAttribute("aria-selected", String(active));
    const dot = button.querySelector(".dot");
    dot.className = tab?.service ? `dot ${tab.service.connected ? "ok" : "bad"}` : "dot hidden-dot";
  }
  els.liveSystem.hidden = liveTab !== "system";
  els.liveDevice.hidden = liveTab === "system";
  els.liveTabs.hidden = isGuest();
  fitTabStrip(els.liveTabs);
}

// fitTabStrip keeps a scrolling tab strip readable on a phone: its edges
// fade while more buttons lie beyond them, and a newly selected tab is
// scrolled into sight. On wide screens the strip wraps and nothing scrolls.
function fitTabStrip(nav) {
  if (!nav.dataset.fitted) {
    nav.dataset.fitted = "true";
    nav.addEventListener("scroll", () => markTabStripEdges(nav), { passive: true });
  }
  const active = nav.querySelector(".active");
  const activeKey = active?.dataset.liveTab ?? active?.dataset.value ?? "";
  if (active && nav.dataset.shown !== activeKey && nav.scrollWidth > nav.clientWidth) {
    nav.dataset.shown = activeKey;
    const left = active.offsetLeft - nav.offsetLeft;
    if (left < nav.scrollLeft || left + active.offsetWidth > nav.scrollLeft + nav.clientWidth) {
      nav.scrollTo({ left: left - (nav.clientWidth - active.offsetWidth) / 2 });
    }
  }
  markTabStripEdges(nav);
}

function markTabStripEdges(nav) {
  const overflow = nav.scrollWidth - nav.clientWidth;
  nav.classList.toggle("more-start", overflow > 1 && nav.scrollLeft > 1);
  nav.classList.toggle("more-end", overflow > 1 && nav.scrollLeft < overflow - 1);
}

function setLiveTab(id) {
  liveTab = id;
  window.history.replaceState(null, "", "#live");
  if (latestStatus) {
    renderLiveTabs(latestStatus);
  }
  if (id !== "system" && id !== latestStatus?.device?.id) {
    showDevice(id);
  } else if (latestStatus) {
    renderDevicePanel(latestStatus);
  }
}

// renderDevicePanel fills a device tab: its identity, status, charts from
// the history and its telemetry.
function renderDevicePanel(status) {
  if (liveTab === "system" || status.device?.id !== liveTab) {
    return;
  }
  const device = status.device;
  const service = device.service || status.service?.modbus || {};
  els.devicePanelTitle.textContent = device.name || device.id;
  const batteries = device.profile === batteryGroupProfile
    ? (status.devices || []).filter((item) => item.partOf === device.id).map((item) => item.name || item.id)
    : null;
  els.devicePanelSubtitle.textContent = (batteries
    ? [t(device.kind), t("computed from {batteries}", { batteries: batteries.join(", ") })]
    : [device.kind && t(device.kind), device.profile, device.port, t("slave {id}", { id: device.slaveId })])
    .filter(Boolean).join(" · ");
  els.devicePanelStatus.className = `status-pill ${service.connected ? "ok" : "bad"}`;
  els.devicePanelStatus.textContent = t(service.status || "unknown");
  els.devicePanelStatus.title = service.lastError || "";
  window.HelioDashHistory?.showDeviceCharts(els.deviceCharts, device, status.telemetry || []);
  window.HelioDashBatteries?.render(status, device);
}

function renderStormCharge(storm, byMetric) {
  if (!els.stormChargePanel) {
    return;
  }
  const supported = Boolean(stormDevice(latestStatus));
  els.stormChargePanel.hidden = !supported;
  if (!supported) {
    return;
  }
  const active = Boolean(storm.active);
  const phase = String(storm.phase || "idle");
  const settings = storm.settings || {};
  const voltage = Number(storm.batteryVoltage || byMetric.battery_voltage?.value || 0);
  const currentSOC = Number(storm.currentSoc || byMetric.battery_soc?.value || 0);
  const phaseLabel = phase.replaceAll("_", " ");

  renderStormLiveBanner(storm, active, settings, currentSOC, voltage);

  els.stormChargePanel.classList.toggle("active", active);
  els.stormChargeBadge.className = `status-pill ${active ? "storm-active" : phase === "error" ? "bad" : ""}`;
  els.stormChargeBadge.textContent = t(phaseLabel);
  // Without BMS communication a session stops at a battery voltage.
  const targetVoltage = Number(storm.targetVoltage || 0);
  els.stormChargeTitle.textContent = !active ? stormPhaseTitle(phase)
    : targetVoltage > 0 ? t("Charging to {voltage} V", { voltage: fmt.format(targetVoltage) })
    : t("Charging to {soc}%", { soc: settings.targetSoc });
  els.stormChargeDetail.textContent = active
    ? ({ night: `${t("Night charging.")} `, outage: `${t("Charging before an outage.")} ` }[storm.trigger] || "") + t("{remaining} remaining before the safety timeout.", { remaining: formatRemaining(storm) })
    : storm.reason ? t("Last result: {reason}.", { reason: t(storm.reason.replaceAll("_", " ")) }) : t("Choose a target, current limit and timeout.");

  setDefinitionList("storm-charge-stats", [
    [t("Battery"), t("{soc}% at {voltage} V", { soc: fmt.format(currentSOC), voltage: fmt.format(voltage) })],
    [t("Target"), targetVoltage > 0 ? t("{voltage} V held {minutes} min", { voltage: fmt.format(targetVoltage), minutes: fmt.format(Number(storm.voltageHoldSeconds || 0) / 60) }) : `${settings.targetSoc ?? "-"}%`],
    [t("Limit"), `${settings.maxCurrentA ?? "-"} A`],
    [t("Approx. battery power"), `${fmt.format(storm.estimatedPowerWatts || 0)} W`],
    [t("Deadline"), storm.deadline ? new Date(storm.deadline).toLocaleString(dateLocale) : "-"],
    [t("BMS limit"), storm.bmsChargeLimitA ? `${fmt.format(storm.bmsChargeLimitA)} A` : "-"],
    ...planRows(storm.night, t("Night charge"), t("Last night"), "night"),
    ...planRows(storm.beforeOutage, t("Before the outage"), t("Last outage"), "outage"),
  ]);

  // Values being edited, or changed and not yet saved or used, stay.
  const editing = els.stormChargeForm.contains(document.activeElement) || stormFormChanged;
  if (!editing) {
    els.stormTargetSOC.value = settings.targetSoc ?? 95;
    els.stormMaxCurrent.value = settings.maxCurrentA ?? 50;
    els.stormTimeoutMinutes.value = Math.round(durationToMinutes(settings.timeout || "4h"));
  }
  [els.stormTargetSOC, els.stormMaxCurrent, els.stormTimeoutMinutes].forEach((input) => {
    input.disabled = active;
  });
  els.stormChargeStart.disabled = active;
  els.stormChargeSave.disabled = active || !stormFormChanged;
  els.stormChargeCancel.disabled = !active;
  updateStormPowerPreview();
}

// NIGHT_RESULTS describe what happened in the last night.
const NIGHT_RESULTS = {
  started: "started at {time} from {soc}%",
  skipped_running: "skipped at {time}: a session was running",
  skipped_stopped: "skipped at {time}: you stopped the charge",
  skipped_charged: "skipped at {time}: already at {soc}%",
  skipped_too_late: "skipped at {time}: too little night left",
};

// planRows show a plan that starts sessions by itself, when it is on: at
// night or before an outage.
// The window names the night, or the outage the charge is for; the start
// is an estimate from the battery now, and when the battery is at the
// target already, no charge is needed unless it falls by then.
function planRows(plan, label, lastLabel, kind) {
  if (!plan?.enabled) {
    return [];
  }
  const last = plan.last && t(NIGHT_RESULTS[plan.last] || plan.last, { time: planTime(plan.lastAt), soc: Math.round(plan.lastSoc ?? 0) });
  let text = last || "-";
  if (plan.plannedStart) {
    const window = kind === "night"
      ? t("night {start}–{end}", { start: planTime(plan.start), end: planTime(plan.end) })
      : t("outage at {start}", { start: planTime(plan.end) });
    const soc = numericValue(metricIndex(latestStatus?.system || []).battery_soc);
    const vars = { window, start: planTime(plan.plannedStart), target: plan.targetSoc, current: plan.maxCurrentA, soc: Math.round(soc * 10) / 10 };
    text = soc >= plan.targetSoc
      ? t("{window}: to {target}% at {current} A; the battery is at {soc}% now, so no charge unless it falls", vars)
      : plan.waiting
        ? t("{window}: to {target}% at {current} A, after the charge that runs now", vars)
        : t("{window}: to {target}% at {current} A, from ≈ {start}", vars);
    if (plan.outageAhead) {
      text += ` · ${t("outage ahead")}`;
    }
  }
  const rows = [[label, text]];
  if (plan.plannedStart && last) {
    rows.push([lastLabel, last]);
  }
  return rows;
}

// planTime shows a time of a plan, with the day when it is not today.
function planTime(v) {
  const d = new Date(v);
  return d.toDateString() === new Date().toDateString()
    ? d.toLocaleTimeString(dateLocale, { hour: "2-digit", minute: "2-digit" })
    : d.toLocaleString(dateLocale, { weekday: "short", hour: "2-digit", minute: "2-digit" });
}

function renderStormLiveBanner(storm, active, settings, currentSOC, voltage) {
  if (!els.stormLiveBanner) {
    return;
  }

  els.stormLiveBanner.hidden = !active;
  if (!active) {
    return;
  }

  const targetSOC = Number(settings.targetSoc || 0);
  const currentLimit = Number(settings.maxCurrentA || 0);
  const estimatedPower = Number(storm.estimatedPowerWatts || Math.round(currentLimit * voltage));
  // Progress runs from the SOC at the start to the target; sessions started
  // before the start SOC was kept fall back to SOC over target.
  // A session that stops at a voltage shows the voltage, and its progress is
  // the time held at the goal.
  const targetVoltage = Number(storm.targetVoltage || 0);
  const holdSeconds = Number(storm.voltageHoldSeconds || 0);
  const startSOC = Number(storm.startSoc || 0);
  const progress = targetVoltage > 0
    ? holdSeconds > 0 ? Math.min(100, Number(storm.voltageHeldSeconds || 0) / holdSeconds * 100) : 0
    : startSOC > 0 && targetSOC > startSOC
      ? Math.min(100, Math.max(0, (currentSOC - startSOC) / (targetSOC - startSOC) * 100))
      : targetSOC > 0 ? Math.min(100, Math.max(0, currentSOC / targetSOC * 100)) : 0;
  const deadline = storm.deadline ? new Date(storm.deadline) : null;

  els.stormLiveCurrentSOC.textContent = targetVoltage > 0 ? `${fmt.format(voltage)} V` : `${fmt.format(currentSOC)}%`;
  els.stormLiveTargetSOC.textContent = targetVoltage > 0 ? `${fmt.format(targetVoltage)} V` : `${fmt.format(targetSOC)}%`;
  els.stormLiveLimit.textContent = `${fmt.format(currentLimit)} A`;
  // The estimate is current times battery voltage: what reaches the battery.
  // The grid supplies more, by the charger's losses.
  els.stormLivePower.textContent = estimatedPower > 0 ? t("about {power} W to the battery", { power: fmt.format(estimatedPower) }) : t("Power estimate unavailable");
  els.stormLiveRemaining.textContent = formatRemaining(storm);
  els.stormLiveDeadline.textContent = deadline && !Number.isNaN(deadline.getTime())
    ? t("until {time}", { time: deadline.toLocaleTimeString(dateLocale, { hour: "2-digit", minute: "2-digit" }) })
    : t("Safety timeout active");
  els.stormLiveProgress.style.width = `${progress}%`;
  els.stormLiveCancel.disabled = false;
  els.stormLiveCancel.textContent = t("Cancel & restore");
}

// formatRemaining renders the time left in the panel's language, such as
// "57 min 41 s".
function formatRemaining(storm) {
  const total = Number(storm.remainingSeconds);
  if (!Number.isFinite(total) || (total <= 0 && !storm.remaining)) {
    return "-";
  }
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) {
    return t("{h} h {m} min", { h, m });
  }
  if (m > 0) {
    return t("{m} min {s} s", { m, s });
  }
  return t("{s} s", { s });
}

function stormPhaseTitle(phase) {
  return t({
    idle: "Ready",
    completed: "Target reached",
    cancelled: "Cancelled and restored",
    timed_out: "Timed out and restored",
    error: "Stopped with an error",
    restoring: "Restoring previous settings",
  }[phase] || phase.replaceAll("_", " "));
}

// OUTAGE_REGIONS are the regions of each schedule source, from the service.
let OUTAGE_REGIONS = {};

// OUTAGE_QUEUE_TYPES, with the calendar and weather types, are the sources
// Settings edit: one of each; others in the configuration are kept.
const OUTAGE_QUEUE_TYPES = ["yasno", "outage_data_ua"];
const OUTAGE_WEATHER_TYPES = ["meteoalarm", "nws"];
let outageOtherSources = [];

// OUTAGE_OPTIONS are the countries a source serves and the sources of
// each, from the service.
let OUTAGE_OPTIONS = { countries: [], sources: {} };

async function fillOutages(outages, site) {
  try {
    // The options are for the settings, which a guest does not see.
    const response = isGuest() ? { ok: false } : await fetch("api/v1/outages/options");
    if (response.ok) {
      OUTAGE_OPTIONS = await response.json();
      OUTAGE_REGIONS = OUTAGE_OPTIONS.regions || {};
    }
  } catch {
    // The lists stay as they were.
  }
  const sources = outages.sources || [];
  const first = (types) => sources.find((s) => types.includes(s.type));
  const queue = first(OUTAGE_QUEUE_TYPES) || {};
  const ical = first(["ical"]) || {};
  const weather = first(OUTAGE_WEATHER_TYPES) || {};
  outageOtherSources = sources.filter((s) => s !== queue && s !== ical && s !== weather);
  els.outagesSource.value = queue.type || "";
  els.outagesGroup.value = queue.group || "";
  fillOutageRegions(queue.region ? `${queue.region}|${queue.dso || ""}` : "");
  els.outagesICalURL.value = ical.url || "";
  els.outagesICalKind.value = ical.kind || "planned";
  els.outagesWeather.value = weather.type || "";
  els.outagesWeatherSeverity.value = weather.minSeverity || "severe";
  els.siteLatitude.value = site.latitude ?? "";
  els.siteLongitude.value = site.longitude ?? "";
  // A queue schedule set before the country was asked for is Ukraine's.
  fillSiteCountry(site.country || (queue.type ? "UA" : ""));
  refreshChargeBasis();
}

// fillSiteCountry lists the countries a source serves, by name in the
// panel's language, and shows the sources of the one chosen.
function fillSiteCountry(selected) {
  const names = typeof Intl.DisplayNames === "function" ? new Intl.DisplayNames(dateLocale ? [dateLocale, "en"] : ["en"], { type: "region" }) : null;
  const name = (code) => names?.of(code) || code;
  const codes = [...new Set([...OUTAGE_OPTIONS.countries, ...(selected ? [selected] : [])])];
  codes.sort((a, b) => name(a).localeCompare(name(b), dateLocale));
  els.siteCountry.replaceChildren(new Option(t("Other country"), ""), ...codes.map((code) => new Option(name(code), code)));
  els.siteCountry.value = selected;
  showCountrySources();
}

function showCountrySources() {
  const options = OUTAGE_OPTIONS.sources[els.siteCountry.value] || {};
  els.outagesQueueRow.hidden = !options.queue;
  for (const option of els.outagesWeather.options) {
    option.hidden = option.value !== "" && !options[option.value];
  }
  if (els.outagesWeather.selectedOptions[0]?.hidden) {
    els.outagesWeather.value = "";
  }
  els.outagesWeatherRow.hidden = !options.meteoalarm && !options.nws;
  showSiteNeeds();
}

// showSiteNeeds says when weather warnings wait for the coordinates, and
// asks for the other coordinate when only one is given. Saving is never
// held up by a weather source without them.
function showSiteNeeds() {
  const lat = els.siteLatitude.value !== "", lon = els.siteLongitude.value !== "";
  els.siteLatitude.required = lon;
  els.siteLongitude.required = lat;
  els.outagesWeatherSite.hidden = els.outagesWeatherRow.hidden || !els.outagesWeather.value || (lat && lon);
}

els.siteCountry?.addEventListener("change", showCountrySources);
for (const input of [els.siteLatitude, els.siteLongitude, els.outagesWeather]) {
  input?.addEventListener("input", showSiteNeeds);
  input?.addEventListener("change", showSiteNeeds);
}

// fillOutageRegions lists the regions of the chosen source; a region is
// its id and its operator's id.
function fillOutageRegions(selected) {
  const regions = OUTAGE_REGIONS[els.outagesSource.value] || [];
  els.outagesRegion.replaceChildren(...regions.map((r) => new Option(r.name, `${r.id}|${r.dso || ""}`)));
  if (selected && !regions.some((r) => `${r.id}|${r.dso || ""}` === selected)) {
    els.outagesRegion.append(new Option(selected.replace(/\|$/, ""), selected));
  }
  if (selected) els.outagesRegion.value = selected;
  els.outagesRegion.disabled = els.outagesGroup.disabled = !els.outagesSource.value;
}

els.outagesSource?.addEventListener("change", () => fillOutageRegions(""));
function collectOutages() {
  const sources = [];
  if (els.outagesSource.value && !els.outagesQueueRow.hidden) {
    const [region, dso] = els.outagesRegion.value.split("|");
    sources.push({ type: els.outagesSource.value, region, dso: dso || undefined, group: els.outagesGroup.value.trim() });
  }
  if (els.outagesICalURL.value.trim()) {
    sources.push({ type: "ical", url: els.outagesICalURL.value.trim(), kind: els.outagesICalKind.value === "planned" ? undefined : els.outagesICalKind.value });
  }
  if (els.outagesWeather.value && !els.outagesWeatherRow.hidden) {
    sources.push({
      type: els.outagesWeather.value,
      minSeverity: els.outagesWeatherSeverity.value === "severe" ? undefined : els.outagesWeatherSeverity.value,
      language: window.HelioDashI18n?.lang || undefined,
    });
  }
  return { sources: [...sources, ...outageOtherSources] };
}

function collectSite() {
  const latitude = els.siteLatitude.value === "" ? undefined : Number(els.siteLatitude.value);
  const longitude = els.siteLongitude.value === "" ? undefined : Number(els.siteLongitude.value);
  return { country: els.siteCountry.value || undefined, latitude, longitude };
}

// NO_SITE is the error of a weather source without the coordinates.
const NO_SITE = "needs the station's latitude and longitude";

// OUTAGE_STATUS describe a day without a schedule of outages.
const OUTAGE_STATUS = {
  no_outages: "No outages planned",
  waiting: "Schedule not out yet",
  emergency: "Emergency outages instead of the schedule",
};

let outageTimer = null;

// loadOutages shows the schedule, read again each minute.
async function loadOutages() {
  window.clearTimeout(outageTimer);
  outageTimer = window.setTimeout(loadOutages, 60000);
  try {
    const response = await fetch("api/v1/outages");
    if (!response.ok) return;
    renderOutages(await response.json());
  } catch {
    // Shown again with the next read.
  }
}

// outagesRead is the schedule as last read, null before the first time.
let outagesRead = null;

// outagesShown tells whether there is something for the card: without a
// schedule it is there while the power is out, for when it comes back.
function outagesShown() {
  return Boolean(outagesRead) && (outagesRead.configured || gridState().state === "off");
}

function renderOutages(overview) {
  outagesRead = overview;
  els.outagePanel.hidden = !outagesShown();
  if (els.outagePanel.hidden) {
    return;
  }
  const now = Date.now();
  const time = (v) => new Date(v).toLocaleTimeString(dateLocale, { hour: "2-digit", minute: "2-digit" });
  const when = (v) => {
    const d = new Date(v);
    const sameDay = d.toDateString() === new Date(now).toDateString();
    return sameDay ? time(v) : d.toLocaleString(dateLocale, { weekday: "short", hour: "2-digit", minute: "2-digit" });
  };
  // Planned outages that touch are one, as across midnight.
  const planned = [];
  for (const ev of overview.events.filter((e) => e.kind === "planned")) {
    const last = planned[planned.length - 1];
    if (last && Date.parse(last.end) >= Date.parse(ev.start)) {
      if (Date.parse(ev.end) > Date.parse(last.end)) last.end = ev.end;
    } else {
      planned.push({ ...ev });
    }
  }
  const current = planned.find((o) => Date.parse(o.start) <= now && now < Date.parse(o.end));
  const next = planned.find((o) => Date.parse(o.start) > now);
  const queues = overview.sources.filter((s) => s.type === "yasno" || s.type === "outage_data_ua");
  els.outageGroup.textContent = queues.map((s) => (s.group ? t("queue {group}", { group: s.group }) : s.name)).join(", ");
  const fetched = overview.sources.some((s) => s.fetchedAt);
  const failed = overview.sources.find((s) => s.error);
  const expected = overview.expected || null;
  scheduleShown = { configured: overview.configured, expected, fetched, error: failed ? t(failed.error) : "", current, next, when };
  renderOutageSummary();
  els.outageDays.replaceChildren(...(fetched ? overview.days.map((day) => outageDay(day, now, time)) : []));
  // While the power is out, the battery is to last until it is expected.
  outageShown = expected && Date.parse(expected.until) > now
    ? { outage: { end: expected.until }, ongoing: true }
    : { outage: current || next, ongoing: Boolean(current) };
  renderOutageBattery();
  els.outageWarnings.replaceChildren(...overview.events.filter((e) => e.kind === "weather").map((w) => {
    const item = document.createElement("li");
    item.className = `outage-warning ${w.severity || ""}`;
    item.textContent = `${w.title} · ${when(w.start)}–${when(w.end)}`;
    item.title = w.source || "";
    return item;
  }));
  // The source is named only when there are more than one.
  const named = (s, text) => (overview.sources.length > 1 ? `${s.name}: ${text}` : text);
  const notes = overview.sources.flatMap((s) => [
    s.notice ? named(s, s.notice) : "",
    s.error && s.fetchedAt ? t("{source}: last read failed: {error}", { source: s.name, error: s.error }) : "",
    // A weather source waiting for the coordinates, beside sources that read.
    s.error === NO_SITE && fetched ? `${s.name}: ${t(NO_SITE)}` : "",
  ]).filter(Boolean);
  els.outageNotice.hidden = !notes.length;
  els.outageNotice.querySelector("summary").textContent = notes.join(" · ");
}

// scheduleShown is what the schedule says now, kept so that the summary
// follows each status read, which brings whether the grid is there.
let scheduleShown = null;

// gridState is whether the grid is there by the inverters' voltage: "on",
// "off" or "" when not known, and since when, or null.
function gridState() {
  const system = metricIndex(latestStatus?.system || []);
  const state = system.grid_available?.rendered || "";
  const since = system.grid_changed ? Date.parse(system.grid_changed.rendered) : NaN;
  return { state, since: Number.isNaN(since) ? null : since };
}

// clockTime is a time of day: as it is today, after "tomorrow" or
// "yesterday", and after the weekday further off.
function clockTime(ms) {
  const d = new Date(ms);
  const time = d.toLocaleTimeString(dateLocale, { hour: "2-digit", minute: "2-digit" });
  const day = (offset) => {
    const other = new Date();
    other.setDate(other.getDate() + offset);
    return d.toDateString() === other.toDateString();
  };
  if (day(0)) return time;
  if (day(1)) return t("tomorrow {time}", { time });
  if (day(-1)) return t("yesterday {time}", { time });
  return d.toLocaleString(dateLocale, { weekday: "short", hour: "2-digit", minute: "2-digit" });
}

// renderOutageSummary says whether the power is on, by the inverters, next
// to what the schedule says; without the inverters' voltage, the schedule
// alone.
function renderOutageSummary() {
  if (!scheduleShown) {
    return;
  }
  const { configured, expected, fetched, error, current, next, when } = scheduleShown;
  const grid = gridState();
  const expectedForm = document.getElementById("outage-expected");
  expectedForm.hidden = grid.state !== "off" || isGuest();
  document.getElementById("outage-expected-clear").hidden = !expected?.entered;
  const scheduleText = !fetched
    ? (error ? t("Schedule unavailable: {error}", { error }) : t("Loading…"))
    : current
      ? t("Outage now, until {end}", { end: when(current.end) })
      : next
        ? t("Power on; next outage {start}–{end}", { start: when(next.start), end: when(next.end) })
        : t("Power on; no more outages in the schedule");
  let text = scheduleText;
  let bad = Boolean(current);
  // The sentence over the System tab says that the power is off and since
  // when; the card sets it against the schedule only.
  if (grid.state === "off" && fetched) {
    bad = true;
    text = current
      ? t("Outage by the schedule, until {end}", { end: when(current.end) })
      : `${t("This outage is not in the schedule")}${next ? ` · ${t("next outage {start}–{end}", { start: when(next.start), end: when(next.end) })}` : ""}`;
  } else if (grid.state === "on" && fetched && current) {
    bad = false;
    text = t("Power on, though the schedule has an outage until {end}", { end: when(current.end) });
  }
  if (grid.state === "off" && expected) {
    const past = Date.parse(expected.until) <= Date.now();
    if (expected.entered) {
      text = t(past ? "The power was expected by {time} and is not back" : "The power is expected by {time}", { time: when(expected.until) })
        + (expected.reason ? ` · ${expected.reason}` : "");
    } else if (past) {
      text = t("By the schedule the power was due at {time}", { time: when(expected.until) });
    }
  } else if (!configured) {
    text = grid.state === "off" ? t("No power.") : t("Power on.");
    bad = grid.state === "off";
  }
  els.outageSummary.className = `outage-summary ${bad ? "bad" : ""}`;
  els.outageSummary.textContent = text;
}

// saveExpected sends when the power comes back; an empty text forgets it.
async function saveExpected(text) {
  const result = document.getElementById("outage-expected-result");
  try {
    const response = await fetch("api/v1/outages/expected", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ text }),
    });
    const answer = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(t(answer.error) || t("Request failed: {status}", { status: response.status }));
    result.textContent = "";
    document.getElementById("outage-expected-text").value = "";
    document.getElementById("outage-expected").open = false;
    loadOutages();
  } catch (error) {
    result.textContent = error.message;
  }
}

document.getElementById("outage-expected-save")?.addEventListener("click", () => {
  const field = document.getElementById("outage-expected-text");
  if (field.value.trim()) saveExpected(field.value);
  else field.focus();
});
document.getElementById("outage-expected-clear")?.addEventListener("click", () => saveExpected(""));

// renderSystemHeadline sums up the System view in a sentence: whether the
// power is on and how the battery is doing.
function renderSystemHeadline(systemMetrics) {
  const el = els.systemHeadline;
  if (!el) {
    return;
  }
  const grid = gridState();
  const parts = [];
  if (grid.state === "off") {
    parts.push(grid.since
      ? t("No power since {since}, for {duration}.", { since: clockTime(grid.since), duration: formatMinutes((Date.now() - grid.since) / 60000) })
      : t("No power."));
  } else if (grid.state === "on") {
    parts.push(t("Power on."));
  }
  if (systemMetrics.battery_soc) {
    const soc = `${Math.round(numericValue(systemMetrics.battery_soc))}%`;
    const power = systemMetrics.battery_power
      ? numericValue(systemMetrics.battery_power)
      : numericValue(systemMetrics.battery_current) * numericValue(systemMetrics.battery_voltage);
    if (systemMetrics.battery_time_to_full) {
      parts.push(t("Battery {soc}, full in {time}.", { soc, time: formatMinutes(numericValue(systemMetrics.battery_time_to_full)) }));
    } else if (power < -10) {
      parts.push(t("Battery {soc}, charging.", { soc }));
    } else if (power > 10 && systemMetrics.battery_runtime) {
      const minutes = numericValue(systemMetrics.battery_runtime);
      parts.push(minutes > 48 * 60
        ? t("Battery {soc}, lasts ≈ {time}.", { soc, time: formatMinutes(minutes) })
        : t("Battery {soc}, lasts until ≈ {time}.", { soc, time: clockTime(Date.now() + minutes * 60000) }));
    } else {
      parts.push(t("Battery {soc}.", { soc }));
    }
  }
  el.hidden = !parts.length;
  el.textContent = parts.join(" ");
  el.title = batteryRuntimeTitle(systemMetrics);
  el.classList.toggle("bad", grid.state === "off");
}

let outageBatteryShort = false;

// outageShown is the outage the card is about, kept so that the battery
// line follows each status read, not only each read of the schedule: the
// first schedule may come before the first status.
let outageShown = null;

function renderOutageBattery() {
  if (!outageShown) {
    return;
  }
  const { outage, ongoing } = outageShown;
  els.outageBattery.textContent = outageBatteryText(outage, ongoing ? Date.now() : null);
  els.outageBattery.className = `outage-battery ${outageBatteryShort ? "short" : ""}`;
}

// outageBatteryText says whether the battery lasts through an outage, at
// the load of the last half hour, and the plan to charge before it.
function outageBatteryText(outage, since) {
  outageBatteryShort = false;
  if (!outage) {
    return "";
  }
  const system = metricIndex(latestStatus?.system || []);
  const parts = [];
  const plan = latestStatus?.stormCharge?.beforeOutage;
  if (plan?.enabled && plan.plannedStart && !plan.waiting && !since) {
    parts.push(t("Charging to {target}% from {start}", { target: plan.targetSoc, start: planTime(plan.plannedStart) }));
  }
  if (system.battery_runtime) {
    const runtime = numericValue(system.battery_runtime);
    const minutes = (Date.parse(outage.end) - (since ?? Date.parse(outage.start))) / 60000;
    outageBatteryShort = runtime < minutes;
    // The outage first, then what the battery gives at the present load.
    const vars = { runtime: formatMinutes(runtime), outage: formatMinutes(minutes) };
    const key = since
      ? (outageBatteryShort ? "{outage} of the outage left: the battery may run out, it lasts ≈ {runtime} at the present load" : "{outage} of the outage left: the battery lasts it, ≈ {runtime} at the present load")
      : (outageBatteryShort ? "An outage of {outage}: the battery may run out, it lasts ≈ {runtime} at the present load" : "An outage of {outage}: the battery lasts it, ≈ {runtime} at the present load");
    parts.push(t(key, vars));
  }
  return parts.join(" · ");
}

// outageDay draws a day as a bar of 24 hours with its outages.
function outageDay(day, now, time) {
  // The day is the operator's, which may differ from the browser's.
  const start = Date.parse(day.start);
  const span = Date.parse(day.end) - start;
  const row = document.createElement("div");
  row.className = "outage-day";
  const label = document.createElement("span");
  label.className = "outage-day-label";
  label.textContent = new Date(`${day.date}T12:00:00`).toLocaleDateString(dateLocale, { weekday: "short", day: "numeric", month: "short" });
  const bar = document.createElement("div");
  bar.className = "outage-bar";
  const pos = (v) => `${Math.min(100, Math.max(0, (Date.parse(v) - start) / span * 100)).toFixed(2)}%`;
  for (const o of day.outages) {
    const seg = document.createElement("span");
    seg.className = `outage-seg ${o.kind === "possible" ? "possible" : ""}`;
    seg.style.left = pos(o.start);
    seg.style.width = `calc(${pos(o.end)} - ${pos(o.start)})`;
    seg.title = `${time(o.start)}–${time(o.end)}${o.kind === "possible" ? ` (${t("possible")})` : ""}${o.title ? ` · ${o.title}` : ""}`;
    bar.append(seg);
  }
  if (now >= start && now < start + span) {
    const mark = document.createElement("span");
    mark.className = "outage-now";
    mark.style.left = pos(new Date(now).toISOString());
    bar.append(mark);
  }
  for (const h of [6, 12, 18]) {
    const tick = document.createElement("span");
    tick.className = "outage-tick";
    tick.style.left = pos(new Date(start + h * 3600 * 1000).toISOString());
    tick.textContent = String(h);
    bar.append(tick);
  }
  const text = document.createElement("span");
  const listed = day.outages.filter((o) => o.kind === "planned");
  text.className = `outage-day-text ${listed.length ? "listed" : ""}`;
  text.textContent = day.status && day.status !== "schedule" && !listed.length
    ? t(OUTAGE_STATUS[day.status] || day.status)
    : listed.length ? listed.map((o) => `${time(o.start)}–${time(o.end)}${o.title ? ` ${o.title}` : ""}`).join(", ") : t("No outages planned");
  row.append(label, bar, text);
  return row;
}

function counterMode() {
  return els.systemBatteryMode.value === "counter";
}

// showBatteryCounterFields shows the counter's full condition in the
// counter mode; the current's hint is 2% of the capacity.
function showBatteryCounterFields() {
  els.systemBatteryCounterFields.hidden = !counterMode();
  const capacity = Number(els.systemBatteryCapacity.value) || 0;
  els.systemBatteryFullCurrent.placeholder = capacity ? String(Math.round(capacity * 0.02 * 10) / 10) : "2% of the capacity";
}

els.systemBatteryMode?.addEventListener("change", showBatteryCounterFields);
els.systemBatteryCapacity?.addEventListener("input", showBatteryCounterFields);

// NOTIFY_CHANNELS name the channels of the notifications.
const NOTIFY_CHANNELS = { telegram: "Telegram", webhook: "Webhook" };
const notifyEl = (id) => document.getElementById(`notify-${id}`);
const notifyKinds = () => [...notifyEl("kinds").querySelectorAll("input")];

function fillNotifications(n) {
  const telegram = n.telegram || {}, webhook = n.webhook || {};
  for (const input of notifyKinds()) {
    input.checked = !(n.skip || []).includes(input.value);
  }
  notifyEl("low-soc").value = n.lowSoc || "";
  // Until it is saved, the messages' language is the panel's.
  notifyEl("language").value = n.language || window.HelioDashI18n?.lang || "en";
  notifyEl("telegram-token").value = telegram.token || "";
  notifyEl("telegram-chat").value = "";
  notifyEl("chats-note").textContent = "";
  notifyEl("chats").replaceChildren();
  // chatId is the only chat of a configuration from 0.15.0.
  const chats = telegram.chats || [];
  if (telegram.chatId && !chats.some((chat) => chat.id === telegram.chatId)) showChat({ id: telegram.chatId }, true);
  for (const chat of chats) showChat(chat, true);
  notifyEl("webhook-url").value = webhook.url || "";
  notifyEl("webhook-format").value = webhook.url ? webhook.format || "json" : "ntfy";
  notifyEl("webhook-token").value = webhook.token || "";
  loadNotificationStatus();
}

const shownChats = () => [...notifyEl("chats").querySelectorAll("input")];

// showChat lists a chat the bot can write to, once, and learns its name.
function showChat(chat, checked) {
  let input = shownChats().find((shown) => shown.value === chat.id);
  if (!input) {
    const label = document.createElement("label");
    input = document.createElement("input");
    input.type = "checkbox";
    input.value = chat.id;
    input.checked = checked;
    label.className = "notify-chat";
    label.append(input, document.createElement("span"));
    notifyEl("chats").append(label);
  }
  if (chat.name) input.dataset.name = chat.name;
  input.nextElementSibling.textContent = input.dataset.name ? `${input.dataset.name} (${chat.id})` : chat.id;
}

// chosenChats returns the ticked chats and the one typed in.
function chosenChats() {
  const chats = shownChats().filter((input) => input.checked)
    .map((input) => ({ id: input.value, name: input.dataset.name || undefined }));
  const typed = notifyEl("telegram-chat").value.trim();
  if (typed && !chats.some((chat) => chat.id === typed)) chats.push({ id: typed });
  return chats.length ? chats : undefined;
}

// notifyChannelName is "Telegram, Olena" for a chat, "Webhook" otherwise.
const notifyChannelName = (c) => [t(NOTIFY_CHANNELS[c.channel]), c.recipient].filter(Boolean).join(", ");

function collectNotifications() {
  const value = (id) => notifyEl(id).value.trim();
  const skip = notifyKinds().filter((input) => !input.checked).map((input) => input.value);
  const url = value("webhook-url");
  return {
    language: value("language"),
    skip: skip.length ? skip : undefined,
    lowSoc: Number(value("low-soc")) || undefined,
    telegram: { token: value("telegram-token") || undefined, chats: chosenChats() },
    webhook: url ? { url, format: value("webhook-format"), token: value("webhook-token") || undefined } : {},
  };
}

// loadNotificationStatus shows when each saved channel last sent a message.
async function loadNotificationStatus() {
  if (isGuest()) return;
  try {
    const response = await fetch("api/v1/notifications");
    if (!response.ok) return;
    const { channels } = await response.json();
    notifyEl("status").replaceChildren(...channels.map((c) => {
      const item = document.createElement("li");
      item.textContent = [
        `${notifyChannelName(c)}: ${c.lastSent
          ? t("last sent {time}", { time: new Date(c.lastSent).toLocaleString(dateLocale) }) : t("nothing sent yet")}`,
        c.pending ? t("waiting: {n}", { n: c.pending }) : "",
        c.error ? t("error: {error}", { error: t(c.error) }) : "",
      ].filter(Boolean).join("; ");
      return item;
    }));
  } catch {
    // The status is an extra.
  }
}

// postNotifications sends what is entered, saved or not, to path and
// returns the answer.
async function postNotifications(path) {
  const response = await fetch(`api/v1/notifications/${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(collectNotifications()),
  });
  const answer = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(t(answer.error) || t("Request failed: {status}", { status: response.status }));
  return answer;
}

notifyEl("test")?.addEventListener("click", async (event) => {
  const button = event.currentTarget, result = notifyEl("result");
  button.disabled = true;
  result.textContent = t("Sending…");
  try {
    const { channels } = await postNotifications("test");
    result.textContent = channels.map((c) => `${notifyChannelName(c)}: ${c.error ? t("error: {error}", { error: t(c.error) }) : t("sent")}`).join("; ");
  } catch (error) {
    result.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

notifyEl("find-chat")?.addEventListener("click", async (event) => {
  const button = event.currentTarget, note = notifyEl("chats-note");
  button.disabled = true;
  try {
    const { chats } = await postNotifications("telegram/chats");
    // The only one is surely the owner's own.
    const only = chats.length === 1 && !shownChats().length;
    for (const chat of chats) showChat(chat, only);
    note.textContent = chats.length ? t("Tick the chats to write to, then save. Someone is missing? Let them write to the bot and search again.")
      : t("The bot has no messages yet: write to it and try again.");
  } catch (error) {
    note.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

// fillTariff shows the tariff; the night hours are whole hours or none.
function fillTariff(tariff) {
  const hours = ["", ...Array.from({ length: 24 }, (_, h) => `${String(h).padStart(2, "0")}:00`)];
  for (const [select, value] of [[els.tariffNightStart, tariff.nightStart], [els.tariffNightEnd, tariff.nightEnd]]) {
    select.replaceChildren(...hours.map((hour) => new Option(hour || t("None"), hour)));
    select.value = value || "";
  }
  els.tariffCurrency.value = tariff.currency || "";
  els.tariffDayPrice.value = tariff.dayPrice || "";
  els.tariffNightPrice.value = tariff.nightPrice || "";
}

function collectTariff() {
  const dayPrice = Number(els.tariffDayPrice.value) || 0;
  if (!dayPrice) {
    return {};
  }
  const night = els.tariffNightStart.value && els.tariffNightEnd.value;
  return {
    currency: els.tariffCurrency.value.trim() || undefined,
    dayPrice,
    nightPrice: night ? Number(els.tariffNightPrice.value) || undefined : undefined,
    nightStart: night ? els.tariffNightStart.value : undefined,
    nightEnd: night ? els.tariffNightEnd.value : undefined,
  };
}

// The drift limit when the configuration sets none, as in the service.
const defaultClockMaxDriftSeconds = 30;

function clockMaxDriftSeconds(value) {
  if (!value || value === "0s") {
    return defaultClockMaxDriftSeconds;
  }
  return Math.round(durationToMinutes(value) * 60);
}

// collectClockSync leaves the default limit out, so the YAML keeps no
// clock_sync section until it differs from the defaults.
function collectClockSync() {
  const seconds = Number(els.clockSyncMaxDrift.value);
  return {
    auto: els.clockSyncAuto.checked || undefined,
    maxDrift: seconds && seconds !== defaultClockMaxDriftSeconds ? `${seconds}s` : undefined,
  };
}

// refreshClockSection shows the correction of the clocks where a device has
// a clock, or where it is on.
function refreshClockSection() {
  const clocks = (latestStatus?.devices || []).some((device) => (device.features || []).includes("clock"));
  document.getElementById("clock-sync-section").hidden = !clocks && !els.clockSyncAuto.checked;
}

function durationToMinutes(value) {
  const input = String(value).trim();
  const segment = /([0-9.]+)(ms|h|m|s)/g;
  const factors = { ms: 1 / 60000, s: 1 / 60, m: 1, h: 60 };
  let total = 0;
  let cursor = 0;
  let match;
  while ((match = segment.exec(input)) !== null) {
    if (match.index !== cursor) {
      return 240;
    }
    total += Number(match[1]) * factors[match[2]];
    cursor = segment.lastIndex;
  }
  return cursor === input.length && cursor > 0 ? total : 240;
}

function updateStormPowerPreview() {
  if (!els.stormPowerPreview) {
    return;
  }
  const current = Number(els.stormMaxCurrent.value || 0);
  const voltage = Number(latestStatus?.stormCharge?.batteryVoltage || 0);
  const watts = Math.round(current * voltage);
  els.stormPowerPreview.textContent = voltage > 0 ? `${fmt.format(watts)} W` : "-";
  els.stormPowerDetail.textContent = voltage > 0
    ? t("{current} A × {voltage} V; actual power is controlled by the inverter and BMS.", { current: fmt.format(current), voltage: fmt.format(voltage) })
    : t("Calculated from live battery voltage.");
}

// stormFormChanged is set while the storm charge fields hold values not
// yet saved, so that the status reads do not put the saved ones back.
let stormFormChanged = false;

async function saveStormChargeSettings() {
  if (!els.stormChargeForm.reportValidity()) {
    return;
  }
  try {
    await fetchJSON("api/v1/storm-charge/settings", { method: "PUT", body: JSON.stringify(stormChargePayload()) });
    stormFormChanged = false;
    els.stormChargeSave.disabled = true;
    els.stormChargeResult.textContent = t("Saved.");
  } catch (error) {
    els.stormChargeResult.textContent = error.message;
  }
}

function stormChargePayload() {
  return {
    targetSoc: Number(els.stormTargetSOC.value),
    maxCurrentA: Number(els.stormMaxCurrent.value),
    timeout: `${Number(els.stormTimeoutMinutes.value)}m`,
  };
}

async function startStormCharge(event) {
  event.preventDefault();
  const payload = stormChargePayload();
  const watts = Math.round(payload.maxCurrentA * Number(latestStatus?.stormCharge?.batteryVoltage || 0));
  const message = t("Start storm charge to {soc}% with a {current} A limit (about {watts} W)? The load will temporarily move to utility.", { soc: payload.targetSoc, current: payload.maxCurrentA, watts });
  if (!window.confirm(message)) {
    return;
  }
  els.stormChargeResult.textContent = t("Starting and saving previous settings...");
  try {
    await fetchJSON("api/v1/storm-charge/start", { method: "POST", body: JSON.stringify(payload) });
    // Starting saves the values too.
    stormFormChanged = false;
    els.stormChargeResult.textContent = t("Storm charge started.");
    await loadStatus({ forceControls: true });
  } catch (error) {
    els.stormChargeResult.textContent = error.message;
  }
}

async function cancelStormCharge() {
  if (!window.confirm(t("Cancel storm charge and restore all previous inverter settings now?"))) {
    return;
  }
  els.stormChargeResult.textContent = t("Cancelling and restoring settings...");
  if (els.stormLiveCancel) {
    els.stormLiveCancel.disabled = true;
    els.stormLiveCancel.textContent = t("Cancelling...");
  }
  try {
    await fetchJSON("api/v1/storm-charge/cancel", { method: "POST" });
    els.stormChargeResult.textContent = t("Storm charge cancelled; previous settings restored.");
    await loadStatus({ forceControls: true });
  } catch (error) {
    els.stormChargeResult.textContent = error.message;
    if (els.stormLiveCancel) {
      els.stormLiveCancel.disabled = false;
      els.stormLiveCancel.textContent = t("Retry cancel");
      els.stormLiveCancel.title = error.message;
    }
  }
}

// renderHeader shows the system summary and the state of the services. The
// modbus pill covers every device: how many are connected, and the failing
// ones in its tooltip.
function renderHeader(status, systemMetrics) {
  const devices = stationDevices(status);
  const soc = valueText(systemMetrics.battery_soc);
  const load = valueText(systemMetrics.load_power);
  const pv = valueText(systemMetrics.pv_power);

  els.deviceTitle.textContent = devices.length > 1 ? t("System") : status.device?.name || "HelioDash";
  els.summary.textContent = t(devices.length === 1
    ? "{count} device · SOC {soc} · Load {load} · PV {pv}"
    : "{count} devices · SOC {soc} · Load {load} · PV {pv}", { count: devices.length, soc, load, pv });

  renderBuildVersion(status.build);
  updateSourceLinks(status.build);

  // One row per device (its Modbus link) and per process-wide service. A
  // service turned off in the settings, such as MQTT without a broker, is
  // shown in grey and is no problem.
  const serviceRow = (svc, name) => {
    const off = svc?.status === "disabled";
    const ok = Boolean(svc?.connected);
    return {
      ok, off, name,
      state: t(svc?.status || "unknown"),
      error: ok || off ? "" : svc?.lastError || "",
    };
  };
  const rows = (status.devices || []).map((device) => serviceRow(device.service, deviceLabel(device)));
  Object.values(status.service || {})
    .filter((svc) => svc.name !== "modbus")
    .sort((a, b) => a.name.localeCompare(b.name))
    .forEach((svc) => rows.push(serviceRow(svc, { mqtt: "MQTT", web: t("Web panel") }[svc.name] || svc.name)));

  const failing = rows.filter((row) => !row.ok && !row.off).length;
  els.topStatus.classList.toggle("bad", failing > 0);
  els.topStatusText.textContent = failing
    ? t(failing === 1 ? "{count} problem" : "{count} problems", { count: failing })
    : t("All connected");
  els.topStatus.querySelector("summary").setAttribute("aria-label", t("Service status: {state}", { state: els.topStatusText.textContent }));
  els.topStatusList.replaceChildren(...rows.map((row) => {
    const item = document.createElement("div");
    item.className = `status-row ${row.ok ? "ok" : row.off ? "off" : "bad"}`;
    item.innerHTML = `<span class="status-dot" aria-hidden="true"></span><span>${escapeHTML(row.name)}</span><span>${escapeHTML(row.state)}</span>`;
    if (row.error) {
      const error = document.createElement("small");
      error.textContent = row.error;
      item.append(error);
    }
    return item;
  }));
}

// FLOW_ICONS are the outline icons of the energy flow nodes.
const FLOW_ICONS = {
  solar: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  grid: '<path d="M8 2l-3 20M16 2l3 20M6 8h12M5 14h14M12 2v20"/>',
  load: '<path d="M3 11l9-7 9 7v9a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z"/>',
};

function flowIcon(name) {
  return `<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${FLOW_ICONS[name]}</svg>`;
}

// formatMinutes shows a duration in minutes as hours and minutes.
function formatMinutes(minutes) {
  const total = Math.max(0, Math.round(minutes));
  const hours = Math.floor(total / 60);
  if (hours >= 48) {
    return t("{days} d {hours} h", { days: Math.floor(hours / 24), hours: hours % 24 });
  }
  return hours ? t("{hours} h {minutes} min", { hours, minutes: total % 60 }) : t("{minutes} min", { minutes: total });
}

// batteryRuntimeText is how long an idle battery would carry the load
// without the grid. While the battery charges or discharges, the headline
// says how long it takes or lasts.
function batteryRuntimeText(systemMetrics, idle) {
  if (!idle || !systemMetrics.battery_runtime || systemMetrics.battery_time_to_full) {
    return "";
  }
  return t("Without the grid ≈ {time}", { time: formatMinutes(numericValue(systemMetrics.battery_runtime)) });
}

function batteryRuntimeTitle(systemMetrics) {
  const parts = [];
  if (systemMetrics.battery_runtime) {
    parts.push(t("On battery at the load of the last 30 minutes: {time} down to the reserve", { time: formatMinutes(numericValue(systemMetrics.battery_runtime)) }));
  }
  if (systemMetrics.battery_usable_energy) {
    parts.push(t("Usable energy above the reserve: {energy}", { energy: valueText(systemMetrics.battery_usable_energy) }));
  }
  return parts.join("\n");
}

// SOC_RING is the length of the battery node's ring (radius 52).
const SOC_RING = 2 * Math.PI * 52;

// renderPowerOverview draws the energy flows of the whole system: solar,
// grid, load and battery around a hub, a moving line for each flow. It
// uses the canonical sign convention: battery power is positive while
// discharging and grid power positive while importing. The
// diagram is rebuilt only when the flows change, so the lines keep moving
// smoothly; otherwise only its values are updated.
function renderPowerOverview(systemMetrics) {
  const gridPower = numericValue(systemMetrics.grid_power);
  const batterySigned = systemMetrics.battery_power
    ? numericValue(systemMetrics.battery_power)
    : numericValue(systemMetrics.battery_current) * numericValue(systemMetrics.battery_voltage);
  const gridImport = gridPower > 20;
  const gridExport = gridPower < -20;
  const discharging = batterySigned > 10;
  const charging = batterySigned < -10;
  const solarActive = numericValue(systemMetrics.pv_power) > 20;
  const loadActive = numericValue(systemMetrics.load_power) > 10;

  // Each path runs in the direction energy flows by default: into the hub
  // from solar, grid and battery, out of it to the load.
  const flows = [
    { name: "solar", d: "M280 52 V190", active: solarActive },
    { name: "grid", d: "M120 190 H280", active: gridImport || gridExport, reverse: gridExport },
    { name: "load", d: "M280 190 H440", active: loadActive },
    { name: "battery", d: "M280 324 V190", active: charging || discharging, reverse: charging },
  ];
  // Whether the grid is there, by the inverters' voltage.
  const gridOff = systemMetrics.grid_available?.rendered === "off";
  const key = `${document.documentElement.lang}|${gridOff ? 1 : 0}|${flows.map((flow) => `${flow.active ? 1 : 0}${flow.reverse ? 1 : 0}`).join("")}`;

  if (els.powerOverview.dataset.key !== key) {
    els.powerOverview.dataset.key = key;
    const node = (name, label) => `
      <div class="flow-node ${name}${flows.find((flow) => flow.name === name).active ? " active" : ""}${name === "grid" && gridOff ? " off" : ""}">
        ${flowIcon(name)}
        <strong data-flow="${name}"></strong>
        <span>${escapeHTML(t(label))}</span>
      </div>`;
    els.powerOverview.innerHTML = `
      <section class="panel flow-panel">
        <div class="panel-header">
          <h2>${escapeHTML(t("Energy flows"))}</h2>
          <div class="chip-row">
            <span class="chip">${escapeHTML(t(gridImport ? "Grid Active" : "Inverter Active"))}</span>
            <span class="chip ${discharging || charging ? "chip-battery" : ""}">${escapeHTML(t(discharging ? "Battery discharging" : charging ? "Battery charging" : "Battery idle"))}</span>
            <span class="chip" data-flow="runtime" hidden></span>
          </div>
        </div>
        <div class="flow-map">
          <svg class="flow-lines" viewBox="0 0 560 380" preserveAspectRatio="none" aria-hidden="true">
            ${flows.map((flow) => `<path class="flow-base" d="${flow.d}"></path>`).join("")}
            ${flows.filter((flow) => flow.active).map((flow) => `<path class="flow-line ${flow.name}${flow.reverse ? " reverse" : ""}" d="${flow.d}"></path>`).join("")}
          </svg>
          <span class="flow-hub" aria-hidden="true"></span>
          ${node("solar", "Solar")}
          ${node("grid", "Grid")}
          ${node("load", "Consumption")}
          <div class="flow-node battery${charging || discharging ? " active" : ""}">
            <svg class="soc-ring" viewBox="0 0 112 112" aria-hidden="true">
              <circle class="soc-track" cx="56" cy="56" r="52"></circle>
              <circle class="soc-fill" cx="56" cy="56" r="52" transform="rotate(-90 56 56)"></circle>
            </svg>
            <strong data-flow="soc"></strong>
            <em data-flow="battery"></em>
            <span>${escapeHTML(t("Battery"))}</span>
          </div>
        </div>
      </section>
    `;
  }

  const set = (name, text) => {
    els.powerOverview.querySelector(`[data-flow="${name}"]`).textContent = text;
  };
  set("solar", valueText(systemMetrics.pv_power));
  set("grid", gridOff ? t("none") : valueText(systemMetrics.grid_power));
  set("load", valueText(systemMetrics.load_power));
  const counter = latestStatus?.batteryCounter;
  const socText = `${counter?.approximate ? "≈ " : ""}${valueText(systemMetrics.battery_soc)}`;
  set("soc", socText);
  const socValue = els.powerOverview.querySelector('[data-flow="soc"]');
  // Longer than "100 %" it would reach the ring.
  socValue.classList.toggle("long", socText.length > 5);
  socValue.title = counter
    ? t(counter.approximate ? "Counted: {ah} of {capacity} Ah, approximate until the next full charge" : "Counted: {ah} of {capacity} Ah", { ah: counter.ah, capacity: counter.capacityAh })
    : "";
  set("battery", `${fmt.format(Math.round(Math.abs(batterySigned)))} W`);
  const runtime = els.powerOverview.querySelector('[data-flow="runtime"]');
  const runtimeText = batteryRuntimeText(systemMetrics, !charging && !discharging);
  runtime.hidden = !runtimeText;
  runtime.textContent = runtimeText;
  runtime.title = runtimeText ? batteryRuntimeTitle(systemMetrics) : "";
  const soc = Math.max(0, Math.min(100, numericValue(systemMetrics.battery_soc)));
  els.powerOverview.querySelector(".soc-fill")
    .setAttribute("stroke-dasharray", `${(SOC_RING * soc / 100).toFixed(1)} ${SOC_RING.toFixed(1)}`);
}

// renderBatteryGroups shows each battery device (a BMS read over Modbus) as
// a row that opens its tab, where the rest of its values are.
function renderBatteryGroups(status) {
  if (!els.batteryGroupsPanel) {
    return;
  }
  // A guest sees the battery as one, in the energy flows.
  const batteries = isGuest() ? [] : stationDevices(status).filter((device) => device.kind === "battery");
  els.batteryGroupsPanel.hidden = batteries.length === 0;
  if (!batteries.length) {
    return;
  }
  els.batteryGroupsMode.textContent = status.batteryMode === "custom"
    ? t("Custom mode: the system battery is combined from these BMSes.")
    : t("Standard mode: the system battery comes from the inverters; these BMSes are shown for reference.");
  // The rows are drawn anew with each read: the one in focus keeps it.
  const focused = document.activeElement?.dataset.battery;
  els.batteryGroupsGrid.innerHTML = batteries.map((device) => batteryRow(device, balanceLine(status, device))).join("");
  if (focused) {
    els.batteryGroupsGrid.querySelector(`[data-battery="${CSS.escape(focused)}"]`)?.focus({ preventScroll: true });
  }
}

// balanceFinding tells of one difference between the batteries of a group.
function balanceFinding(finding, name) {
  const vars = {
    battery: name(finding.battery),
    other: name(finding.other),
    value: fmt.format(Math.round(finding.value)),
    fair: fmt.format(Math.round(finding.fair || 0)),
  };
  switch (finding.kind) {
    case "charge":
      return t("{battery} is charged {value}% less than {other}", vars);
    case "current":
      // Below zero, the battery works against the others.
      return finding.value < 0
        ? t("{battery} works against the others", vars)
        : t("{battery} carries {value}% of the current instead of {fair}%", vars);
    case "cells":
      return t("{battery}: {value} mV between its cells", { ...vars, value: Math.round(finding.value * 1000) });
    default:
      return t("{battery} is {value} °C colder than {other}", vars);
  }
}

// balanceVerdict says whether the batteries inside a group work evenly, with
// the time of what it found; null until they have been compared.
function balanceVerdict(status, group) {
  const balance = group.balance;
  if (!balance || !group.service?.connected) {
    return null;
  }
  const name = (id) => (status.devices || []).find((device) => device.id === id)?.name || id || "";
  if (balance.silent?.length) {
    return { level: "watch", text: t("Not answering: {batteries}", { batteries: balance.silent.map(name).join(", ") }) };
  }
  const findings = balance.findings || [];
  if (findings.length) {
    const text = findings.map((finding) => balanceFinding(finding, name)).join("; ");
    const times = [...new Set(findings.map((finding) => formatReadTime(finding.at)))];
    return {
      level: balance.level,
      text: balance.level === "problem" ? t("Check: {text}", { text }) : text,
      measured: t("Measured: {time}", { time: times.join("; ") }),
    };
  }
  if (balance.level !== "even") {
    return null;
  }
  return {
    level: "even",
    text: balance.currentJudged ? t("The batteries work evenly") : t("The batteries are even; the current is compared from 10 A"),
  };
}

function balanceLine(status, group) {
  const verdict = balanceVerdict(status, group);
  return verdict
    ? `<span class="battery-balance ${verdict.level}"${verdict.measured ? ` title="${escapeHTML(verdict.measured)}"` : ""}>${escapeHTML(verdict.text)}</span>`
    : "";
}

function batteryRow(device, balance) {
  const values = metricIndex(device.battery || []);
  const service = device.service || {};
  const fact = (label, metric) => values[metric]
    ? `<span class="battery-fact" title="${escapeHTML(t(label))}">${escapeHTML(valueText(values[metric]))}</span>`
    : `<span class="battery-fact"></span>`;
  const soc = Math.max(0, Math.min(100, numericValue(values.battery_soc)));
  const problem = service.connected ? "" : service.lastError || t(service.status || "unknown");
  return `
    <button type="button" class="battery-row" data-battery="${escapeHTML(device.id)}">
      <strong class="battery-name">${escapeHTML(device.name || device.id)}</strong>
      <span class="soc-bar" aria-hidden="true"><span style="width: ${soc}%"></span></span>
      <strong class="battery-soc">${escapeHTML(valueText(values.battery_soc))}</strong>
      ${fact("Current", "battery_current")}
      ${fact("Temperature", "battery_temperature")}
      ${problem ? `<span class="battery-error">${escapeHTML(problem)}</span>` : ""}
      ${balance}
    </button>`;
}

els.batteryGroupsGrid?.addEventListener("click", (event) => {
  const row = event.target.closest("[data-battery]");
  if (row) {
    setLiveTab(row.dataset.battery);
    window.scrollTo({ top: 0 });
  }
});

// ENERGY_COUNTERS are the rows of the Energy card: the start of the metrics'
// names, which end in _today and _month, the label and the bar's colour.
const ENERGY_COUNTERS = [
  ["pv_energy", "Generation", "solar"],
  ["load_energy", "Consumption", "load"],
  ["grid_import_energy", "Import", "grid"],
  ["grid_export_energy", "Export", "export"],
];

// systemEfficiency is load plus export as a share of PV plus import, from
// the totals, in percent. What the battery gave beyond what it took is input
// too: it came charged, or another charger feeds it. Over the years a battery
// takes more than it gives, and then it does not count. null while a counter is
// missing, and above 100: the counters then leave out a source, such as a
// generator.
function systemEfficiency(systemMetrics) {
  const { pv_energy_total: pv, grid_import_energy_total: gridIn, load_energy_total: load } = systemMetrics;
  if (!pv || !gridIn || !load) {
    return null;
  }
  const { battery_charge_energy_total: charged, battery_discharge_energy_total: discharged } = systemMetrics;
  const fromBattery = charged && discharged ? Math.max(0, numericValue(discharged) - numericValue(charged)) : 0;
  const input = numericValue(pv) + numericValue(gridIn) + fromBattery;
  const output = numericValue(load) + numericValue(systemMetrics.grid_export_energy_total);
  return input > 0 && output <= input ? output / input * 100 : null;
}

// renderEnergy shows the energy of today and of the month side by side, a
// row a counter; each bar is the counter's share of today's largest. The
// month comes from the history: without one the totals take its place.
function renderEnergy(systemMetrics, monthSince) {
  const monthly = ENERGY_COUNTERS.some(([metric]) => systemMetrics[`${metric}_month`]);
  const rows = ENERGY_COUNTERS.map(([metric, label, tone]) => ({
    label, tone, today: systemMetrics[`${metric}_today`], total: systemMetrics[`${metric}_${monthly ? "month" : "total"}`],
  })).filter((row) => row.today || row.total);
  // The counters update together, so the card shows a single time.
  const updatedAt = rows.flatMap((row) => [row.today?.updatedAt, row.total?.updatedAt]).filter(Boolean).sort().pop();
  els.energyUpdated.textContent = updatedAt ? t("as of {time}", { time: formatUpdatedAt(updatedAt) }) : "";
  if (!rows.length) {
    els.energyRows.innerHTML = `<div class="telemetry-empty">${escapeHTML(t("Waiting for energy counters."))}</div>`;
    return;
  }
  const largest = Math.max(...rows.map((row) => numericValue(row.today)));
  if (systemMetrics.grid_cost_today) {
    rows.push({
      label: "Cost",
      title: systemMetrics.tariff_zone?.rendered === "night" ? "Night zone now" : "Day zone now",
      today: systemMetrics.grid_cost_today,
      total: systemMetrics.grid_cost_month,
      note: monthly ? "" : "this month",
    });
  }
  // The efficiency is for the owner; a guest gets the counters. It is
  // of all time, so it stands last, after the rows of the two columns.
  const efficiency = isGuest() ? null : systemEfficiency(systemMetrics);
  if (efficiency !== null) {
    rows.push({ label: "System efficiency", total: { rendered: efficiency.toFixed(1), unit: "%" }, note: monthly ? "all time" : "" });
  }
  els.energyRows.innerHTML = energyHead(monthly ? monthLabel(monthSince) : t("All time")) + rows.map((row) => energyRow(row, largest)).join("");
}

// monthLabel heads the month's column, with the day the count begins when
// the history does not cover the whole month.
function monthLabel(since) {
  return since
    ? t("Since {date}", { date: new Date(since).toLocaleDateString(dateLocale, { day: "numeric", month: "short" }) })
    : t("This month");
}

function energyHead(total) {
  return `
    <div class="energy-row energy-head" role="row">
      <span role="columnheader"></span>
      <span class="energy-today" role="columnheader">${escapeHTML(t("Today"))}</span>
      <span class="energy-total" role="columnheader">${escapeHTML(total)}</span>
    </div>`;
}

function energyRow({ label, tone, title, note, today, total }, largest) {
  const share = tone && today && largest > 0 ? Math.max(0, numericValue(today)) / largest * 100 : 0;
  const amount = (item) => item
    ? `${escapeHTML(tValue(item.rendered))}${item.unit ? ` <small>${escapeHTML(item.unit)}</small>` : ""}`
    : "";
  return `
    <div class="energy-row ${tone || ""}" role="row"${title ? ` title="${escapeHTML(t(title))}"` : ""}>
      <span class="energy-label" role="rowheader">${escapeHTML(t(label))}</span>
      ${tone ? `<span class="energy-bar" aria-hidden="true"><span style="width: ${share.toFixed(1)}%"></span></span>` : ""}
      <strong class="energy-today" role="cell">${amount(today)}</strong>
      <span class="energy-total" role="cell">${amount(total)}${total && note ? ` <small>${escapeHTML(t(note))}</small>` : ""}</span>
    </div>`;
}

// withoutMeanCells leaves out the cells of a battery group whose batteries are
// read one by one: a BMS that answers for the group gives their means, while
// the table above has the cells themselves. RAW data keeps them.
function withoutMeanCells(status, telemetry) {
  const id = status.device?.id;
  if (!id || !(status.devices || []).some((device) => device.partOf === id)) {
    return telemetry;
  }
  return telemetry.filter((item) => item.canonical || !/^cell_(\d+_voltage|temperature_\d+)$/.test(item.id));
}

function renderTelemetry(items) {
  // One inverter's losses and efficiency say little: the System view has
  // the efficiency of all of them.
  const hiddenMetrics = new Set([
    "system_energy_losses_total",
    "system_efficiency_total",
  ]);
  const sensors = items.filter((item) => !item.writable && !item.rawOnly && !hiddenMetrics.has(item.canonical));
  els.telemetrySubtitle.textContent = t("{count} sensors", { count: sensors.length });
  renderTelemetryCards(els.telemetryGrid, sensors, t("Waiting for Modbus data."), { sectioned: true });
}

// SECTION_ORDER is the order of the driver sections a device may use; any
// other section follows them alphabetically, and points without one last.
const SECTION_ORDER = [
  "Battery",
  "PV",
  "Grid",
  "Load",
  "Inverter",
  "Energy",
  "Device",
  "Source Switching",
  "Battery Charging",
  "Battery Discharge",
  "Output",
  "Schedule",
  "Grid Export",
  "Maintenance",
];

// groupBySection splits items into sections, keeping their order within
// each. Items of a device whose points have no sections form one group.
function groupBySection(items) {
  const groups = new Map();
  for (const item of items) {
    const section = item.section || "";
    if (!groups.has(section)) {
      groups.set(section, []);
    }
    groups.get(section).push(item);
  }
  const rank = (section) => {
    if (!section) {
      return [2, ""];
    }
    const index = SECTION_ORDER.indexOf(section);
    return index >= 0 ? [0, String(index).padStart(3, "0")] : [1, section];
  };
  return [...groups.entries()]
    .map(([section, sectionItems]) => ({ section, items: sectionItems }))
    .sort((a, b) => {
      const [ra, ka] = rank(a.section);
      const [rb, kb] = rank(b.section);
      return ra - rb || ka.localeCompare(kb);
    });
}

// renderCards fills target with one card per item; with sectioned, it puts
// a heading before each section when the items carry sections.
function renderCards(target, items, emptyMessage, cardHTML, { sectioned = false } = {}) {
  if (!items.length) {
    target.innerHTML = `<div class="telemetry-empty">${escapeHTML(emptyMessage)}</div>`;
    return;
  }

  const groups = sectioned ? groupBySection(items) : [{ section: "", items }];
  const showHeadings = groups.some((group) => group.section);
  target.innerHTML = groups.map((group) => {
    const heading = showHeadings
      ? `<h3 class="grid-section-title">${escapeHTML(t(group.section || "Other"))}</h3>`
      : "";
    return heading + group.items.map(cardHTML).join("");
  }).join("");
}

// LONG_VALUE is the length from which a value, such as a list of states, is
// set in small type: a card is not wide enough for it in the type of a number.
const LONG_VALUE = 15;

function renderTelemetryCards(target, items, emptyMessage, options) {
  renderCards(target, items, emptyMessage, (item) => {
    const value = valueText(item);
    return `
    <article class="telemetry-card">
      <div class="telemetry-label">${escapeHTML(t(item.name))}</div>
      <div class="telemetry-value${value.length >= LONG_VALUE ? " telemetry-value-long" : ""}">${escapeHTML(value)}</div>
      <div class="telemetry-meta">${item.synthetic ? escapeHTML(t("Computed")) : `0x${Number(item.address).toString(16).padStart(4, "0")}`} · ${escapeHTML(t(item.group))} · <span title="${escapeHTML(formatUpdatedAt(item.updatedAt))}">${escapeHTML(formatReadTime(item.updatedAt))}</span></div>
    </article>
  `;
  }, options);
}

function renderControls(items) {
  const controls = items.filter((item) => item.writable && !item.writeOnly);
  const maintenance = items.filter((item) => item.writable && item.writeOnly);

  renderControlList(els.controlsGrid, controls, t("No writable settings are exposed."), { sectioned: true });
  if (!maintenance.length) {
    els.maintenanceSection.hidden = true;
    els.maintenanceGrid.innerHTML = "";
  } else {
    els.maintenanceSection.hidden = false;
    renderControlList(els.maintenanceGrid, maintenance, t("No maintenance actions exposed."));
  }

  attachWriteHandlers();
}

// renderControlList shows the writable settings as rows, one list per
// section: the setting and its range, the value now, and the editor. The
// Cancel and Apply buttons show only in a row whose value was changed.
// Register addresses stay in the RAW data view.
function renderControlList(target, items, emptyMessage, { sectioned = false } = {}) {
  if (!items.length) {
    target.innerHTML = `<div class="telemetry-empty">${escapeHTML(emptyMessage)}</div>`;
    return;
  }
  const groups = sectioned ? groupBySection(items) : [{ section: "", items }];
  const showHeadings = groups.length > 1 || groups.some((group) => group.section);
  target.innerHTML = groups.map((group) => `
    <section class="control-group">
      ${showHeadings ? `
        <div class="control-group-head">
          <h3>${escapeHTML(t(group.section || "Other"))}</h3>
          <span>${escapeHTML(t(group.items.length === 1 ? "{count} setting" : "{count} settings", { count: group.items.length }))}</span>
        </div>` : ""}
      ${group.items.map(controlRowHTML).join("")}
    </section>
  `).join("");
}

// controlHint describes the range a number setting accepts, such as
// "44–52 V, step 0.4 V". The API leaves out a minimum of zero.
function controlHint(item) {
  if (item.options?.length || item.valueType === "packed_time" || !Number.isFinite(item.writeMax)) {
    return "";
  }
  const unit = item.unit ? ` ${item.unit}` : "";
  // Plain numbers, written the way the values themselves are.
  const range = `${item.writeMin || 0}–${item.writeMax}${unit}`;
  const step = item.inputStep || item.writeStep;
  return step && step !== 1
    ? t("{range}, step {step}", { range, step: `${step}${unit}` })
    : range;
}

// writeStates follows each control's write, so that the row shows it across
// the re-renders a refresh makes: writing while the inverter is unlocked,
// written and read back, or why it failed.
const writeStates = new Map();
const writeOkShownMs = 6000;
const writeErrorShownMs = 30000;

function writeStateOf(id) {
  const state = writeStates.get(id);
  if (!state) {
    return null;
  }
  const shown = state.state === "ok" ? writeOkShownMs : state.state === "error" ? writeErrorShownMs : Infinity;
  if (Date.now() - state.at > shown) {
    writeStates.delete(id);
    return null;
  }
  return state;
}

function writeStatusHTML(state) {
  if (!state) {
    return "";
  }
  const text = state.state === "writing"
    ? t("Writing to the inverter, this can take a few seconds…")
    : state.state === "ok" ? t("Written and confirmed by the inverter.") : state.message;
  return `<div class="control-write-status ${state.state}" role="status">${escapeHTML(text)}</div>`;
}

function writeRowClass(state) {
  return state ? ` write-${state.state}` : "";
}

function controlRowHTML(item) {
  const name = escapeHTML(t(item.name));
  const domId = `control-${item.id}`;
  const writeState = writeStateOf(item.id);
  const writing = writeState?.state === "writing";
  const busy = writing ? " disabled" : "";

  // A write-only action with a single value is just its button.
  if (item.writeOnly && item.options?.length === 1) {
    const confirmMessage = confirmationMessageForControl(item);
    let confirmAttr = confirmMessage ? ` data-confirm-message="${escapeAttribute(confirmMessage)}"` : "";
    if (item.buttonClass === "restart") {
      confirmAttr += ` data-confirm-typed="${escapeAttribute(t(item.name))}"`;
    }
    return `
      <div class="control-row action-row${writeRowClass(writeState)}">
        <div class="control-name"><span class="control-title">${name}</span></div>
        <div class="control-edit">
          <button class="action-button" data-write-button="${escapeAttribute(item.id)}" data-write-value="${item.options[0].raw}"${confirmAttr}${busy} type="button">${escapeHTML(writing ? t("Writing…") : t(item.options[0].label))}</button>
        </div>
        ${writeStatusHTML(writeState)}
      </div>`;
  }

  const serverValue = item.options?.length ? item.raw : item.rendered;
  const draftValue = controlDrafts.has(item.id) ? controlDrafts.get(item.id) : serverValue;
  const common = `id="${escapeAttribute(domId)}" data-write-id="${escapeAttribute(item.id)}" data-server-value="${escapeAttribute(serverValue)}"${busy}`;
  let editor;
  if (item.options?.length) {
    const options = item.options.map((option) => {
      const selected = String(option.raw) === String(draftValue) ? "selected" : "";
      // A value past the maximum is shown, not set.
      const readOnly = item.writeMax > 0 && option.raw > item.writeMax ? "disabled" : "";
      return `<option value="${option.raw}" ${selected} ${readOnly}>${escapeHTML(t(option.label))}</option>`;
    }).join("");
    editor = `<select ${common}>${options}</select>`;
  } else if (item.valueType === "packed_time") {
    editor = `<input ${common} type="time" step="60" value="${escapeAttribute(draftValue)}">`;
  } else {
    const min = Number.isFinite(item.writeMin) ? `min="${item.writeMin}"` : "";
    const max = Number.isFinite(item.writeMax) ? `max="${item.writeMax}"` : "";
    const input = `<input ${common} type="number" inputmode="decimal" step="${item.inputStep || item.writeStep || 1}" ${min} ${max} value="${escapeAttribute(draftValue)}">`;
    editor = item.unit ? `<div class="input-with-unit">${input}<span>${escapeHTML(item.unit)}</span></div>` : input;
  }
  const hint = controlHint(item);
  return `
    <div class="control-row${controlDrafts.has(item.id) ? " dirty" : ""}${writeRowClass(writeState)}">
      <div class="control-name">
        <label class="control-title" for="${escapeAttribute(domId)}">${name}</label>
        ${hint ? `<small>${escapeHTML(hint)}</small>` : ""}
      </div>
      <div class="control-current" data-label="${escapeAttribute(t("Now"))}">${item.writeOnly ? "" : escapeHTML(valueText(item))}</div>
      <div class="control-edit">
        ${editor}
        <button class="action-button" data-cancel-write="${escapeAttribute(item.id)}"${busy} type="button">${escapeHTML(t("Cancel"))}</button>
        <button class="action-button primary" data-write-button="${escapeAttribute(item.id)}"${busy} type="button">${escapeHTML(writing ? t("Writing…") : t("Apply"))}</button>
      </div>
      ${writeStatusHTML(writeState)}
    </div>`;
}

function attachWriteHandlers() {
  document.querySelectorAll("[data-write-id]").forEach((input) => {
    const rememberDraft = () => {
      const id = input.getAttribute("data-write-id");
      if (String(input.value) === String(input.getAttribute("data-server-value"))) {
        controlDrafts.delete(id);
        return;
      }
      controlDrafts.set(id, input.value);
    };
    const markRow = () => {
      rememberDraft();
      input.closest(".control-row")?.classList.toggle("dirty", controlDrafts.has(input.getAttribute("data-write-id")));
    };
    input.addEventListener("input", markRow);
    input.addEventListener("change", markRow);
    // Enter applies the new value, Escape puts the current one back.
    input.addEventListener("keydown", (event) => {
      const row = input.closest(".control-row");
      if (event.key === "Enter" && input.tagName === "INPUT") {
        event.preventDefault();
        row?.querySelector("[data-write-button]")?.click();
      } else if (event.key === "Escape") {
        row?.querySelector("[data-cancel-write]")?.click();
      }
    });
  });

  document.querySelectorAll("[data-cancel-write]").forEach((button) => {
    button.addEventListener("click", () => {
      const id = button.getAttribute("data-cancel-write");
      const input = document.querySelector(`[data-write-id="${CSS.escape(id)}"]`);
      if (input) {
        input.value = input.getAttribute("data-server-value");
      }
      controlDrafts.delete(id);
      button.closest(".control-row")?.classList.remove("dirty");
      button.blur();
    });
  });

  document.querySelectorAll("[data-write-button]").forEach((button) => {
    button.addEventListener("click", async () => {
      const id = button.getAttribute("data-write-button");
      const input = document.querySelector(`[data-write-id="${CSS.escape(id)}"]`);
      const forcedValue = button.getAttribute("data-write-value");
      const value = forcedValue ?? input?.value;
      if (value == null) {
        return;
      }

      const confirmMessage = button.getAttribute("data-confirm-message")
        || confirmationMessageForWrite(id, value, input);
      const typedTitle = button.getAttribute("data-confirm-typed");
      const confirmed = typedTitle != null
        ? await confirmByTyping(typedTitle, button.textContent.trim(), confirmMessage, latestStatus?.device)
        : !confirmMessage || window.confirm(confirmMessage);
      if (!confirmed) {
        els.writeResult.textContent = t("Write cancelled for {id}.", { id });
        return;
      }

      els.writeResult.textContent = t("Writing {id}...", { id });
      writeStates.set(id, { state: "writing", at: Date.now() });
      showWriteState(button.closest(".control-row"), id);
      try {
        await fetchJSON(`api/v1/registers/${encodeURIComponent(id)}/write${deviceQuery()}`, {
          method: "POST",
          body: JSON.stringify({ value }),
        });
        controlDrafts.delete(id);
        input?.blur();
        writeStates.set(id, { state: "ok", at: Date.now() });
        els.writeResult.textContent = t("Register {id} written.", { id });
        await loadStatus({ forceControls: true });
        // Clear the confirmation once it has been seen.
        setTimeout(() => {
          if (writeStates.get(id)?.state === "ok" && !isControlInteractionActive()) {
            writeStates.delete(id);
            loadStatus({ forceControls: true });
          }
        }, writeOkShownMs + 200);
      } catch (error) {
        writeStates.set(id, { state: "error", message: error.message, at: Date.now() });
        els.writeResult.textContent = error.message;
        await loadStatus({ forceControls: true });
      }
    });
  });
}

// showWriteState marks a row as writing at once, before the next render:
// its inputs and buttons are disabled and the button says so.
function showWriteState(row, id) {
  if (!row) {
    return;
  }
  const state = writeStates.get(id);
  row.classList.add(`write-${state.state}`);
  row.querySelectorAll("input, select, button").forEach((element) => { element.disabled = true; });
  const apply = row.querySelector("[data-write-button]");
  if (apply) {
    apply.textContent = t("Writing…");
  }
  row.querySelector(".control-write-status")?.remove();
  row.insertAdjacentHTML("beforeend", writeStatusHTML(state));
}

function reconcileControlDrafts(items) {
  for (const item of items) {
    if (!controlDrafts.has(item.id)) {
      continue;
    }
    const serverValue = item.options?.length ? item.raw : item.rendered;
    if (String(controlDrafts.get(item.id)) === String(serverValue)) {
      controlDrafts.delete(item.id);
    }
  }
}

function isControlInteractionActive() {
  const active = document.activeElement;
  return Boolean(
    active
    && (els.controlsGrid.contains(active) || els.maintenanceGrid.contains(active))
  );
}

function renderSettings(status) {
  setDefinitionList("settings-runtime", [
    ["Version", status.build?.version ?? "-"],
    ["Commit", status.build?.commit ?? "-"],
    ["Build date", status.build?.buildDate ?? "-"],
    ["Config path", status.runtime?.configPath ?? "-"],
    ["Uptime", status.runtime?.uptime ?? "-"],
    ["Devices", (status.devices || []).map((device) => device.name || device.id).join(", ") || "-"],
    ["Selected device", status.device?.name ?? "-"],
    ["Bus", status.device?.bus ?? "-"],
    ["Port", status.device?.port ?? "-"],
    ["Network protocol", status.device?.networkProtocol ?? "-"],
    ["Slave ID", status.device?.slaveId ?? "-"],
    ["Profile", status.device?.profile ?? "-"],
    ["MQTT topics", status.device?.topicPrefix ?? "-"],
  ]);
}

function renderPorts(payload) {
  if (!payload.ports?.length) {
    els.serialPorts.innerHTML = `<li>${escapeHTML(t("No serial ports detected."))}</li>`;
    return;
  }
  els.serialPorts.innerHTML = payload.ports.map((port) => `<li>${escapeHTML(port)}</li>`).join("");
}

function renderHAConfig(status) {
  if (!els.haYaml) {
    return;
  }
  // The HelioDash System device exists in Home Assistant with two devices or
  // more; with one, the view shows that device.
  const devices = stationDevices(status);
  if (status.device?.partOf && devices.length < 2) {
    els.haYaml.textContent = `# ${t("This battery is shown inside its group only and is not in Home Assistant.")}`;
    return;
  }
  const system = (haTab === "system" || Boolean(status.device?.partOf)) && devices.length > 1;
  const view = system ? generateSystemViewYAML(status) : generateSectionsViewYAML(status);
  // The grid's badges open the first view: the system's, or the only device's.
  if (system || devices.length <= 1) {
    addGridBadges(view, status, latestConfig);
  }
  // A whole dashboard also gets the grid and outages view.
  const grid = generateGridViewYAML(status, latestConfig);
  els.haYaml.textContent = wrapDashboardYAML(view, system ? "HelioDash" : status.device?.name || "HelioDash", haYamlMode, grid ? [grid] : []);
}

// wrapDashboardYAML gives a view as a whole dashboard, with more views after
// it, or as a view to add to one.
function wrapDashboardYAML(view, title, mode, more = []) {
  if (mode === "tab") {
    return `${view.join("\n")}\n`;
  }
  return `title: ${yamlText(title)}\nviews:\n${[view, ...more].map(viewAsListItem).join("\n")}\n`;
}

// GRID_SENSORS are the system entities of the grid, the outages and the
// tariff, by metric, with their names in MQTT discovery; they must match
// systemSensors in internal/mqtt/system.go. HelioDash publishes them with
// one device too.
const GRID_SENSORS = {
  grid_available: "Grid available",
  grid_changed: "Grid changed",
  outage_scheduled: "Planned outage",
  outage_start: "Planned outage start",
  outage_end: "Planned outage end",
  weather_warning: "Weather warning",
  tariff_zone: "Tariff zone",
  grid_cost_today: "Grid cost today",
  grid_cost_month: "Grid cost this month",
};

// gridPresent returns the grid metrics Home Assistant has entities of: those
// with values, and the outage's start and end whenever a schedule is read.
function gridPresent(status) {
  const present = new Set((status.system || []).map((item) => item.canonical || item.id));
  if (present.has("outage_scheduled")) {
    present.add("outage_start");
    present.add("outage_end");
  }
  return present;
}

function gridEntity(metric, uid) {
  return uid ? `uid:solargo_system_${metric}` : `sensor.solargo_system_${sanitizeEntity(GRID_SENSORS[metric])}`;
}

// addGridBadges puts the grid and the planned outage at the top of a view,
// as badges: whether the grid is there, then when the power comes back
// during a planned outage, or else when the next one starts.
function addGridBadges(view, status, cfg, { uid = false } = {}) {
  const present = gridPresent(status);
  if (!present.has("grid_available") && !present.has("outage_scheduled")) {
    return;
  }
  const badge = (metric, label, visibility = []) => [
    "  - type: entity",
    `    entity: ${gridEntity(metric, uid)}`,
    `    name: ${yamlText(t(label))}`,
    "    show_name: true",
    "    show_state: true",
    "    show_icon: true",
    ...(visibility.length ? ["    visibility:", ...visibility] : []),
  ];
  const scheduled = (state) => [
    "      - condition: state",
    `        entity: ${gridEntity("outage_scheduled", uid)}`,
    `        state: "${state}"`,
  ];
  const known = (metric) => [
    "      - condition: state",
    `        entity: ${gridEntity(metric, uid)}`,
    "        state_not:",
    "          - unknown",
    "          - unavailable",
  ];
  const lines = [
    ...(present.has("grid_available") ? badge("grid_available", "Grid") : []),
    ...(present.has("outage_scheduled") ? [
      ...badge("outage_end", "Power back", [...scheduled("on"), ...known("outage_end")]),
      ...badge("outage_start", "Next outage", [...scheduled("off"), ...known("outage_start")]),
    ] : []),
  ];
  view.splice(view.indexOf("sections:"), 0, "badges:", ...lines);
}

// generateGridViewYAML builds the view of the grid, the planned outages and
// the tariff, with the charge plans that go with them, or returns null when
// there is none of these. The plans' entities are on the storm charge device
// only, in a mode that writes.
function generateGridViewYAML(status, cfg, { uid = false } = {}) {
  const present = gridPresent(status);
  const storm = currentMode !== "information" ? stormDevice(status) : null;
  const outagePlan = Boolean(storm && cfg?.outages?.sources?.length);
  const nightPlan = Boolean(storm && cfg?.tariff?.dayPrice > 0 && cfg?.tariff?.nightStart);
  const planEntity = (component, objectId, name) => (uid
    ? `uid:${storm.id}_${objectId}`
    : `${component}.${sanitizeEntity(storm.name || storm.id)}_${sanitizeEntity(name)}`);
  const tile = (entity, label) => [
    "      - type: tile",
    `        entity: ${entity}`,
    `        name: ${yamlText(t(label))}`,
    "        vertical: false",
  ];
  const sensors = (pairs) => pairs.filter(([metric]) => present.has(metric)).flatMap(([metric, label]) => tile(gridEntity(metric, uid), label));
  const section = (heading, cards) => (cards.length ? [
    "  - type: grid",
    "    cards:",
    "      - type: heading",
    `        heading: ${yamlText(t(heading))}`,
    ...cards,
  ] : []);

  const grid = sensors([["grid_available", "Grid"], ["grid_changed", "Grid changed"]]);
  if (present.has("grid_available")) {
    grid.push(
      "      - type: history-graph",
      `        title: ${yamlText(t("Grid over the week"))}`,
      "        hours_to_show: 168",
      "        entities:",
      `          - entity: ${gridEntity("grid_available", uid)}`,
      `            name: ${yamlText(t("Grid"))}`,
    );
  }
  const outage = [
    ...sensors([
      ["outage_scheduled", "Planned outage"],
      ["outage_start", "Start"],
      ["outage_end", "End"],
      ["weather_warning", "Weather warning"],
    ]),
    ...(outagePlan ? [
      ...tile(planEntity("switch", "outage_charge", "Charge Before Outage"), "Charge before an outage"),
      ...tile(planEntity("number", "outage_charge_target_soc", "Charge Before Outage Target SOC"), "Target SOC"),
      ...tile(planEntity("number", "outage_charge_max_current", "Charge Before Outage Maximum Current"), "Grid charge current"),
    ] : []),
  ];
  const tariff = [
    ...sensors([["tariff_zone", "Tariff zone"], ["grid_cost_today", "Grid cost today"], ["grid_cost_month", "Grid cost this month"]]),
    ...(nightPlan ? [
      ...tile(planEntity("switch", "night_charge", "Night Charge"), "Night charge"),
      ...tile(planEntity("number", "night_charge_target_soc", "Night Charge Target SOC"), "Target SOC"),
      ...tile(planEntity("number", "night_charge_max_current", "Night Charge Maximum Current"), "Grid charge current"),
    ] : []),
  ];
  const sections = [
    ...section("Grid", grid),
    ...section("Planned outage", outage),
    ...section("Tariff", tariff),
  ];
  if (!sections.length) {
    return null;
  }
  return [
    "type: sections",
    `title: ${yamlText(t("Grid and outages"))}`,
    "path: heliodash-grid",
    "icon: mdi:transmission-tower",
    "max_columns: 4",
    "sections:",
    ...sections,
  ];
}

// haDashboardYAML builds the dashboard HelioDash keeps in Home Assistant:
// the system's view with two devices or more, then a view of each device,
// with entities as uid:<unique ID>. It fetches each device's status.
async function haDashboardYAML() {
  const [status, cfg] = await Promise.all([fetchJSON("api/v1/status"), fetchJSON("api/v1/config")]);
  const devices = stationDevices(status);
  const statuses = await Promise.all(devices.map((device) =>
    fetchJSON(`api/v1/status?device=${encodeURIComponent(device.id)}`)));
  const grid = generateGridViewYAML(status, cfg, { uid: true });
  const deviceViews = statuses.map((deviceStatus) => generateSectionsViewYAML(deviceStatus, { uid: true }));
  const views = devices.length > 1
    ? [generateSystemViewYAML(status, { uid: true }), ...(grid ? [grid] : []), ...deviceViews]
    : [...deviceViews, ...(grid ? [grid] : [])];
  if (!views.length) {
    return "";
  }
  // The first view (system, or the only device) opens with badges of the grid
  // and the planned outage.
  if (devices.length > 0) {
    addGridBadges(views[0], status, cfg, { uid: true });
  }
  // Each view opens with a line, full width above its sections, on who
  // keeps the dashboard.
  for (const view of views) {
    view.splice(view.indexOf("sections:"), 0,
      "header:",
      "  card:",
      "    type: markdown",
      "    text_only: true",
      `    content: ${yamlText(t("This dashboard is kept by HelioDash: changes made here are overwritten. For a dashboard of your own, take a copy of it."))}`);
  }
  return `title: ${yamlText(t("Solar station"))}\nviews:\n${views.map(viewAsListItem).join("\n")}\n`;
}

// haDashboard is the state of the dashboard in Home Assistant, set in an
// add-on: { available, managed, urlPath }.
let haDashboard = null;
let haDashboardBusy = false;

async function loadHADashboardState() {
  if (isGuest()) {
    return;
  }
  try {
    haDashboard = await fetchJSON("api/v1/homeassistant/dashboard");
  } catch {
    haDashboard = null;
  }
  renderHADashboard();
}

function renderHADashboard() {
  const panel = document.getElementById("ha-dashboard-panel");
  if (!panel) {
    return;
  }
  panel.hidden = !haDashboard?.available || isGuest();
  document.getElementById("ha-dashboard-sync").textContent = t(haDashboard?.managed ? "Update the dashboard" : "Create the dashboard");
}

// syncHADashboard sends the dashboard to Home Assistant: create makes it,
// else only the one HelioDash keeps is updated, and only when it changed.
async function syncHADashboard({ create = false } = {}) {
  if (!haDashboard?.available || isGuest() || haDashboardBusy) {
    return;
  }
  if (!create && !haDashboard.managed) {
    return;
  }
  const result = document.getElementById("ha-dashboard-result");
  const button = document.getElementById("ha-dashboard-sync");
  haDashboardBusy = true;
  button.disabled = true;
  if (create) {
    result.textContent = t("Updating the dashboard…");
  }
  try {
    const yaml = await haDashboardYAML();
    if (!yaml) {
      return;
    }
    const answer = await fetchJSON("api/v1/homeassistant/dashboard", {
      method: "POST",
      body: JSON.stringify({ title: t("Solar station"), yaml, create }),
    });
    const path = `/${answer.urlPath}`;
    const messages = {
      created: t("Dashboard created: {path}.", { path }),
      updated: t("Dashboard updated: {path}.", { path }),
      unchanged: t("Dashboard is up to date: {path}.", { path }),
      removed: t("The dashboard was deleted in Home Assistant."),
    };
    if (messages[answer.status] && (create || answer.status !== "unchanged")) {
      result.textContent = [
        messages[answer.status],
        answer.missing ? t("{count} entities are not in Home Assistant yet and were left out.", { count: answer.missing }) : "",
        // By MQTT unique ID, which Home Assistant shows in an entity's settings.
        answer.missingIds?.length ? `(${answer.missingIds.join(", ")})` : "",
      ].filter(Boolean).join(" ");
    }
    haDashboard.managed = answer.status !== "removed" && answer.status !== "off";
  } catch (error) {
    if (create) {
      result.textContent = error.message;
    }
  } finally {
    haDashboardBusy = false;
    button.disabled = false;
    renderHADashboard();
  }
}

// SYSTEM_SENSORS are the entities of the HelioDash System device, by metric,
// with the names HelioDash gives them in MQTT discovery; they must match
// systemSensors in internal/mqtt/system.go.
const SYSTEM_SENSORS = {
  pv_power: "PV power",
  grid_power: "Grid power",
  load_power: "Load power",
  battery_power: "Battery power",
  battery_soc: "Battery state of charge",
  pv_energy_today: "PV energy today",
  grid_import_energy_today: "Grid import today",
  grid_export_energy_today: "Grid export today",
  load_energy_today: "Load energy today",
  pv_energy_total: "PV energy total",
  grid_import_energy_total: "Grid import total",
  grid_export_energy_total: "Grid export total",
  load_energy_total: "Load energy total",
  battery_charge_energy_total: "Battery charge total",
  battery_discharge_energy_total: "Battery discharge total",
  battery_remaining_capacity: "Battery remaining capacity",
  battery_usable_energy: "Battery usable energy",
  battery_runtime: "Battery runtime",
  battery_time_to_full: "Battery time to full",
};

// SYSTEM_SHORT_NAMES name the system's tiles under their section's heading.
const SYSTEM_SHORT_NAMES = {
  battery_soc: "SOC",
  pv_power: "PV",
  load_power: "Load",
  grid_power: "Grid",
  battery_power: "Battery",
  pv_energy_today: "PV",
  load_energy_today: "Consumption",
  grid_import_energy_today: "Import",
  grid_export_energy_today: "Export",
  pv_energy_total: "PV",
  load_energy_total: "Consumption",
  grid_import_energy_total: "Import",
  grid_export_energy_total: "Export",
  battery_charge_energy_total: "Charge",
  battery_discharge_energy_total: "Discharge",
  battery_runtime: "Time left",
  battery_time_to_full: "Until full",
  battery_usable_energy: "Usable",
};

// generateSystemViewYAML builds the dashboard of the HelioDash System device
// from the system metrics that have values, the ones MQTT publishes.
// The entities are sensor.solargo_system_<name>, such as
// sensor.solargo_system_pv_power, on every installation: HelioDash sets these
// IDs in discovery (see systemObjectID in internal/mqtt/system.go).
// With uid, entities are given as uid:<MQTT unique ID>, for HelioDash to
// put Home Assistant's entity IDs in (see haDashboardYAML).
function generateSystemViewYAML(status, { uid = false } = {}) {
  const present = new Set((status.system || []).map((item) => item.canonical || item.id));
  const ids = (metrics) => metrics.filter((metric) => present.has(metric) && SYSTEM_SENSORS[metric]);
  const entity = (metric) => (uid
    ? `uid:solargo_system_${metric}`
    : `sensor.solargo_system_${sanitizeEntity(SYSTEM_SENSORS[metric])}`);
  const name = (metric) => yamlText(t(SYSTEM_SENSORS[metric]));
  // Tiles carry short names: the section's heading says the rest.
  const shortName = (metric) => yamlText(t(SYSTEM_SHORT_NAMES[metric] || SYSTEM_SENSORS[metric]));
  const tiles = (metrics) => metrics.flatMap((metric) => [
    "      - type: tile",
    `        entity: ${entity(metric)}`,
    `        name: ${shortName(metric)}`,
    "        vertical: false",
  ]);
  const section = (heading, metrics, extra = []) => (metrics.length || extra.length ? [
    "  - type: grid",
    "    cards:",
    "      - type: heading",
    `        heading: ${yamlText(t(heading))}`,
    ...tiles(metrics),
    ...extra,
  ] : []);

  const live = ids(["battery_soc", "pv_power", "load_power", "grid_power", "battery_power"]);
  const power = ids(["pv_power", "load_power", "grid_power", "battery_power"]);
  const today = ids(["pv_energy_today", "load_energy_today", "grid_import_energy_today", "grid_export_energy_today"]);
  const totals = ids([
    "pv_energy_total", "load_energy_total", "grid_import_energy_total", "grid_export_energy_total",
    "battery_charge_energy_total", "battery_discharge_energy_total",
  ]);
  // The bars count each hour's and each day's energy from the long-term
  // statistics of the counters (total_increasing): the totals, else the
  // daily ones, which restart at midnight.
  const counted = ids(["pv_energy_total", "load_energy_total", "grid_import_energy_total", "grid_export_energy_total"]);
  const bars = counted.length ? counted : today;
  // The time to full has a value only while the battery charges; its
  // entity exists whenever the usable energy does.
  const runtime = present.has("battery_usable_energy")
    ? ["battery_runtime", "battery_time_to_full", "battery_usable_energy"]
    : [];
  const graph = (title, hours, metrics) => (metrics.length ? [
    "      - type: history-graph",
    `        title: ${yamlText(t(title))}`,
    `        hours_to_show: ${hours}`,
    "        entities:",
    ...metrics.flatMap((metric) => [`          - entity: ${entity(metric)}`, `            name: ${shortName(metric)}`]),
  ] : []);
  const barGraph = (title, period, days) => (bars.length ? [
    "      - type: statistics-graph",
    `        title: ${yamlText(t(title))}`,
    "        chart_type: bar",
    `        period: ${period}`,
    `        days_to_show: ${days}`,
    "        stat_types:",
    "          - change",
    "        entities:",
    ...bars.flatMap((metric) => [`          - entity: ${entity(metric)}`, `            name: ${shortName(metric)}`]),
  ] : []);

  const lines = [
    "type: sections",
    `title: ${yamlText(t("System"))}`,
    "path: solargo-system",
    "icon: mdi:home-lightning-bolt",
    "max_columns: 4",
    "sections:",
    ...section("Live power", live, graph("Power", 24, power)),
    ...section("Battery", runtime, graph("Battery state of charge", 24, ids(["battery_soc"]))),
    ...section("Energy today", today, barGraph("Energy by hour", "hour", 1)),
    ...section("Energy by day", [], barGraph("Energy over the week", "day", 7)),
    ...section("Energy totals", totals),
  ];
  if (lines.length === 6) {
    lines.push(
      "  - type: grid",
      "    cards:",
      "      - type: markdown",
      `        content: ${yamlText(t("No system metrics were visible when this YAML was generated."))}`,
    );
  }
  return lines;
}

// generateSectionsViewYAML builds the dashboard of the selected device.
// MQTT Discovery gives the entities no object ID, so Home Assistant names
// them from the device name and the entity name, such as "srne-main" and
// "Battery Discharge Cut-off SOC" making
// sensor.srne_main_battery_discharge_cut_off_soc; the entity IDs here are
// built the same way.
// With uid, entities are given as uid:<MQTT unique ID>, as for
// generateSystemViewYAML.
function generateSectionsViewYAML(status, { uid = false } = {}) {
  const telemetry = status.telemetry || [];
  const existing = new Set(telemetry.map((item) => item.id));
  const byId = new Map(telemetry.map((item) => [item.id, item]));
  const devicePart = sanitizeEntity(status.device?.name || status.device?.id || "srne_main");
  const deviceId = status.device?.id || "";
  const namedEntity = (component, name) => `${component}.${devicePart}_${sanitizeEntity(name)}`;
  const entity = (id) => (uid ? `uid:${deviceId}_${id}` : namedEntity("sensor", byId.get(id)?.name || id));
  // A writable point also has a control entity of the same name.
  const controlEntity = (id) => {
    if (uid) {
      return `uid:${deviceId}_${id}_control`;
    }
    const item = byId.get(id);
    const component = item?.options?.length ? "select" : item?.valueType === "packed_time" ? "text" : "number";
    return namedEntity(component, item?.name || id);
  };
  // Tiles and graphs carry the point's name in the panel's language, without
  // the device name that Home Assistant puts in front of the entity's own.
  const pointName = (id) => yamlText(t(byId.get(id)?.name || id));
  const sensorLine = (id) => [
    "      - type: tile",
    `        entity: ${entity(id)}`,
    `        name: ${pointName(id)}`,
    "        vertical: false",
  ];
  const graphLine = (id) => [`          - entity: ${entity(id)}`, `            name: ${pointName(id)}`];
  const heading = (text) => ["  - type: grid", "    cards:", "      - type: heading", `        heading: ${yamlText(t(text))}`];
  const has = (id) => existing.has(id);
  // Live and energy entities are chosen by canonical metric and named by the
  // driver's point ID, which is what the Home Assistant entity uses.
  const byMetric = metricIndex(telemetry);
  const metricIds = (metrics) => metricItems(byMetric, metrics).map((item) => item.id);
  const phases = (metric) => [1, 2, 3].map((phase) => `${metric}_l${phase}`);
  const pvStrings = ["pv1_power", "pv1_voltage", "pv1_current", "pv2_power", "pv2_voltage", "pv2_current"];

  const energyEntities = metricIds([
    "battery_charge_energy_total",
    "battery_discharge_energy_total",
    "pv_energy_total",
    "load_energy_total",
    "grid_import_energy_total",
    "system_energy_losses_total",
    "system_efficiency_total",
  ]);
  const liveEntities = [
    ...metricIds([
      "battery_soc",
      "battery_voltage",
      "battery_current",
      "pv_power",
      ...pvStrings,
      "load_power",
      "grid_power",
      ...phases("grid_voltage"),
      ...phases("grid_current"),
      "grid_frequency",
      ...phases("load_power"),
      ...phases("grid_power"),
    ]),
    // The information mode publishes the canonical sensors only.
    ...["machine_state"].filter((id) => has(id) && currentMode !== "information"),
  ];
  const configEntities = currentMode === "information" ? [] : [
    "battery_discharge_cutoff_soc",
    "charge_termination_current",
    "battery_charge_cutoff_soc",
    "battery_low_soc_alarm",
    "battery_discharge_stop",
    "battery_discharge_start",
    "bms_charge_limit_mode",
    "bms_communication_enable",
    "bms_protocol",
    "grid_operating_mode",
    "on_grid_max_power",
    "zero_export_power",
    "output_source_priority",
    "charger_source_priority",
    "power_saving_mode",
    "overload_auto_restart",
    "overtemperature_auto_restart",
    "buzzer_alarm",
    "source_change_alert",
    "overload_bypass",
    "pv_charge_current_setup",
    "maximum_charge_current",
    "mains_charge_current_limit",
  ].filter((id) => byId.get(id)?.writable && !byId.get(id)?.writeOnly);

  const lines = [
    "type: sections",
    `title: ${yamlText(status.device?.name || "SRNE Inverter")}`,
    `path: ${devicePart.replace(/_/g, "-") || "srne-inverter"}`,
    "icon: mdi:solar-power-variant",
    "max_columns: 4",
    "sections:",
    ...heading("Live power"),
    ...metricIds(["battery_soc", "pv_power", "load_power", "grid_power"]).flatMap((id) => sensorLine(id)),
    ...metricIds(pvStrings).flatMap((id) => sensorLine(id)),
    ...metricIds([...phases("load_power"), ...phases("grid_power"), ...phases("grid_voltage"), ...phases("grid_current"), "grid_frequency"]).flatMap((id) => sensorLine(id)),
    // Percent and watts apart: one graph of each.
    ...["battery_soc"].filter((metric) => metricIds([metric]).length).flatMap(() => [
      "      - type: history-graph",
      `        title: ${yamlText(t("Battery state of charge"))}`,
      "        hours_to_show: 24",
      "        entities:",
      ...metricIds(["battery_soc"]).flatMap(graphLine),
    ]),
    ...(metricIds(["pv_power", "load_power", "grid_power"]).length ? [
      "      - type: history-graph",
      `        title: ${yamlText(t("Power"))}`,
      "        hours_to_show: 24",
      "        entities:",
      ...metricIds(["pv_power", "load_power", "grid_power"]).flatMap(graphLine),
    ] : []),
    ...heading("Battery system"),
  ];

  if (!energyEntities.length) {
    lines.push(
      "      - type: markdown",
      `        content: ${yamlText(t("No energy sensors were visible when this YAML was generated."))}`
    );
  } else {
    lines.push(...energyEntities.flatMap((id) => sensorLine(id)));
    lines.push(
      "      - type: history-graph",
      `        title: ${yamlText(t("Battery energy counters"))}`,
      "        hours_to_show: 168",
      "        entities:",
      ...energyEntities.slice(0, 4).flatMap(graphLine)
    );
  }

  lines.push(...heading("Diagnostics"));
  lines.push(...liveEntities.flatMap((id) => sensorLine(id)));

  // Storm charge has entities on the one device it runs on, even when other
  // devices could run it too.
  const stormHere = hasFeature(status, "storm_charge") && (!status.stormDevice || status.stormDevice === status.device?.id);
  if (stormHere && currentMode !== "information") {
    // The entity names HelioDash gives storm charge, with the panel's labels.
    const storm = [
      ["switch", "Storm Charge", "Storm Charge", "storm_charge"],
      ["number", "Storm Charge Target SOC", "Target SOC", "storm_charge_target_soc"],
      ["number", "Storm Charge Maximum Current", "Grid charge current", "storm_charge_max_current"],
      ["number", "Storm Charge Timeout", "Safety timeout", "storm_charge_timeout_minutes"],
      ["sensor", "Storm Charge Status", "Status", "storm_charge_status"],
      ["sensor", "Storm Charge Estimated Power", "Approximate charge power", "storm_charge_estimated_power"],
    ];
    lines.push(
      ...heading("Storm charge"),
      ...storm.flatMap(([component, name, label, objectId]) => [
        "      - type: tile",
        `        entity: ${uid ? `uid:${deviceId}_${objectId}` : namedEntity(component, name)}`,
        `        name: ${yamlText(t(label))}`,
      ])
    );
  }

  lines.push(...heading("Configuration"));
  if (!configEntities.length) {
    lines.push(
      "      - type: markdown",
      `        content: ${yamlText(t("No configuration entities were visible when this YAML was generated."))}`
    );
  } else {
    lines.push(...configEntities.flatMap((id) => [
      "      - type: tile",
      `        entity: ${controlEntity(id)}`,
      `        name: ${pointName(id)}`,
      "        vertical: false",
    ]));
  }

  return lines;
}

function fieldInput(label, field, value, attrs = {}) {
  const wrapper = document.createElement("label");
  if (attrs.wide) {
    wrapper.className = "wide";
  }
  const caption = document.createElement("span");
  caption.textContent = t(label);
  const input = document.createElement("input");
  input.dataset.field = field;
  input.value = value ?? "";
  for (const [name, attrValue] of Object.entries(attrs)) {
    if (name !== "wide") {
      input.setAttribute(name, name === "title" || name === "placeholder" ? t(attrValue) : attrValue);
    }
  }
  wrapper.append(caption, input);
  return wrapper;
}

function fieldSelect(label, field, options, attrs = {}) {
  const wrapper = document.createElement("label");
  if (attrs.wide) {
    wrapper.className = "wide";
  }
  const caption = document.createElement("span");
  caption.textContent = t(label);
  const select = document.createElement("select");
  select.dataset.field = field;
  select.replaceChildren(...options);
  wrapper.append(caption, select);
  return wrapper;
}

// confirmRemoval asks before a bus or a device leaves the form, and names
// the devices a bus would leave without one.
function confirmRemoval(card, label) {
  const id = cardValue(card, "id");
  const messages = [];
  if (card.classList.contains("bus-card")) {
    const orphans = [...els.deviceList.querySelectorAll(".device-card")]
      .filter((device) => id && cardValue(device, "bus") === id)
      .map((device) => cardValue(device, "name") || cardValue(device, "id"));
    if (orphans.length) {
      messages.push(t("Devices on this bus, which will need another one: {devices}.", { devices: orphans.join(", ") }));
    }
  } else if (isGroupCard(card)) {
    messages.push(t("Its batteries stay, each on its own."));
  } else {
    messages.push(t("HelioDash will no longer read this device."));
  }
  messages.push(t("This takes effect when you save the configuration; until then Reload brings it back."));
  return confirmAction(`${t(label)}: ${cardValue(card, "name") || id || "-"}`, t(label), messages);
}

function removeButton(card, label) {
  const actions = document.createElement("div");
  actions.className = "entry-actions";
  const button = document.createElement("button");
  button.type = "button";
  button.className = "action-button danger";
  button.textContent = t(label);
  button.addEventListener("click", async () => {
    if (!await confirmRemoval(card, label)) {
      return;
    }
    card.remove();
    if (isGroupCard(card)) {
      moveBatteries(cardValue(card, "id"), "");
    }
    refreshBusOptions();
    renderProfileHint();
  });
  actions.append(button);
  return actions;
}

// addConnectionTest gives a bus or device card a button that tries the
// connection as it stands in the form, saved or not, and a place for the
// answer. An edit of the card makes the answer out of date and stops a test
// that still runs, as does a second press.
function addConnectionTest(card, actions) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "action-button tonal test-button";
  button.textContent = t("Test the connection");
  const answer = document.createElement("div");
  answer.className = "connection-answer";
  answer.setAttribute("role", "status");
  answer.hidden = true;
  let running = null;
  const stop = () => {
    running?.abort();
    running = null;
    button.textContent = t("Test the connection");
  };
  const show = (result, ...parts) => {
    answer.dataset.result = result;
    answer.replaceChildren(...parts);
    answer.hidden = false;
  };
  const line = (tag, text) => {
    const node = document.createElement(tag);
    node.textContent = text;
    return node;
  };
  button.addEventListener("click", async () => {
    if (running) {
      stop();
      answer.hidden = true;
      return;
    }
    const current = running = new AbortController();
    try {
      const request = connectionTestRequest(card);
      button.textContent = t("Stop the test");
      show("running", line("span", t("Testing… It may take up to half a minute.")));
      const report = await fetchJSON("api/v1/connection/test", { method: "POST", body: JSON.stringify(request), signal: current.signal });
      if (current !== running) return;
      const parts = [line("strong", t(report.text))];
      if (report.hint) parts.push(line("span", t(report.hint)));
      if (report.values.length) {
        parts.push(line("span", report.values.map((value) => `${t(value.name)}: ${t(value.rendered)}${value.unit ? ` ${value.unit}` : ""}`).join(" · ")));
      }
      if (report.detail) parts.push(line("small", report.detail));
      show(report.result, ...parts);
    } catch (error) {
      if (current === running) show("not_connected", line("span", error.message));
    } finally {
      if (current === running) stop();
    }
  });
  const outdated = () => {
    stop();
    answer.hidden = true;
  };
  card.addEventListener("input", outdated);
  card.addEventListener("change", outdated);
  actions.prepend(button);
  actions.after(answer);
}

// connectionTestRequest is what a card tests: a bus alone, or a device with
// the bus it is on.
function connectionTestRequest(card) {
  const device = card.classList.contains("device-card");
  const busID = device ? cardValue(card, "bus") : "";
  const busCards = [...els.busList.querySelectorAll(".bus-card")];
  const bus = device ? busCards.find((other) => cardValue(other, "id") === busID) : card;
  if (!bus) {
    throw new Error(t("Choose a bus for the device first."));
  }
  const bad = [...bus.querySelectorAll("input, select"), ...(device ? card.querySelectorAll("[data-field=slaveId]") : [])]
    .find((control) => control.dataset.field !== "id" && !control.closest("[hidden]") && !control.checkValidity());
  if (bad) {
    bad.focus();
    throw new Error(`${bad.closest("label")?.querySelector("span")?.textContent || ""}: ${bad.validationMessage}`);
  }
  return {
    bus: collectConfigForm().buses[busCards.indexOf(bus)],
    ...(device ? { device: { slaveId: Number(cardValue(card, "slaveId")), profile: cardValue(card, "profile") } } : {}),
  };
}

function busCard(bus) {
  const card = document.createElement("div");
  card.className = "entry-card bus-card";
  card.dataset.dataBits = bus.dataBits || 8;
  card.dataset.stopBits = bus.stopBits || 1;
  const protocol = fieldSelect("Network protocol", "networkProtocol", [
    new Option(t("RTU serial / RTU over TCP"), "rtu"),
    new Option(t("RTU over TCP"), "rtu_over_tcp"),
    new Option(t("Modbus TCP gateway"), "modbus_tcp"),
    new Option(t("Solarman V5 WiFi logger"), "solarman_v5"),
    new Option(t("Bluetooth via ESPHome proxy"), "esphome_ble"),
    new Option(t("Bluetooth adapter of this host"), "bluez_ble"),
  ]);
  const protocolSelect = protocol.querySelector("select");
  protocolSelect.value = bus.networkProtocol || "rtu";
  const parity = fieldSelect("Parity", "parity", [
    new Option(t("None"), "N"), new Option(t("Even"), "E"), new Option(t("Odd"), "O"),
  ]);
  parity.querySelector("select").value = bus.parity || "N";
  const baudRate = fieldInput("Baud rate", "baudRate", bus.baudRate ?? 9600, { type: "number", required: "" });
  const port = fieldInput("Port", "port", bus.port, { required: "", wide: true });
  // Fields of a BLE device, reached through an ESPHome Bluetooth proxy or
  // the host's own adapter; only the proxy has an API key.
  const apiKey = fieldInput("API encryption key", "apiKey", bus.apiKey, { type: "password", autocomplete: "off", placeholder: "from the proxy's api: encryption: key" });
  const bleFields = [
    fieldInput("Bluetooth address", "bleAddress", bus.bleAddress, { placeholder: "AA:BB:CC:DD:EE:FF", pattern: "([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}", title: "Six bytes, as AA:BB:CC:DD:EE:FF" }),
    apiKey,
    fieldInput("Notify characteristic", "bleNotifyUuid", bus.bleNotifyUuid, { placeholder: "fff1, JBD: ff01" }),
    fieldInput("Write characteristic", "bleWriteUuid", bus.bleWriteUuid, { placeholder: "fff2, JBD: ff02" }),
  ];
  // The serial number of a Solarman V5 data logger.
  const loggerSerial = fieldInput("Logger serial number", "loggerSerial", bus.loggerSerial, { type: "number", min: "1", max: "4294967295", placeholder: "from the logger's label" });
  const showProtocolFields = () => {
    const proxy = protocolSelect.value === "esphome_ble";
    const hostAdapter = protocolSelect.value === "bluez_ble";
    const ble = proxy || hostAdapter;
    const solarman = protocolSelect.value === "solarman_v5";
    bleFields.forEach((field) => { field.hidden = !ble; });
    apiKey.hidden = !proxy;
    loggerSerial.hidden = !solarman;
    loggerSerial.querySelector("input").required = solarman;
    baudRate.hidden = ble || solarman;
    parity.hidden = ble || solarman;
    port.querySelector("input").placeholder = proxy
      ? "esphome://bt-proxy.local:6053"
      : hostAdapter
        ? "hci0"
        : solarman
        ? "tcp://192.168.1.50:8899"
        : t("/dev/serial/by-path/... or tcp://192.168.6.50:502");
  };
  protocolSelect.addEventListener("change", showProtocolFields);
  card.append(
    fieldInput("Bus ID", "id", bus.id, { required: "", pattern: "[a-z0-9_]+", title: "Lowercase letters, digits and _" }),
    port,
    protocol,
    baudRate,
    parity,
    fieldInput("Timeout", "timeout", bus.timeout ?? "3s", { required: "", placeholder: "3s" }),
    loggerSerial,
    ...bleFields,
    removeButton(card, "Remove bus"),
  );
  addConnectionTest(card, card.querySelector(".entry-actions"));
  showProtocolFields();
  card.querySelector("[data-field=id]").addEventListener("input", refreshBusOptions);
  return card;
}

// deviceActions gives a device card the buttons that move it up and down
// among the devices of its kind, which sets the order of the device tabs, and
// remove it.
function deviceActions(card) {
  const actions = removeButton(card, "Remove device");
  const move = (label, title, step) => {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "action-button tonal move-button";
    button.dataset.move = String(step);
    button.textContent = label;
    button.title = t(title);
    button.setAttribute("aria-label", t(title));
    button.addEventListener("click", () => {
      const sibling = step < 0 ? card.previousElementSibling : card.nextElementSibling;
      if (!isDeviceCard(sibling)) {
        return;
      }
      if (step < 0) {
        sibling.before(card);
      } else {
        sibling.after(card);
      }
      refreshDeviceMoves();
      refreshStormDeviceOptions();
      button.focus();
    });
    return button;
  };
  actions.prepend(move("↑", "Move up", -1), move("↓", "Move down", 1));
  return actions;
}

function isDeviceCard(element) {
  return Boolean(element?.classList.contains("device-card"));
}

// refreshDeviceMoves disables moving the first device of a kind up and the
// last down.
function refreshDeviceMoves() {
  els.deviceList.querySelectorAll(".device-card").forEach((card) => {
    card.querySelector("[data-move='-1']").disabled = !isDeviceCard(card.previousElementSibling);
    card.querySelector("[data-move='1']").disabled = !isDeviceCard(card.nextElementSibling);
  });
}

// Headings of the device cards: those of the kinds, and last the devices that
// are not saved yet.
const placeHeadings = { ...kindHeadings, new: "New devices" };

// groupDevices puts the cards of each kind together under a heading, in the
// order they have. Devices of one kind need no heading. A card stays where it
// is until the form is filled again after saving, whatever model is chosen in
// it: one that moved away under the pointer has cost a user another device.
function groupDevices() {
  const cards = [...els.deviceList.querySelectorAll(".device-card")];
  cards.forEach((card) => {
    card.dataset.place ??= profileKind(cardValue(card, "profile"));
  });
  const groups = Object.keys(placeHeadings)
    .map((kind) => ({ kind, cards: cards.filter((card) => card.dataset.place === kind) }))
    .filter((group) => group.cards.length);
  const wanted = groups.flatMap((group) => [...(groups.length > 1 ? [group.kind] : []), ...group.cards]);
  const current = [...els.deviceList.children].map((child) => child.dataset.kind || child);
  if (wanted.length !== current.length || wanted.some((item, index) => item !== current[index])) {
    const focused = els.deviceList.contains(document.activeElement) ? document.activeElement : null;
    els.deviceList.replaceChildren(...wanted.map((item) => {
      if (typeof item !== "string") {
        return item;
      }
      const heading = document.createElement("h3");
      heading.className = "entry-heading";
      heading.dataset.kind = item;
      heading.textContent = t(placeHeadings[item]);
      return heading;
    }));
    focused?.focus();
  }
  refreshDeviceMoves();
}

// refreshStormDeviceOptions lists, in the form's order, the devices storm
// charge can run on: those whose driver charges from the grid, as the status
// reports. A device added in the form is listed once saved, when its driver
// is known; the chosen device stays listed while the status is loading. With
// one such device there is nothing to choose, so the setting is not shown.
function refreshStormDeviceOptions() {
  const select = els.stormDevice;
  const chosen = select.dataset.selected ?? select.value;
  delete select.dataset.selected;
  const capable = new Set((latestStatus?.devices || []).filter((device) => device.gridCharge).map((device) => device.id));
  const cards = [...els.deviceList.querySelectorAll(".device-card")]
    .map((card) => ({ id: cardValue(card, "id"), name: cardValue(card, "name") }))
    .filter((device) => device.id && (capable.has(device.id) || device.id === chosen));
  select.replaceChildren(
    new Option(t("Automatic: the first device that offers it"), ""),
    ...cards.map((device) => new Option(device.name ? `${device.name} (${device.id})` : device.id, device.id)),
  );
  // A device removed from the form falls back to automatic.
  select.value = cards.some((device) => device.id === chosen) ? chosen : "";
  document.getElementById("storm-device-section").hidden = cards.length < 2 && !select.value;
}

// renderStormDeviceNote says under the storm charge which device charges,
// where there is a choice of them.
function renderStormDeviceNote(status) {
  const note = document.getElementById("storm-device-note");
  const device = stormDevice(status);
  note.hidden = !device || document.getElementById("storm-device-section").hidden;
  note.querySelector("span").textContent = device ? t("Charges: {device}.", { device: device.name || device.id }) : "";
}

function isGroupCard(card) {
  return card.classList.contains("group-card");
}

// chosenGroup is the group a battery's card names, also before its options
// are filled.
function chosenGroup(card) {
  const select = card.querySelector("[data-field=partOf]");
  return select ? select.dataset.selected ?? select.value : "";
}

// moveBatteries takes the batteries of one group to another, "" for none.
function moveBatteries(from, to) {
  if (!from) {
    return;
  }
  els.deviceList.querySelectorAll(".device-card").forEach((card) => {
    if (chosenGroup(card) === from) {
      card.querySelector("[data-field=partOf]").dataset.selected = to;
    }
  });
}

// groupCard is the card of a battery group computed from the batteries ticked
// in it: it has no bus and no model. Which batteries are in it is kept in
// their own cards.
function groupCard(device) {
  const card = document.createElement("div");
  card.className = "entry-card device-card group-card";
  const profile = document.createElement("input");
  profile.type = "hidden";
  profile.dataset.field = "profile";
  profile.value = batteryGroupProfile;
  const batteries = document.createElement("div");
  batteries.className = "group-batteries";
  card.append(
    fieldInput("Device ID", "id", device.id, { required: "", pattern: "[a-z0-9_]+", title: "Lowercase letters, digits and _; used in MQTT topics and Home Assistant" }),
    fieldInput("Group name", "name", device.name, { required: "" }),
    fieldInput("MQTT topic prefix", "topicPrefix", device.topicPrefix, { wide: true, placeholder: "default: <topic prefix>/<device ID>" }),
    profile,
    batteries,
    deviceActions(card),
  );
  let id = device.id;
  card.querySelector("[data-field=id]").addEventListener("input", (event) => {
    const next = event.target.value.trim();
    // While the ID is being typed it may be empty or another device's.
    const taken = [...els.deviceList.querySelectorAll(".device-card")].some((other) => other !== card && cardValue(other, "id") === next);
    if (!next || taken) {
      return;
    }
    moveBatteries(id, next);
    id = next;
    refreshGroupOptions();
  });
  return card;
}

// freeBatteries lists the cards of the batteries that can be in a group
// HelioDash computes: one device for one battery.
function freeBatteries(group) {
  const profiles = new Map((profileCatalog?.profiles || []).map((entry) => [entry.name, entry]));
  return [...els.deviceList.querySelectorAll(".device-card:not(.group-card)")].filter((card) => {
    const profile = profiles.get(cardValue(card, "profile"));
    const chosen = chosenGroup(card);
    return profile?.kind === "battery" && !profile.members && (!chosen || chosen === group);
  });
}

// refreshGroupCards fills each group's list of batteries: once one is ticked,
// those of its model only.
function refreshGroupCards() {
  els.deviceList.querySelectorAll(".group-card").forEach((card) => {
    const group = cardValue(card, "id");
    const free = freeBatteries(group);
    const model = free.find((battery) => chosenGroup(battery) === group);
    const offered = free.filter((battery) => !model || cardValue(battery, "profile") === cardValue(model, "profile"));
    const list = card.querySelector(".group-batteries");
    const focused = list.contains(document.activeElement) ? document.activeElement.dataset.battery : null;
    const note = document.createElement("small");
    note.className = "field-note";
    note.textContent = t("Two batteries or more, of one model. The system and Home Assistant get the group in their place.");
    list.replaceChildren(...offered.map((battery) => {
      const label = document.createElement("label");
      label.className = "checkbox";
      const input = document.createElement("input");
      input.type = "checkbox";
      input.dataset.battery = cardValue(battery, "id");
      input.checked = chosenGroup(battery) === group;
      input.addEventListener("change", () => {
        battery.querySelector("[data-field=partOf]").dataset.selected = input.checked ? group : "";
      });
      const name = document.createElement("span");
      name.textContent = cardValue(battery, "name") || cardValue(battery, "id");
      label.append(input, name);
      return label;
    }), note);
    if (focused) {
      list.querySelector(`[data-battery="${CSS.escape(focused)}"]`)?.focus();
    }
  });
  document.getElementById("add-battery-group").hidden = !batteriesToJoin().length;
}

// batteriesToJoin returns the batteries of the first model that has two or
// more outside of any group.
function batteriesToJoin() {
  const models = new Map();
  for (const card of freeBatteries("")) {
    const profile = cardValue(card, "profile");
    models.set(profile, [...(models.get(profile) || []), card]);
  }
  return [...models.values()].find((cards) => cards.length > 1) || [];
}

// confirmSecondGroup asks before batteries are joined next to a device of their
// make that may already speak for them all: the station would count them twice.
async function confirmSecondGroup(profile) {
  const reporting = new Set((profileCatalog?.profiles || [])
    .filter((entry) => entry.members && profileVendor(entry.name) === profileVendor(profile)).map((entry) => entry.name));
  const names = [...els.deviceList.querySelectorAll(".device-card")]
    .filter((card) => reporting.has(cardValue(card, "profile")))
    .map((card) => cardValue(card, "name") || cardValue(card, "id"));
  return !names.length || confirmAction(t("Join batteries into a group"), t("Join"), [
    t("Is one of these devices the same batteries as a group: {devices}? Then the station would count them twice.", { devices: names.join(", ") }),
    t("In that case cancel, and remove that device or choose it in \"Part of the battery group\" of each battery, where it is offered."),
  ]);
}

// addBatteryGroup joins such batteries into a new group, named after their
// manufacturer.
async function addBatteryGroup() {
  const batteries = batteriesToJoin();
  if (!batteries.length || !await confirmSecondGroup(cardValue(batteries[0], "profile"))) {
    return;
  }
  const profile = cardValue(batteries[0], "profile");
  const ids = new Set([...els.deviceList.querySelectorAll(".device-card [data-field=id]")].map((input) => input.value.trim()));
  let id = profileVendor(profile).replace(/[^a-z0-9_]/g, "_");
  while (ids.has(id)) {
    id += "_group";
  }
  const vendor = profileCatalog?.profiles?.find((entry) => entry.name === profile)?.manufacturer || profileVendor(profile);
  const card = groupCard({ id, name: vendor });
  batteries[0].before(card);
  batteries.forEach((battery) => {
    battery.querySelector("[data-field=partOf]").dataset.selected = id;
  });
  refreshBusOptions();
  card.dataset.place = batteries[0].dataset.place;
  groupDevices();
  card.querySelector("[data-field=name]").focus();
}

function deviceCard(device) {
  if (device.profile === batteryGroupProfile) {
    return groupCard(device);
  }
  const card = document.createElement("div");
  card.className = "entry-card device-card";
  const profile = device.profile || defaultProfile;
  const vendorField = fieldSelect("Manufacturer", "vendor", vendorOptions(profile));
  const profileField = fieldSelect("Model", "profile", modelOptions(vendorKey(profile), profile), { wide: true });
  const profileNote = document.createElement("small");
  profileNote.className = "field-note profile-note";
  profileNote.hidden = true;
  profileField.append(profileNote);
  const busField = fieldSelect("Bus", "bus", []);
  busField.querySelector("select").dataset.selected = device.bus || "";
  const partOf = fieldSelect("Part of the battery group", "partOf", [], { wide: true });
  partOf.querySelector("select").dataset.selected = device.partOf || "";
  const partOfHint = document.createElement("small");
  partOfHint.className = "field-note";
  partOfHint.textContent = t("A battery inside a group is not counted a second time and is not sent to MQTT: the group is.");
  partOf.append(partOfHint);
  card.append(
    fieldInput("Device ID", "id", device.id, { required: "", pattern: "[a-z0-9_]+", title: "Lowercase letters, digits and _; used in MQTT topics and Home Assistant" }),
    fieldInput("Name", "name", device.name, { required: "" }),
    busField,
    fieldInput("Slave ID", "slaveId", device.slaveId ?? 1, { type: "number", min: "0", max: "247", required: "", title: "1-247; 0 only for the Seplos system data over Bluetooth and for the first of linked JK or RFN batteries" }),
    vendorField,
    profileField,
    partOf,
    fieldInput("MQTT topic prefix", "topicPrefix", device.topicPrefix, { wide: true, placeholder: "default: <topic prefix>/<device ID>" }),
    deviceActions(card),
  );
  addConnectionTest(card, card.querySelector(".entry-actions"));
  const members = document.createElement("button");
  members.type = "button";
  members.className = "action-button tonal members-button";
  members.textContent = t("Add the group's batteries");
  members.title = t("Adds each battery the group reports as a device; check the names and save.");
  members.hidden = true;
  members.addEventListener("click", () => addMembers(card));
  card.querySelector(".test-button").after(members);
  const vendorSelect = vendorField.querySelector("select");
  vendorSelect.addEventListener("change", () => {
    const profileSelect = profileField.querySelector("select");
    profileSelect.replaceChildren(...modelOptions(vendorSelect.value, ""));
  });
  return card;
}

// missingMembers lists the batteries a group reports that its form lacks:
// their addresses on the group's bus, and the card already there, if any. It
// is empty for a group not saved yet or changed since, whose status is not
// the form's.
function missingMembers(card) {
  const device = (latestStatus?.devices || []).find((item) => item.id === cardValue(card, "id"));
  const bus = cardValue(card, "bus");
  const members = device?.groupMembers;
  if (!members || members.count < 2 || cardValue(card, "partOf")
    || device.bus !== bus || device.profile !== cardValue(card, "profile") || device.slaveId !== Number(cardValue(card, "slaveId"))) {
    return [];
  }
  const cards = [...els.deviceList.querySelectorAll(".device-card")];
  return Array.from({ length: members.count }, (_, index) => {
    const slaveId = members.firstSlave + index;
    const taken = cards.find((other) => cardValue(other, "bus") === bus && Number(cardValue(other, "slaveId")) === slaveId);
    return { number: index + 1, slaveId, profile: members.profile, taken };
  }).filter(({ taken, profile }) => !taken || (cardValue(taken, "profile") === profile && !cardValue(taken, "partOf")));
}

// addMembers puts the missing batteries into the form after the group's card;
// one that is there already on its own joins the group and keeps its name.
function addMembers(card) {
  const group = { id: cardValue(card, "id"), name: cardValue(card, "name"), bus: cardValue(card, "bus") };
  const ids = new Set([...els.deviceList.querySelectorAll(".device-card [data-field=id]")].map((input) => input.value.trim()));
  let after = card;
  let first = null;
  for (const { number, slaveId, profile, taken } of missingMembers(card)) {
    let member = taken;
    if (member) {
      member.querySelector("[data-field=partOf]").dataset.selected = group.id;
    } else {
      let id = `${group.id}_${number}`;
      while (ids.has(id)) {
        id += "_b";
      }
      ids.add(id);
      member = deviceCard({ id, name: `${group.name} ${number}`, bus: group.bus, slaveId, profile, partOf: group.id });
      after.after(member);
      after = member;
    }
    first ??= member;
  }
  refreshBusOptions();
  renderProfileHint();
  first?.querySelector("[data-field=name]").focus();
}

function refreshMemberButtons() {
  els.deviceList.querySelectorAll(".device-card:not(.group-card)").forEach((card) => {
    card.querySelector(".members-button").hidden = missingMembers(card).length === 0;
  });
}

function refreshProfileNotes() {
  els.deviceList.querySelectorAll(".device-card:not(.group-card)").forEach((card) => {
    const text = profileNotes[cardValue(card, "profile")];
    const note = card.querySelector(".profile-note");
    note.hidden = !text;
    note.textContent = text ? t(text) : "";
  });
}

// refreshGroupOptions offers each battery the groups that report for such ones.
// The field is hidden where there is nothing to choose; a chosen one that is
// no longer in the form, or is no group, stays listed, so that it is seen and
// changed.
function refreshGroupOptions() {
  groupDevices();
  refreshProfileNotes();
  const profiles = new Map((profileCatalog?.profiles || []).map((entry) => [entry.name, entry]));
  const cards = [...els.deviceList.querySelectorAll(".device-card")].map((card) => {
    const select = card.querySelector("[data-field=partOf]");
    const profile = profiles.get(cardValue(card, "profile"));
    const id = cardValue(card, "id");
    return {
      card,
      select,
      id,
      name: cardValue(card, "name"),
      profile: profile?.name,
      members: isGroupCard(card) ? groupModel(id) : profile?.members,
      chosen: chosenGroup(card),
    };
  });
  for (const { card, select, id, profile, chosen } of cards) {
    if (!select) {
      continue;
    }
    const groups = cards.filter((other) => other.id && other.id !== id && ((profile && other.members === profile) || other.id === chosen));
    select.replaceChildren(
      new Option(t("None: a battery of its own"), "", false, !chosen),
      ...groups.map((group) => new Option(group.name || group.id, group.id, false, group.id === chosen)),
    );
    if (chosen && !groups.some((group) => group.id === chosen)) {
      select.append(new Option(t("{id} (missing)", { id: chosen }), chosen, false, true));
    }
    delete select.dataset.selected;
    const field = select.closest("label");
    field.hidden = !chosen && !groups.length;
    field.querySelector(".field-note").hidden = !chosen;
    // Not sent to MQTT, a battery inside a group has no topics.
    card.querySelector("[data-field=topicPrefix]").closest("label").hidden = Boolean(chosen);
  }
  refreshMemberButtons();
  refreshGroupCards();
}

// groupModel returns the profile of the batteries in a computed group.
function groupModel(id) {
  const battery = [...els.deviceList.querySelectorAll(".device-card")].find((card) => id && chosenGroup(card) === id);
  return battery && cardValue(battery, "profile");
}

els.deviceList.addEventListener("change", refreshGroupOptions);

// refreshBusOptions fills each device's bus list with the bus IDs entered
// above, keeping the chosen bus where it still exists.
function refreshBusOptions() {
  const ids = [...els.busList.querySelectorAll(".bus-card [data-field=id]")]
    .map((input) => input.value.trim())
    .filter(Boolean);
  els.deviceList.querySelectorAll("[data-field=bus]").forEach((select) => {
    const chosen = select.value || select.dataset.selected || ids[0] || "";
    select.replaceChildren(...ids.map((id) => new Option(id, id, false, id === chosen)));
    if (chosen && !ids.includes(chosen)) {
      select.append(new Option(t("{id} (missing)", { id: chosen }), chosen, false, true));
    }
  });
  refreshGroupOptions();
}

function addBus() {
  const ids = new Set([...els.busList.querySelectorAll(".bus-card [data-field=id]")].map((input) => input.value.trim()));
  let index = ids.size + 1;
  while (ids.has(`bus${index}`)) {
    index += 1;
  }
  els.busList.append(busCard({ id: `bus${index}`, networkProtocol: "rtu", baudRate: 9600, parity: "N", timeout: "3s" }));
  refreshBusOptions();
}

function addDevice() {
  const ids = new Set([...els.deviceList.querySelectorAll(".device-card [data-field=id]")].map((input) => input.value.trim()));
  let index = ids.size + 1;
  while (ids.has(`device${index}`)) {
    index += 1;
  }
  const firstBus = els.busList.querySelector(".bus-card [data-field=id]")?.value.trim() || "";
  const slaves = [...els.deviceList.querySelectorAll("[data-field=slaveId]")].map((input) => Number(input.value));
  const card = deviceCard({
    id: `device${index}`,
    name: t("Device {n}", { n: index }),
    bus: firstBus,
    slaveId: Math.max(0, ...slaves) + 1,
    profile: defaultProfile,
  });
  card.dataset.place = "new";
  els.deviceList.append(card);
  refreshBusOptions();
  renderProfileHint();
  card.querySelector("[data-field=name]").focus();
}

function fillConfigForm(cfg) {
  latestConfig = cfg;
  currentMode = cfg.mode || "full";
  applyAccess();
  els.busList.replaceChildren(...(cfg.buses || []).map(busCard));
  els.deviceList.replaceChildren(...(cfg.devices || []).map(deviceCard));
  refreshDeviceMoves();
  els.stormDevice.dataset.selected = cfg.stormCharge?.device || "";
  refreshStormDeviceOptions();
  // The counter flag of before is the counter mode.
  els.systemBatteryMode.value = cfg.system?.batteryCounter && (cfg.system?.batteryMode || "standard") === "standard"
    ? "counter" : cfg.system?.batteryMode || "standard";
  els.systemBatteryFullVoltage.value = cfg.system?.batteryFullVoltage || "";
  els.systemBatteryFullCurrent.value = cfg.system?.batteryFullCurrentA || "";
  els.systemBatteryFullMinutes.value = cfg.system?.batteryFullMinutes || "";
  els.systemBatteryReserve.value = cfg.system?.batteryReserveSoc ?? 10;
  els.systemBatteryCapacity.value = cfg.system?.batteryCapacityAh || "";
  showBatteryCounterFields();
  fillTariff(cfg.tariff || {});
  fillOutages(cfg.outages || {}, cfg.site || {});
  fillNotifications(cfg.notifications || {});
  els.nightChargeFullBeforeOutage.checked = Boolean(cfg.stormCharge?.night?.fullBeforeOutage);
  const before = cfg.stormCharge?.beforeOutage || {};
  els.outageChargeEnabled.checked = Boolean(before.enabled);
  els.outageChargeTarget.value = before.targetSoc || "";
  els.outageChargeCurrent.value = before.maxCurrentA || "";
  els.outageChargeFinish.value = before.finishBeforeMinutes || "";
  els.outageChargeTarget.placeholder = cfg.stormCharge?.targetSoc ?? 95;
  els.outageChargeCurrent.placeholder = cfg.stormCharge?.maxCurrentA ?? 50;
  const night = cfg.stormCharge?.night || {};
  els.nightChargeEnabled.checked = Boolean(night.enabled);
  els.nightChargeTarget.value = night.targetSoc || "";
  els.nightChargeCurrent.value = night.maxCurrentA || "";
  els.nightChargeTarget.placeholder = cfg.stormCharge?.targetSoc ?? 95;
  els.nightChargeCurrent.placeholder = cfg.stormCharge?.maxCurrentA ?? 50;
  els.clockSyncAuto.checked = Boolean(cfg.clockSync?.auto);
  els.clockSyncMaxDrift.value = clockMaxDriftSeconds(cfg.clockSync?.maxDrift);
  refreshClockSection();
  refreshBusOptions();
  renderProfileHint();
  els.mqttBroker.value = cfg.mqtt.broker;
  els.mqttUsername.value = cfg.mqtt.username;
  els.mqttPassword.value = cfg.mqtt.password;
  els.mqttClientID.value = cfg.mqtt.clientId;
  els.mqttTopicPrefix.value = cfg.mqtt.topicPrefix;
  els.mqttDiscoveryPrefix.value = cfg.mqtt.discoveryPrefix;
  els.loggingLevel.value = cfg.logging.level;
  els.mqttRetain.checked = cfg.mqtt.retain;
  refreshAdvanced();
  // Something is missing in a folded part, such as the coordinates.
  els.configForm.querySelectorAll(".config-more .warning-hint:not([hidden]):not(.information-note)").forEach((hint) => {
    hint.closest(".config-more").open = true;
  });
}

// hasOutageSchedule reports whether the form has a source of planned
// outages; weather warnings start no charge.
function hasOutageSchedule() {
  return collectOutages().sources.some((source) => !["meteoalarm", "nws"].includes(source.type));
}

// refreshChargeBasis says at each charge plan what it goes by, the night of
// the tariff or the outage schedule, and where to set it. Without it the
// plan cannot be turned on.
function refreshChargeBasis() {
  const show = (plan, checkbox, ready, text) => {
    const line = document.getElementById(`${plan}-charge-basis`);
    line.classList.toggle("warning-hint", !ready);
    line.querySelector("span").textContent = text;
    line.querySelector("a").textContent = t(ready ? "Change" : "Set");
    checkbox.disabled = !ready && !checkbox.checked;
  };
  const tariff = collectTariff();
  const night = Boolean(tariff?.dayPrice > 0 && tariff.nightStart);
  show("night", els.nightChargeEnabled, night, night
    ? t("Night by the tariff: {start}–{end}.", { start: tariff.nightStart, end: tariff.nightEnd })
    : t("First set the day price and the night in the tariff."));
  const schedule = hasOutageSchedule();
  const queue = els.outagesSource.value && !els.outagesQueueRow.hidden;
  show("outage", els.outageChargeEnabled, schedule, !schedule ? t("First choose the outage schedule.")
    : queue ? t("By the outage schedule: {source}, queue {queue}.", { source: els.outagesSource.selectedOptions[0].text, queue: els.outagesGroup.value.trim() || "–" })
    : t("By the outage calendar."));
  els.nightChargeFullBeforeOutage.disabled = !schedule && !els.nightChargeFullBeforeOutage.checked;
  const devices = latestStatus?.devices || [];
  document.getElementById("charge-no-device").hidden = !devices.length || devices.some((device) => device.gridCharge);
}

// refreshAdvanced says at each folded part of the form how many of its
// settings differ from the default, so that none is lost there, and shows
// the target and current of a charge plan only while the plan is on. A
// control's data-default holds its default, or several apart by "|".
function refreshAdvanced() {
  refreshChargeBasis();
  document.getElementById("night-charge-fields").hidden = !els.nightChargeEnabled.checked;
  document.getElementById("outage-charge-fields").hidden = !els.outageChargeEnabled.checked;
  els.configForm.querySelectorAll(".config-more").forEach((part) => {
    const changed = [...part.querySelectorAll("[data-default]")].filter((control) => {
      const value = control.type === "checkbox" ? (control.checked ? "on" : "off") : control.value.trim();
      return !control.closest("[hidden]") && !control.dataset.default.split("|").includes(value);
    }).length;
    part.querySelector(".config-more-count").textContent = changed ? t("· changed: {count}", { count: changed }) : "";
  });
}

function cardValue(card, field) {
  return card.querySelector(`[data-field=${field}]`)?.value.trim() ?? "";
}

function collectConfigForm() {
  return {
    // The mode is changed by its own card, not by this form.
    mode: latestConfig?.mode || undefined,
    buses: [...els.busList.querySelectorAll(".bus-card")].map((card) => ({
      id: cardValue(card, "id"),
      port: cardValue(card, "port"),
      networkProtocol: cardValue(card, "networkProtocol"),
      baudRate: Number(cardValue(card, "baudRate")),
      dataBits: Number(card.dataset.dataBits) || 8,
      parity: cardValue(card, "parity"),
      stopBits: Number(card.dataset.stopBits) || 1,
      timeout: cardValue(card, "timeout"),
      ...(["esphome_ble", "bluez_ble"].includes(cardValue(card, "networkProtocol")) ? {
        bleAddress: cardValue(card, "bleAddress"),
        apiKey: (cardValue(card, "networkProtocol") === "esphome_ble" && cardValue(card, "apiKey")) || undefined,
        bleNotifyUuid: cardValue(card, "bleNotifyUuid") || undefined,
        bleWriteUuid: cardValue(card, "bleWriteUuid") || undefined,
      } : {}),
      ...(cardValue(card, "networkProtocol") === "solarman_v5" ? {
        loggerSerial: Number(cardValue(card, "loggerSerial")),
      } : {}),
    })),
    devices: [...els.deviceList.querySelectorAll(".device-card")].map((card) => ({
      id: cardValue(card, "id"),
      name: cardValue(card, "name"),
      bus: cardValue(card, "bus"),
      slaveId: Number(cardValue(card, "slaveId")),
      profile: cardValue(card, "profile"),
      partOf: cardValue(card, "partOf") || undefined,
      topicPrefix: cardValue(card, "topicPrefix") || undefined,
    })),
    system: {
      ...(latestConfig?.system || {}),
      batteryMode: els.systemBatteryMode.value,
      batteryReserveSoc: els.systemBatteryReserve.value === "" ? undefined : Number(els.systemBatteryReserve.value),
      batteryCapacityAh: Number(els.systemBatteryCapacity.value) || undefined,
      batteryFullVoltage: counterMode() ? Number(els.systemBatteryFullVoltage.value) || undefined : undefined,
      batteryFullCurrentA: counterMode() ? Number(els.systemBatteryFullCurrent.value) || undefined : undefined,
      batteryFullMinutes: counterMode() ? Number(els.systemBatteryFullMinutes.value) || undefined : undefined,
    },
    polling: latestConfig?.polling || {
      fastInterval: "15s",
      slowInterval: "1m",
      reconnectDelay: "5s",
    },
    mqtt: {
      broker: els.mqttBroker.value.trim(),
      username: els.mqttUsername.value,
      password: els.mqttPassword.value,
      clientId: els.mqttClientID.value.trim(),
      topicPrefix: els.mqttTopicPrefix.value.trim(),
      discoveryPrefix: els.mqttDiscoveryPrefix.value.trim(),
      retain: els.mqttRetain.checked,
    },
    // Its own card changes it, see access.js.
    http: latestConfig?.http,
    logging: {
      level: els.loggingLevel.value,
    },
    clockSync: collectClockSync(),
    tariff: collectTariff(),
    outages: collectOutages(),
    site: collectSite(),
    notifications: collectNotifications(),
    stormCharge: {
      ...(latestConfig?.stormCharge || { targetSoc: 95, maxCurrentA: 50, timeout: "4h" }),
      device: els.stormDevice.value || undefined,
      beforeOutage: {
        enabled: (els.outageChargeEnabled.checked && hasOutageSchedule()) || undefined,
        targetSoc: Number(els.outageChargeTarget.value) || undefined,
        maxCurrentA: Number(els.outageChargeCurrent.value) || undefined,
        finishBeforeMinutes: Number(els.outageChargeFinish.value) || undefined,
      },
      night: {
        enabled: els.nightChargeEnabled.checked || undefined,
        fullBeforeOutage: (els.nightChargeFullBeforeOutage.checked && hasOutageSchedule()) || undefined,
        targetSoc: Number(els.nightChargeTarget.value) || undefined,
        maxCurrentA: Number(els.nightChargeCurrent.value) || undefined,
      },
    },
  };
}

// configFormProblems lists the visible fields that fail their checks. The
// form skips the browser's own validation: that silently blocks the submit
// when the bad field is hidden or out of view, so here every problem is
// named next to the button and the first one is focused.
function configFormProblems() {
  els.configForm.querySelectorAll(".invalid").forEach((el) => el.classList.remove("invalid"));
  const problems = [];
  els.configForm.querySelectorAll("input, select, textarea").forEach((control) => {
    if (control.closest("[hidden]") || control.disabled || control.checkValidity()) {
      return;
    }
    control.classList.add("invalid");
    const card = control.closest(".entry-card");
    const label = control.closest("label")?.querySelector("span")?.textContent || control.name || t("Field");
    let where = "";
    if (card) {
      const kind = t(card.classList.contains("bus-card") ? "Bus" : "Device");
      const id = card.querySelector("[data-field=id]")?.value.trim();
      where = `${kind} ${id || t("(new)")}: `;
    }
    problems.push({ control, text: `${where}${label}: ${control.validationMessage}` });
  });
  return problems;
}

async function saveConfig(event) {
  event.preventDefault();
  const problems = configFormProblems();
  if (problems.length) {
    els.saveResult.textContent = problems.map((problem) => problem.text).join("; ");
    const group = problems[0].control.closest("[data-settings-group]")?.dataset.settingsGroup;
    if (group && group !== groupTabs.settings) {
      setGroupTab("settings", group);
    }
    problems.forEach(({ control }) => {
      const part = control.closest(".config-more");
      if (part) part.open = true;
    });
    problems[0].control.focus();
    problems[0].control.scrollIntoView({ block: "center", behavior: "smooth" });
    return;
  }
  els.saveResult.textContent = t("Saving...");
  try {
    const cfg = collectConfigForm();
    await fetchJSON("api/v1/config", {
      method: "PUT",
      body: JSON.stringify(cfg),
    });
    const waits = currentMode === "information" && (cfg.stormCharge.night.enabled || cfg.stormCharge.beforeOutage.enabled);
    els.saveResult.textContent = t(waits ? "Saved. The grid charge stays off until you turn the full mode on." : "Configuration saved.");
    await Promise.all([loadConfig(), loadStatus(), loadPorts()]);
    // A new device's entities reach Home Assistant through MQTT discovery
    // within seconds.
    window.setTimeout(() => syncHADashboard(), 20 * 1000);
  } catch (error) {
    els.saveResult.textContent = error.message;
  }
}

// A turned phone or a resized window changes which strips overflow.
window.addEventListener("resize", () => {
  document.querySelectorAll(".live-tabs").forEach(markTabStripEdges);
});

// A strip in a hidden view has no size; fit it once its view opens.
window.addEventListener("heliodash:tab", () => {
  window.requestAnimationFrame(() => {
    document.querySelectorAll(".live-tabs").forEach((nav) => {
      delete nav.dataset.shown;
      fitTabStrip(nav);
    });
  });
});

// initNavigation wires the tabs and the rail, which shows its labels unless
// it was collapsed to icons in this browser.
function initNavigation() {
  const setCollapsed = (collapsed) => {
    document.body.classList.toggle("rail-collapsed", collapsed);
    els.railToggle.setAttribute("aria-expanded", String(!collapsed));
  };
  setCollapsed(localStorage.getItem("heliodashRailCollapsed") === "true");
  els.railToggle.addEventListener("click", () => {
    const collapsed = !document.body.classList.contains("rail-collapsed");
    setCollapsed(collapsed);
    localStorage.setItem("heliodashRailCollapsed", String(collapsed));
  });
  // A click outside the open service status closes it.
  document.addEventListener("click", (event) => {
    if (els.topStatus.open && !els.topStatus.contains(event.target)) {
      els.topStatus.open = false;
    }
  });

  document.querySelectorAll("[data-tab]").forEach((button) => {
    button.addEventListener("click", () => activateTab(button.dataset.tab));
  });

  document.querySelectorAll("[data-copy-target]").forEach((button) => {
    button.addEventListener("click", async () => {
      const target = document.getElementById(button.dataset.copyTarget);
      await copyText(target.textContent);
      const previous = button.textContent;
      button.textContent = t("Copied");
      window.setTimeout(() => {
        button.textContent = previous;
      }, 1200);
    });
  });

  document.querySelectorAll('input[name="ha-yaml-mode"]').forEach((input) => {
    input.checked = input.value === haYamlMode;
    input.addEventListener("change", () => {
      haYamlMode = input.value;
      localStorage.setItem("srneHaYamlMode", haYamlMode);
      if (latestStatus) {
        renderHAConfig(latestStatus);
      }
    });
  });
}

// Settings and Tools show one group at a time, chosen by the tabs at their
// top: general, security, devices, battery, energy (tariff and outages), notifications
// or service (MQTT and Home Assistant); raw, registers, profiles or
// diagnostics. The settings form stays one, saved by one button, so a field
// of another group is still checked.
const groupTabs = { settings: "general", tools: "raw" };

function setGroupTab(name, tab) {
  const view = document.getElementById(`view-${name}`);
  const attribute = `${name}Tab`;
  const buttons = [...view.querySelectorAll(`[data-${name}-tab]`)];
  // The information mode hides some of the tabs, and Security needs a login.
  const shown = buttons.filter((button) => !button.hidden && (currentMode !== "information" || !button.classList.contains("full-only")));
  if (!shown.some((button) => button.dataset[attribute] === tab)) {
    tab = shown[0].dataset[attribute];
  }
  groupTabs[name] = tab;
  buttons.forEach((button) => {
    const active = button.dataset[attribute] === tab;
    button.classList.toggle("active", active);
    button.setAttribute("aria-selected", String(active));
  });
  view.querySelectorAll(`[data-${name}-group]`).forEach((group) => {
    group.classList.toggle("group-hidden", !group.dataset[`${name}Group`].split(" ").includes(tab));
  });
  if (name === "settings") {
    document.getElementById("config-panel").classList.toggle("group-hidden", tab === "general" || tab === "security");
  }
  if (view.classList.contains("active")) {
    window.history.replaceState(null, "", viewHash(name));
  }
}

// viewHash is the link to a view as it is now; the first tab goes unnamed,
// and so does a device, for a reload to open the whole system.
function viewHash(view) {
  const tab = groupTabs[view];
  return !tab || tab === "general" || tab === "raw" ? `#${view}` : `#${view}/${tab}`;
}

// linkedView reads the view and its tab from the address. RAW data and the
// Home Assistant YAML were views of their own before 0.19.0.
function linkedView() {
  const [view, tab] = window.location.hash.slice(1).split("/");
  return { raw: ["tools", "raw"], ha: ["settings", "service"] }[view] || [view, tab];
}

function activateTab(tab) {
  // A view the role or the mode hides is not opened, by a link either.
  const button = document.querySelector(`.rail-item[data-tab="${tab}"]`);
  if (tab !== "live" && button && getComputedStyle(button).display === "none") {
    tab = "live";
  }
  document.querySelectorAll("[data-tab]").forEach((button) => {
    button.classList.toggle("active", button.dataset.tab === tab);
  });
  document.querySelectorAll(".tab-view").forEach((view) => {
    view.classList.toggle("active", view.id === `view-${tab}`);
  });
  window.history.replaceState(null, "", viewHash(tab));
  // history.js loads its charts only while its tab is shown.
  window.dispatchEvent(new CustomEvent("heliodash:tab", { detail: tab }));
  if (latestStatus) {
    renderHAConfig(latestStatus);
  }
}

// startClock shows the current date and time in the header, in the
// browser's time zone, and ticks on each second.
function startClock() {
  const tick = () => {
    const now = new Date();
    els.topClock.textContent = now.toLocaleString(dateLocale);
    els.topClock.dateTime = now.toISOString();
    window.setTimeout(tick, 1000 - (now.getTime() % 1000));
  };
  tick();
}

function startAutoRefresh() {
  loadOutages();
  if (refreshTimer) {
    window.clearInterval(refreshTimer);
  }
  refreshTimer = window.setInterval(() => {
    loadStatus().catch((error) => {
      els.saveResult.textContent = error.message;
    });
  }, REFRESH_INTERVAL_MS);
}

// setupDiagnostics makes the diagnostics file and shows it before it is
// downloaded or copied; it is not sent anywhere.
function setupDiagnostics() {
  const el = (id) => document.getElementById(`diagnostics-${id}`);
  const show = (on) => ["download", "copy", "text", "where"].forEach((id) => { el(id).hidden = !on; });
  let name = "";
  el("make").addEventListener("click", async () => {
    el("make").disabled = true;
    el("result").textContent = t("Loading…");
    try {
      const response = await fetch("api/v1/diagnostics");
      if (response.status === 401) window.location.reload();
      const text = await response.text();
      if (!response.ok) throw new Error(t("Request failed: {status}", { status: response.status }));
      const now = new Date();
      const two = (n) => String(n).padStart(2, "0");
      name = `heliodash-diagnostics-${now.getFullYear()}${two(now.getMonth() + 1)}${two(now.getDate())}-${two(now.getHours())}${two(now.getMinutes())}.txt`;
      el("text").textContent = text;
      el("result").textContent = t("Look it through before you share it.");
      show(true);
    } catch (error) {
      show(false);
      el("result").textContent = error.message;
    } finally {
      el("make").disabled = false;
    }
  });
  el("download").addEventListener("click", () => {
    downloadText(name, el("text").textContent);
  });
  el("copy").addEventListener("click", async () => {
    await copyText(el("text").textContent);
    el("result").textContent = t("Copied");
  });
}

function downloadText(name, text) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
  link.download = name;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

async function copyText(text) {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return;
    } catch {
      // Fall back to a temporary textarea for non-secure HTTP contexts.
    }
  }
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.style.position = "fixed";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);
  textarea.focus();
  textarea.select();
  document.execCommand("copy");
  textarea.remove();
}

function valueText(item) {
  if (!item) {
    return "-";
  }
  return `${tValue(item.rendered)}${item.unit ? ` ${item.unit}` : ""}`;
}

function setDefinitionList(id, rows) {
  const el = document.getElementById(id);
  if (!el) {
    return;
  }
  el.innerHTML = rows.map(([label, value]) => `
    <dt>${escapeHTML(t(label))}</dt>
    <dd>${escapeHTML(String(value))}</dd>
  `).join("");
}

function serviceSummary(service) {
  if (!service) {
    return "unknown";
  }
  if (service.lastError) {
    return `${service.status} (${service.lastError})`;
  }
  return service.status;
}

// confirmAction asks before something is taken away. Cancel has the focus,
// so that a stray Enter changes nothing. With an option it also shows a
// checkbox, and resolves to "option" when that was ticked.
function confirmAction(title, action, messages, option = "") {
  return new Promise((resolve) => {
    const dialog = document.createElement("dialog");
    dialog.className = "confirm-dialog";
    dialog.innerHTML = `
      <form method="dialog">
        <h2>${escapeHTML(title)}</h2>
        ${messages.map((message) => `<p>${escapeHTML(message)}</p>`).join("")}
        ${option ? `<label class="confirm-dialog-option"><input type="checkbox"> <span>${escapeHTML(option)}</span></label>` : ""}
        <div class="confirm-dialog-actions">
          <button class="action-button" value="cancel" type="submit" autofocus>${escapeHTML(t("Cancel"))}</button>
          <button class="action-button danger" value="confirm" type="submit">${escapeHTML(action)}</button>
        </div>
      </form>`;
    dialog.addEventListener("close", () => {
      const ticked = dialog.querySelector(".confirm-dialog-option input")?.checked;
      dialog.remove();
      resolve(dialog.returnValue === "confirm" && (ticked ? "option" : true));
    });
    document.body.append(dialog);
    dialog.showModal();
  });
}

// confirmByTyping asks for the device's ID before an action that restarts
// it, so that neither a stray click nor the wrong device in the picker can
// set it off: the action button stays disabled until the ID is typed.
function confirmByTyping(title, action, message, device) {
  const expected = device?.id || "";
  if (!expected) {
    return Promise.resolve(window.confirm(message || title));
  }
  return new Promise((resolve) => {
    const dialog = document.createElement("dialog");
    dialog.className = "confirm-dialog";
    dialog.innerHTML = `
      <form method="dialog">
        <h2>${escapeHTML(title)}: ${escapeHTML(deviceLabel(device))}</h2>
        ${message ? `<p>${escapeHTML(message)}</p>` : ""}
        <label>
          <span>${t("Type the device ID {id} to confirm.", { id: `<code>${escapeHTML(expected)}</code>` })}</span>
          <input type="text" autocomplete="off" autocapitalize="off" spellcheck="false">
        </label>
        <div class="confirm-dialog-actions">
          <button class="action-button" value="cancel" type="submit">${escapeHTML(t("Cancel"))}</button>
          <button class="action-button" value="confirm" type="submit" disabled>${escapeHTML(action || title)}</button>
        </div>
      </form>`;
    const input = dialog.querySelector("input");
    const confirmButton = dialog.querySelector('button[value="confirm"]');
    input.addEventListener("input", () => {
      confirmButton.disabled = input.value.trim() !== expected;
    });
    // Enter would submit with the first button, Cancel: it confirms
    // instead, once the ID matches.
    input.addEventListener("keydown", (event) => {
      if (event.key !== "Enter") {
        return;
      }
      event.preventDefault();
      if (!confirmButton.disabled) {
        dialog.close("confirm");
      }
    });
    dialog.addEventListener("close", () => {
      const ok = dialog.returnValue === "confirm" && input.value.trim() === expected;
      dialog.remove();
      resolve(ok);
    });
    document.body.append(dialog);
    dialog.showModal();
    input.focus();
  });
}

// renderBuildVersion shows which build this panel is of, to tell one instance
// from another: at the bottom of the side menu, or of the page on a phone,
// which has no such menu. The tooltip has the commit and the date.
function renderBuildVersion(build) {
  const version = build?.version || "";
  const title = [["Version", version], ["Commit", build?.commit], ["Build date", build?.buildDate]]
    .filter(([, value]) => value && value !== "unknown")
    .map(([name, value]) => `${t(name)}: ${value}`)
    .join("\n");
  els.buildVersions.forEach((element) => {
    element.hidden = !version;
    const label = document.createElement("span");
    label.className = "build-version-label";
    label.textContent = `${t("Version")} `;
    element.replaceChildren(label, version.replace(/^v(?=\d)/, ""));
    element.title = title;
  });
}

// updateSourceLinks points the footer at the source of the running version:
// its release tag, else its commit. A local build knows neither and keeps
// the links to main.
function updateSourceLinks(build) {
  const release = /^v?(\d+\.\d+\.\d+)$/.exec(build?.version || "");
  const commit = /^[0-9a-f]{7,40}$/.exec(build?.commit || "");
  const ref = release ? `v${release[1]}` : commit?.[0];
  if (!ref) {
    return;
  }
  document.querySelectorAll(".app-footer a[data-source-path]").forEach((link) => {
    const repository = link.href.replace(/\/(blob|tree)\/.*$/, "").replace(/\/$/, "");
    const path = link.dataset.sourcePath;
    link.href = path ? `${repository}/blob/${ref}/${path}` : `${repository}/tree/${ref}`;
  });
}

function confirmationMessageForControl(item) {
  if (item.id === "reset_machine") {
    return t("Are you sure you want to reset the inverter controller?");
  }
  return "";
}

function confirmationMessageForWrite(id, value, input) {
  const points = latestStatus?.telemetry || [];
  const alsoChanges = points.find((item) => item.id === id)?.alsoChanges || [];
  if (alsoChanges.length > 0) {
    const names = alsoChanges.map((other) => t(points.find((item) => item.id === other)?.name || other));
    return t("The inverter changes these settings along with this one: {names}. Set them again after the write if they should differ. Write now?", { names: names.join(", ") });
  }
  if ((id === "timed_utility_charging" || id === "timed_discharging") && String(value) === "1") {
    return id === "timed_utility_charging"
      ? t("Enable time-slot charging? The inverter switches its output source mode: to SBU, or to UTI if time-slot discharging is also enabled. Check that the slots and the inverter clock are right.")
      : t("Enable time-slot discharging? The inverter switches its output source mode to UTI and discharges the battery only in the slots. Check that the slots and the inverter clock are right.");
  }
  if (id === "ac_input_range") {
    return String(value) === "0"
      ? t("Change the AC input range to APL (90-280 V)? The inverter then passes a low or unstable grid voltage on to the load. Sensitive equipment may not tolerate it.")
      : t("Change the AC input range to UPS (170-280 V)? With the grid voltage below the range the inverter runs from the battery and does not charge from the grid.");
  }
  if (id !== "grid_operating_mode") {
    return "";
  }

  const selectedLabel = input?.options?.[input.selectedIndex]?.textContent || value;
  if (String(value) === "1") {
    return t("Enable ON-GRID export? Surplus PV energy may be fed into the utility grid. Confirm that the grid connection and operator requirements are satisfied.");
  }
  return t("Change grid operating mode to \"{label}\"? Power routing may change immediately.", { label: selectedLabel });
}

function formatUpdatedAt(value) {
  if (!value) {
    return t("n/a");
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return t("n/a");
  }
  return date.toLocaleString(dateLocale);
}

// formatReadTime is the time alone for a value read today, so that it fits a
// card's line; an older one keeps its date.
function formatReadTime(value) {
  const date = new Date(value || NaN);
  return date.toDateString() === new Date().toDateString()
    ? date.toLocaleTimeString(dateLocale)
    : formatUpdatedAt(value);
}

function viewAsListItem(lines) {
  return lines.map((line, index) => {
    if (index === 0) {
      return `  - ${line}`;
    }
    return `    ${line}`;
  }).join("\n");
}

// yamlText quotes a text for YAML: a JSON string is a valid YAML one, so
// colons, quotes and non-Latin letters are safe.
function yamlText(value) {
  return JSON.stringify(String(value));
}

function sanitizeEntity(value) {
  return String(value)
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "");
}

function escapeHTML(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll("\"", "&quot;")
    .replaceAll("'", "&#39;");
}

function escapeAttribute(value) {
  return escapeHTML(value);
}

async function bootstrap() {
  await ensureSession();
  authEls.logout.addEventListener("click", logout);
  authEls.passwordForm.addEventListener("submit", changePassword);
  authEls.guestForm.addEventListener("submit", setGuestPassword);
  authEls.guestRemove.addEventListener("click", () => sendGuestPassword(""));
  authEls.modeForm.addEventListener("submit", saveMode);
  authEls.modeForm.addEventListener("change", () => {
    authEls.modeSave.disabled = authEls.modeForm.querySelector('input[name="mode"]:checked')?.value === currentMode;
  });
  applyAccess();
  // The service worker lets a phone install the panel as an app; browsers
  // allow it over HTTPS or on localhost only. Inside a frame, such as Home
  // Assistant's sidebar, there is nothing to install.
  if ("serviceWorker" in navigator && window.isSecureContext && window.top === window) {
    navigator.serviceWorker.register("sw.js").catch(() => {});
  }
  initNavigation();
  setupDiagnostics();
  // A link such as /#history opens that tab, /#live/<device> a device tab
  // of Live data.
  const [linkedTab, linkedDevice] = linkedView();
  if (linkedTab === "live") {
    liveTab = linkedDevice ? decodeURIComponent(linkedDevice) : "system";
  }
  for (const name of Object.keys(groupTabs)) {
    document.querySelectorAll(`[data-${name}-tab]`).forEach((button) => {
      button.addEventListener("click", () => setGroupTab(name, button.dataset[`${name}Tab`]));
    });
    setGroupTab(name, linkedTab === name && linkedDevice ? linkedDevice : groupTabs[name]);
  }
  // A link followed in an open panel, such as #settings/battery.
  window.addEventListener("hashchange", () => {
    const [view, tab] = linkedView();
    if (groupTabs[view]) {
      activateTab(view);
      setGroupTab(view, tab || "");
    }
  });
  if (liveTab !== "system") {
    selectDevice(liveTab);
  }
  if (linkedTab && document.getElementById(`view-${linkedTab}`)) {
    activateTab(linkedTab);
  }
  els.refreshPorts.addEventListener("click", () => {
    loadPorts().catch((error) => {
      els.saveResult.textContent = error.message;
    });
  });
  els.reloadConfig.addEventListener("click", () => {
    loadConfig().catch((error) => {
      els.saveResult.textContent = error.message;
    });
  });
  els.configForm.noValidate = true;
  els.configForm.addEventListener("submit", saveConfig);
  els.configForm.addEventListener("input", (event) => {
    if (event.target.classList.contains("invalid") && event.target.checkValidity()) {
      event.target.classList.remove("invalid");
    }
  });
  els.configForm.addEventListener("input", refreshAdvanced);
  els.configForm.addEventListener("change", refreshAdvanced);
  els.addBus?.addEventListener("click", addBus);
  els.addDevice?.addEventListener("click", addDevice);
  document.getElementById("add-battery-group")?.addEventListener("click", addBatteryGroup);
  // Adding, removing or renaming a device changes the move buttons and the
  // storm charge choices.
  new MutationObserver(() => {
    refreshDeviceMoves();
    refreshStormDeviceOptions();
  }).observe(els.deviceList, { childList: true });
  els.deviceList.addEventListener("change", (event) => {
    if (event.target.matches("[data-field=id], [data-field=name]")) {
      refreshStormDeviceOptions();
    }
  });
  // The note under the storm charge leads to the setting itself.
  document.querySelector("#storm-device-note a").addEventListener("click", (event) => {
    event.preventDefault();
    activateTab("settings");
    setGroupTab("settings", "charge");
    document.getElementById("storm-device-section").scrollIntoView({ block: "center" });
    els.stormDevice.focus({ preventScroll: true });
  });
  document.querySelectorAll(".view-device-select").forEach((select) => {
    select.addEventListener("change", () => {
      if (select.dataset.withSystem === "controls") {
        controlsTab = select.value === "system" ? "system" : "device";
        renderControlsTab();
        if (controlsTab === "system") {
          syncDeviceSwitch(select);
          return;
        }
      }
      if (select.dataset.withSystem === "ha") {
        haTab = select.value === "system" ? "system" : "device";
        localStorage.setItem("heliodashHaTab", haTab);
        if (haTab === "system") {
          syncDeviceSwitch(select);
          if (latestStatus) {
            renderHAConfig(latestStatus);
          }
          return;
        }
      }
      showDevice(select.value);
    });
  });
  els.stormChargeForm?.addEventListener("submit", startStormCharge);
  els.stormChargeForm?.addEventListener("input", () => {
    stormFormChanged = true;
    els.stormChargeSave.disabled = false;
  });
  els.stormChargeSave?.addEventListener("click", saveStormChargeSettings);
  els.stormChargeCancel?.addEventListener("click", cancelStormCharge);
  els.stormLiveCancel?.addEventListener("click", cancelStormCharge);
  els.stormMaxCurrent?.addEventListener("input", updateStormPowerPreview);
  els.rawDataSearch?.addEventListener("input", () => renderRawData());
  els.rawDataClear?.addEventListener("click", () => {
    els.rawDataSearch.value = "";
    els.rawDataSearch.focus();
    renderRawData();
  });
  els.rawDataPause?.addEventListener("click", () => {
    rawDataPaused = !rawDataPaused;
    els.rawDataPause.textContent = t(rawDataPaused ? "Resume updates" : "Pause updates");
    els.rawDataPause.classList.toggle("paused", rawDataPaused);
    renderRawData(rawDataPaused ? undefined : latestStatus?.telemetry || []);
  });
  els.inverterClockForm?.addEventListener("submit", setInverterClock);
  els.syncInverterClock?.addEventListener("click", syncInverterClock);
  els.refreshInverterClock?.addEventListener("click", loadInverterClock);
  const clockToggle = document.getElementById("toggle-clock-form");
  clockToggle?.addEventListener("click", () => {
    const open = els.inverterClockForm.hidden;
    els.inverterClockForm.hidden = !open;
    clockToggle.setAttribute("aria-expanded", String(open));
    if (open && !els.inverterClockInput.value) {
      els.inverterClockInput.value = localDateTimeInputValue();
    }
  });
  els.useBrowserClock?.addEventListener("click", () => {
    els.inverterClockInput.value = localDateTimeInputValue();
  });
  startClock();
  startAutoRefresh();

  try {
    els.inverterClockInput.value = localDateTimeInputValue();
    // A guest may not read the ports or the device clock.
    await Promise.all(isGuest()
      ? [loadStatus(), loadConfig()]
      : [loadStatus().then(loadInverterClock), loadPorts(), loadConfig()]);
  } catch (error) {
    els.summary.textContent = error.message;
    els.saveResult.textContent = error.message;
  }

  // In an add-on the owner's panel keeps HelioDash's dashboard in Home
  // Assistant up to date: now, and every ten minutes, as entities appear.
  document.getElementById("ha-dashboard-sync")?.addEventListener("click", () => syncHADashboard({ create: true }));
  await loadHADashboardState();
  syncHADashboard();
  window.setInterval(() => syncHADashboard(), 10 * 60 * 1000);
}

bootstrap();
