// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

(() => {
  const STORAGE_KEY = "heliodash_site_lang";
  const THEME_KEY = "heliodash_site_theme";
  const I18N = window.HELIODASH_I18N || { en: {}, uk: {} };

  const SCREENSHOTS = {
    live: {
      base: "web-panel-live",
      url: "http://heliodash.local:8080/#live",
      capKey: "ui_cap_live",
      mobile: false,
    },
    device: {
      base: "web-panel-device",
      url: "http://heliodash.local:8080/#live?device=srne-main",
      capKey: "ui_cap_device",
      mobile: false,
    },
    history: {
      base: "web-panel-history",
      url: "http://heliodash.local:8080/#history",
      capKey: "ui_cap_history",
      mobile: false,
    },
    controls: {
      base: "web-panel-controls",
      url: "http://heliodash.local:8080/#controls",
      capKey: "ui_cap_controls",
      mobile: false,
    },
    mobile: {
      base: "web-panel-mobile",
      url: "http://heliodash.local:8080/#live",
      capKey: "ui_cap_mobile",
      mobile: true,
    },
  };

  // Scenarios modeled after real HelioDash telemetry states
  const SCENARIOS = {
    solar: {
      solarW: "4 820 W",
      gridW: "0 W",
      loadW: "1 640 W",
      soc: 84,
      batPower: "+3 180 W",
      batDir: "charging",
      lineSolar: "active-forward",
      lineGrid: "idle",
      lineLoad: "active-forward",
      lineBattery: "active-forward",
      pills: [
        { key: "flow_pill_pv_charging", cls: "is-solar" },
        { key: "flow_pill_grid_idle", cls: "" },
      ],
      kpiGen: "24.8 kWh",
      kpiLoad: "14.2 kWh",
      kpiEff: "86.4 %",
    },
    storm: {
      solarW: "120 W",
      gridW: "5 840 W",
      loadW: "1 510 W",
      soc: 66,
      batPower: "+4 450 W",
      batDir: "charging",
      lineSolar: "active-forward",
      lineGrid: "active-forward",
      lineLoad: "active-forward",
      lineBattery: "active-forward",
      pills: [
        { key: "flow_pill_storm_active", cls: "is-grid" },
        { key: "flow_pill_grid_active", cls: "is-battery" },
      ],
      kpiGen: "1.4 kWh",
      kpiLoad: "16.5 kWh",
      kpiEff: "79.9 %",
    },
    night: {
      solarW: "0 W",
      gridW: "0 W",
      loadW: "1 280 W",
      soc: 58,
      batPower: "-1 280 W",
      batDir: "discharging",
      lineSolar: "idle",
      lineGrid: "idle",
      lineLoad: "active-forward",
      lineBattery: "active-reverse",
      pills: [
        { key: "flow_pill_offgrid", cls: "is-battery" },
        { key: "flow_pill_discharging", cls: "" },
      ],
      kpiGen: "28.6 kWh",
      kpiLoad: "19.8 kWh",
      kpiEff: "84.1 %",
    },
  };

  let currentLang = detectInitialLang();
  let currentTheme = detectInitialTheme();
  let currentShot = "live";
  let currentScenario = "solar";

  function detectInitialTheme() {
    const params = new URLSearchParams(window.location.search);
    const q = params.get("theme");
    if (q === "light" || q === "dark") return q;

    try {
      const saved = localStorage.getItem(THEME_KEY);
      if (saved === "light" || saved === "dark") return saved;
    } catch (_) {}

    return "light";
  }

  function applyTheme(theme) {
    currentTheme = theme === "dark" ? "dark" : "light";
    document.documentElement.setAttribute("data-theme", currentTheme);

    const metaTheme = document.querySelector('meta[name="theme-color"]');
    if (metaTheme) {
      metaTheme.setAttribute("content", currentTheme === "dark" ? "#101315" : "#ffffff");
    }

    const btn = document.getElementById("theme-toggle");
    if (btn) {
      const label =
        currentTheme === "dark" ? t("theme_to_light") : t("theme_to_dark");
      btn.setAttribute("aria-label", label);
      btn.setAttribute("title", label);
    }
  }

  function toggleTheme() {
    const next = currentTheme === "dark" ? "light" : "dark";
    try {
      localStorage.setItem(THEME_KEY, next);
    } catch (_) {}
    applyTheme(next);
  }

  function detectInitialLang() {
    const params = new URLSearchParams(window.location.search);
    const q = params.get("lang");
    if (q === "en" || q === "uk") return q;

    try {
      const saved = localStorage.getItem(STORAGE_KEY);
      if (saved === "en" || saved === "uk") return saved;
    } catch (_) {}

    const navLangs = navigator.languages || [navigator.language || "en"];
    for (const lang of navLangs) {
      if (String(lang).toLowerCase().startsWith("uk")) {
        return "uk";
      }
    }
    return "en";
  }

  function t(key) {
    const dict = I18N[currentLang] || I18N.en;
    return dict[key] ?? I18N.en[key] ?? key;
  }

  function applyTranslations() {
    document.documentElement.lang = currentLang;
    document.title = t("meta_title");

    const metaDesc = document.querySelector('meta[name="description"]');
    if (metaDesc) metaDesc.setAttribute("content", t("meta_desc"));

    document.querySelectorAll("[data-i18n]").forEach((el) => {
      const key = el.getAttribute("data-i18n");
      el.textContent = t(key);
    });

    const themeBtn = document.getElementById("theme-toggle");
    if (themeBtn) {
      themeBtn.addEventListener("click", toggleTheme);
    }

    document.querySelectorAll("[data-lang-btn]").forEach((btn) => {
      const active = btn.getAttribute("data-lang-btn") === currentLang;
      btn.classList.toggle("active", active);
      btn.setAttribute("aria-pressed", String(active));
    });

    // Update README link in footer to point to the opposite-language README
    const readmeLink = document.getElementById("footer-readme-link");
    if (readmeLink) {
      readmeLink.href =
        currentLang === "uk"
          ? "https://github.com/gorbyo/heliodash/blob/main/README.md"
          : "https://github.com/gorbyo/heliodash/blob/main/README.uk.md";
    }

    applyTheme(currentTheme);
    renderScenario(currentScenario);
    renderScreenshot(currentShot);
  }

  function setLang(lang) {
    if (lang !== "en" && lang !== "uk") return;
    currentLang = lang;
    try {
      localStorage.setItem(STORAGE_KEY, lang);
    } catch (_) {}
    applyTranslations();
  }

  function renderScenario(id) {
    const s = SCENARIOS[id] || SCENARIOS.solar;
    currentScenario = id;

    document.querySelectorAll("[data-scenario]").forEach((btn) => {
      const active = btn.getAttribute("data-scenario") === id;
      btn.classList.toggle("active", active);
      btn.setAttribute("aria-selected", String(active));
    });

    const setText = (elId, val) => {
      const el = document.getElementById(elId);
      if (el) el.textContent = val;
    };

    setText("flow-say", t(`flow_say_${id in SCENARIOS ? id : "solar"}`));
    setText("flow-val-solar", s.solarW);
    setText("flow-val-grid", s.gridW);
    setText("flow-val-load", s.loadW);
    setText("flow-val-soc", `${s.soc} %`);
    setText("flow-val-bat-sub", s.batPower);

    const batSubEl = document.getElementById("flow-val-bat-sub");
    if (batSubEl) {
      batSubEl.classList.toggle("is-discharging", s.batDir !== "charging");
    }

    setText("flow-kpi-gen-val", s.kpiGen);
    setText("flow-kpi-load-val", s.kpiLoad);
    setText("flow-kpi-eff-val", s.kpiEff);

    // SOC ring (r=46 -> circumference ~ 289.03)
    const ring = document.getElementById("flow-soc-ring");
    if (ring) {
      const circumference = 2 * Math.PI * 46;
      ring.style.strokeDasharray = `${circumference}`;
      ring.style.strokeDashoffset = `${circumference * (1 - s.soc / 100)}`;
    }

    const setLine = (elId, state) => {
      const el = document.getElementById(elId);
      if (!el) return;
      el.classList.remove("active-forward", "active-reverse", "idle");
      el.classList.add(state);
    };

    setLine("line-solar", s.lineSolar);
    setLine("line-grid", s.lineGrid);
    setLine("line-load", s.lineLoad);
    setLine("line-battery", s.lineBattery);

    const pillsWrap = document.getElementById("flow-pills");
    if (pillsWrap) {
      pillsWrap.innerHTML = "";
      s.pills.forEach((p) => {
        const span = document.createElement("span");
        span.className = `status-pill ${p.cls}`.trim();
        span.textContent = t(p.key);
        pillsWrap.appendChild(span);
      });
    }
  }

  function screenshotPath(key) {
    const item = SCREENSHOTS[key] || SCREENSHOTS.live;
    const suffix = currentLang === "uk" ? "-uk" : "";
    return `assets/screenshots/${item.base}${suffix}.png`;
  }

  function renderScreenshot(key) {
    const item = SCREENSHOTS[key] || SCREENSHOTS.live;
    currentShot = key;

    document.querySelectorAll("[data-shot]").forEach((btn) => {
      const active = btn.getAttribute("data-shot") === key;
      btn.classList.toggle("active", active);
      btn.setAttribute("aria-selected", String(active));
    });

    const img = document.getElementById("showcase-img");
    const viewport = document.getElementById("showcase-viewport");
    const urlEl = document.getElementById("showcase-url");
    const capEl = document.getElementById("showcase-caption");

    const src = screenshotPath(key);
    const caption = t(item.capKey);

    if (img) {
      img.src = src;
      img.alt = caption;
    }
    if (viewport) {
      viewport.classList.toggle("is-mobile-view", item.mobile);
    }
    if (urlEl) {
      urlEl.textContent = item.url;
    }
    if (capEl) {
      capEl.textContent = caption;
    }

    // Keep open lightbox synced if language switched while open
    const lightbox = document.getElementById("lightbox");
    if (lightbox && lightbox.classList.contains("open")) {
      const lbImg = document.getElementById("lightbox-img");
      const lbCap = document.getElementById("lightbox-caption");
      if (lbImg) {
        lbImg.src = src;
        lbImg.alt = caption;
      }
      if (lbCap) lbCap.textContent = caption;
    }
  }

  function setupLightbox() {
    const lightbox = document.getElementById("lightbox");
    const lbImg = document.getElementById("lightbox-img");
    const lbCap = document.getElementById("lightbox-caption");
    const lbClose = document.getElementById("lightbox-close");
    const viewport = document.getElementById("showcase-viewport");
    const zoomBtn = document.getElementById("showcase-zoom-btn");

    if (!lightbox || !lbImg) return;

    let lastFocused = null;

    function openLightbox() {
      lastFocused = document.activeElement;
      const item = SCREENSHOTS[currentShot] || SCREENSHOTS.live;
      lbImg.src = screenshotPath(currentShot);
      lbImg.alt = t(item.capKey);
      if (lbCap) lbCap.textContent = t(item.capKey);
      lightbox.classList.add("open");
      lightbox.setAttribute("aria-hidden", "false");
      document.body.style.overflow = "hidden";
      if (lbClose) lbClose.focus();
    }

    function closeLightbox() {
      lightbox.classList.remove("open");
      lightbox.setAttribute("aria-hidden", "true");
      document.body.style.overflow = "";
      if (lastFocused && typeof lastFocused.focus === "function") {
        lastFocused.focus();
      }
    }

    if (viewport) viewport.addEventListener("click", openLightbox);
    if (zoomBtn) zoomBtn.addEventListener("click", openLightbox);
    if (lbClose) lbClose.addEventListener("click", closeLightbox);

    lightbox.addEventListener("click", (e) => {
      if (e.target === lightbox) closeLightbox();
    });

    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape" && lightbox.classList.contains("open")) {
        closeLightbox();
      }
    });
  }

  function setupQuickStartTabs() {
    const tabs = document.querySelectorAll("[data-qs-tab]");
    const panels = document.querySelectorAll("[data-qs-panel]");

    tabs.forEach((tab) => {
      tab.addEventListener("click", () => {
        const target = tab.getAttribute("data-qs-tab");
        tabs.forEach((b) => {
          const active = b.getAttribute("data-qs-tab") === target;
          b.classList.toggle("active", active);
          b.setAttribute("aria-selected", String(active));
        });
        panels.forEach((p) => {
          p.classList.toggle("active", p.getAttribute("data-qs-panel") === target);
        });
      });
    });
  }

  async function copyText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return;
    }
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.left = "-9999px";
    document.body.appendChild(ta);
    ta.select();
    document.execCommand("copy");
    document.body.removeChild(ta);
  }

  function setupCopyButtons() {
    document.querySelectorAll("[data-copy-target]").forEach((btn) => {
      let timer = null;
      btn.addEventListener("click", async () => {
        const targetId = btn.getAttribute("data-copy-target");
        const codeEl = document.getElementById(targetId);
        if (!codeEl) return;

        try {
          await copyText(codeEl.textContent.trim());
          const label = btn.querySelector("span");
          btn.classList.add("copied");
          if (label) label.textContent = t("qs_copied");
          clearTimeout(timer);
          timer = setTimeout(() => {
            btn.classList.remove("copied");
            if (label) label.textContent = t("qs_copy");
          }, 1800);
        } catch (_) {}
      });
    });
  }

  function setupMobileMenu() {
    const btn = document.getElementById("mobile-menu-btn");
    const drawer = document.getElementById("mobile-drawer");
    if (!btn || !drawer) return;

    btn.addEventListener("click", () => {
      const open = drawer.classList.toggle("open");
      btn.setAttribute("aria-expanded", String(open));
    });

    drawer.querySelectorAll("a").forEach((link) => {
      link.addEventListener("click", () => {
        drawer.classList.remove("open");
        btn.setAttribute("aria-expanded", "false");
      });
    });
  }

  function init() {
    const themeBtn = document.getElementById("theme-toggle");
    if (themeBtn) {
      themeBtn.addEventListener("click", toggleTheme);
    }

    document.querySelectorAll("[data-lang-btn]").forEach((btn) => {
      btn.addEventListener("click", () => setLang(btn.getAttribute("data-lang-btn")));
    });

    document.querySelectorAll("[data-scenario]").forEach((btn) => {
      btn.addEventListener("click", () => renderScenario(btn.getAttribute("data-scenario")));
    });

    document.querySelectorAll("[data-shot]").forEach((btn) => {
      btn.addEventListener("click", () => renderScreenshot(btn.getAttribute("data-shot")));
    });

    setupLightbox();
    setupQuickStartTabs();
    setupCopyButtons();
    setupMobileMenu();
    applyTranslations();
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", init);
  } else {
    init();
  }
})();
