// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE.

// Settings → General → Access to the panel: where the panel can be opened
// from and its port, from /api/v1/access. Uses fetchJSON, isGuest and
// latestConfig of app.js.
(() => {
  "use strict";

  const t = window.HelioDashI18n?.t || ((text, vars) => String(text ?? "").replace(/\{(\w+)\}/g, (match, key) => (vars && key in vars ? String(vars[key]) : match)));
  const el = (id) => document.getElementById(`access-${id}`);
  const form = el("form");

  const managedNotes = {
    container: "HelioDash runs in a container. The port is set where the container is: change the published port there.",
    "home assistant add-on": "HelioDash is a Home Assistant add-on. Open the panel in Home Assistant's side menu; the port is in the add-on's settings, under Network.",
  };

  const chosenScope = () => form.querySelector("input[name=access-scope]:checked")?.value || "";

  let saved = null;

  function showEdited() {
    const scope = chosenScope();
    el("network-note").hidden = scope !== "network";
    el("save").disabled = !saved || !scope || !el("port").checkValidity()
      || (scope === saved.scope && Number(el("port").value) === saved.port);
  }

  // showNext says how the panel is reached, now or after a restart.
  function showNext() {
    const parts = [];
    if (saved.scope === "custom") {
      parts.push(t("The address {address} was set in the configuration file. A choice here replaces it.", { address: saved.listen }));
    }
    if (saved.restart) {
      parts.push(t("Restart HelioDash for the change to take effect."));
    }
    if (saved.url) {
      parts.push(t(saved.restart ? "Then the panel opens at {url}" : "The panel opens at {url}", { url: saved.url }));
    } else if (saved.scope === "network") {
      parts.push(t("On another device open http://IP:{port}, with this computer's IP address", { port: saved.port }));
    }
    el("next").textContent = parts.join(" ");
    el("next").classList.toggle("warning-hint", saved.restart);
  }

  function show(access) {
    saved = access;
    form.hidden = Boolean(access.managed);
    el("managed").hidden = !access.managed;
    el("managed").textContent = access.managed ? t(managedNotes[access.managed]) : "";
    form.querySelectorAll("input[name=access-scope]").forEach((input) => {
      input.checked = input.value === access.scope;
    });
    el("port").value = access.port || "";
    showNext();
    showEdited();
  }

  async function load() {
    try {
      show(await fetchJSON("api/v1/access"));
      el("panel").hidden = false;
    } catch (error) {
      el("panel").hidden = true;
    }
  }

  async function save(event) {
    event.preventDefault();
    el("save").disabled = true;
    el("result").textContent = t("Saving...");
    try {
      const access = await fetchJSON("api/v1/access", {
        method: "PUT",
        body: JSON.stringify({ scope: chosenScope(), port: Number(el("port").value) }),
      });
      // The big form sends the whole configuration, this part included.
      if (latestConfig?.http) latestConfig.http.listen = access.listen;
      show(access);
      el("result").textContent = t("Configuration saved.");
    } catch (error) {
      el("result").textContent = error.message;
      showEdited();
    }
  }

  form.addEventListener("submit", save);
  form.addEventListener("input", () => {
    el("result").textContent = "";
    showEdited();
  });
  window.addEventListener("heliodash:tab", (event) => {
    if (event.detail === "settings" && !isGuest()) load();
  });
})();
