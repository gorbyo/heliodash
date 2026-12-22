// SPDX-License-Identifier: AGPL-3.0-only
// Copyright 2026 Oleh Horbachov (gorbyo). Additional terms: see NOTICE. Commercial license: see COMMERCIAL.md.

// i18n translates the web panel. English is the source language: every
// string is looked up by its English text, so the interface, the point
// names and sections the drivers send, and their text values share one
// dictionary per language (locales/<lang>.js). Text missing from the
// dictionary stays in English.
(() => {
  "use strict";

  // The panel kept its settings under solargo* keys, the project's former
  // name. Copy them once to the heliodash* keys the scripts read; this file
  // runs before app.js and history.js.
  try {
    for (let i = localStorage.length - 1; i >= 0; i--) {
      const key = localStorage.key(i);
      if (!key || !key.startsWith("solargo")) continue;
      const renamed = "heliodash" + key.slice("solargo".length);
      if (localStorage.getItem(renamed) === null) {
        localStorage.setItem(renamed, localStorage.getItem(key));
      }
      localStorage.removeItem(key);
    }
  } catch {
    // Storage may be unavailable, such as in a private window; the panel
    // then starts with its defaults, as on a first visit.
  }

  const LANGUAGES = { en: "English", uk: "Українська" };
  const STORAGE_KEY = "heliodashLanguage";

  // pickLanguage takes the language chosen in this browser, else the first
  // of the browser's preferred languages that the panel speaks.
  function pickLanguage() {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (stored && LANGUAGES[stored]) {
      return stored;
    }
    const preferred = navigator.languages?.length ? navigator.languages : [navigator.language || "en"];
    for (const tag of preferred) {
      const base = String(tag).toLowerCase().split("-")[0];
      if (LANGUAGES[base]) {
        return base;
      }
    }
    return "en";
  }

  const lang = pickLanguage();
  const locale = (lang !== "en" && window.HelioDashLocales?.[lang]) || {};
  const text = locale.text || {};
  const patterns = locale.patterns || [];
  const blocks = locale.html || {};

  function lookup(source) {
    if (Object.hasOwn(text, source)) {
      return text[source];
    }
    for (const [pattern, replacement] of patterns) {
      if (pattern.test(source)) {
        return source.replace(pattern, replacement);
      }
    }
    return null;
  }

  // t translates an English string; {name} placeholders take vars.name. A
  // key may carry a context after "|", such as "Load|flow node", for a
  // place that needs its own wording; English drops the context.
  function t(source, vars) {
    if (source == null) {
      return "";
    }
    const english = String(source);
    const translated = lookup(english) ?? english.replace(/\|.*$/, "");
    if (!vars) {
      return translated;
    }
    return translated.replace(/\{(\w+)\}/g, (match, key) => (key in vars ? String(vars[key]) : match));
  }

  // tValue translates a text value. A value of several flags, such as a BMS
  // status "Charging, Charge MOSFET on", is translated flag by flag when the
  // whole value is not in the dictionary.
  function tValue(source) {
    const english = String(source ?? "");
    const whole = lookup(english);
    if (whole != null) {
      return whole;
    }
    if (!english.includes(", ")) {
      return english;
    }
    return english.split(", ").map((part) => lookup(part) ?? part).join(", ");
  }

  const TRANSLATED_ATTRIBUTES = ["placeholder", "title", "aria-label"];

  // translateTree translates the static text of root: text nodes and
  // attributes whose whole English text is in the dictionary, and elements
  // marked data-i18n-html, whose markup the dictionary gives whole. Code is
  // left alone.
  function translateTree(root) {
    if (lang === "en") {
      return;
    }
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
      acceptNode: (node) => (node.parentElement?.closest("script, style, code, pre, [data-i18n-html]")
        ? NodeFilter.FILTER_REJECT
        : NodeFilter.FILTER_ACCEPT),
    });
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      const english = node.nodeValue.trim();
      const translated = english && lookup(english);
      if (translated != null) {
        node.nodeValue = node.nodeValue.replace(english, translated);
      }
    }
    for (const attribute of TRANSLATED_ATTRIBUTES) {
      root.querySelectorAll(`[${attribute}]`).forEach((element) => {
        const translated = lookup(element.getAttribute(attribute).trim());
        if (translated != null) {
          element.setAttribute(attribute, translated);
        }
      });
    }
    root.querySelectorAll("[data-i18n-html]").forEach((element) => {
      const markup = blocks[element.dataset.i18nHtml];
      if (markup) {
        element.innerHTML = markup;
      }
    });
  }

  // initLanguageSelect fills the header language switch. A change is kept
  // in this browser and reloads the page, so every view renders anew.
  function initLanguageSelect() {
    const select = document.getElementById("language-select");
    if (!select) {
      return;
    }
    select.replaceChildren(...Object.entries(LANGUAGES).map(([code, name]) => new Option(name, code, false, code === lang)));
    select.addEventListener("change", () => {
      localStorage.setItem(STORAGE_KEY, select.value);
      window.location.reload();
    });
  }

  // locale formats dates in the panel's language; English keeps the
  // browser's own format.
  const dateLocale = lang === "en" ? undefined : lang;

  window.HelioDashI18n = { lang, languages: LANGUAGES, locale: dateLocale, t, tValue, translateTree };
  document.documentElement.lang = lang;
  initLanguageSelect();
  translateTree(document.body);
})();
