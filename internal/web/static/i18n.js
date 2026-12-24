const LANGS = [
  { code: "en", name: "English", dir: "ltr" },
  { code: "he", name: "עברית", dir: "rtl" },
  { code: "ar", name: "العربية", dir: "rtl" },
  { code: "ru", name: "Русский", dir: "ltr" },
  { code: "es", name: "Español", dir: "ltr" },
  { code: "pt", name: "Português", dir: "ltr" },
  { code: "fr", name: "Français", dir: "ltr" },
  { code: "de", name: "Deutsch", dir: "ltr" },
  { code: "zh", name: "中文", dir: "ltr" },
];

const I18N = { en: {} };
const LANG_CODES = new Set(LANGS.map((lang) => lang.code));

function langMeta(code) {
  return LANGS.find((lang) => lang.code === code) || LANGS[0];
}

function normalizeLang(code) {
  const raw = String(code || "").trim().toLowerCase().replace("_", "-");
  if (!raw || raw === "auto") return "";
  const base = raw.split("-")[0];
  return LANG_CODES.has(base) ? base : "";
}

function browserLang() {
  const list = Array.isArray(navigator.languages) && navigator.languages.length
    ? navigator.languages
    : [navigator.language || navigator.userLanguage || "en"];
  for (const item of list) {
    const matched = normalizeLang(item);
    if (matched) return matched;
  }
  return "en";
}

function storedLang() {
  try {
    return normalizeLang(localStorage.getItem("netshift.lang"));
  } catch (_) {
    return "";
  }
}

async function loadPack(code) {
  const lang = normalizeLang(code) || "en";
  if (I18N[lang] && Object.keys(I18N[lang]).length) return I18N[lang];
  const res = await fetch("/i18n/" + lang + ".json", { credentials: "same-origin" });
  if (!res.ok) throw new Error("language pack " + lang);
  I18N[lang] = await res.json();
  return I18N[lang];
}

function t(key) {
  const pack = I18N[state.lang] || I18N.en || {};
  return pack[key] || (I18N.en && I18N.en[key]) || key;
}

function applyLanguage() {
  const meta = langMeta(state.lang);
  document.documentElement.lang = meta.code;
  document.documentElement.dir = meta.dir;
  document.querySelectorAll("[data-i18n]").forEach((el) => {
    el.textContent = t(el.dataset.i18n);
  });
  document.querySelectorAll("[data-i18n-status]").forEach((el) => {
    el.textContent = t(el.dataset.i18nStatus);
  });
  document.querySelectorAll("[data-i18n-aria]").forEach((el) => {
    el.setAttribute("aria-label", t(el.dataset.i18nAria));
  });
  document.querySelectorAll("[data-i18n-title]").forEach((el) => {
    el.setAttribute("title", t(el.dataset.i18nTitle));
  });
  const current = document.getElementById("lang-current");
  if (current) current.textContent = meta.name;
  const btn = document.getElementById("lang-btn");
  if (btn) btn.setAttribute("aria-label", t("language") + ": " + meta.name);
  document.querySelectorAll("#lang-menu [data-lang]").forEach((opt) => {
    const selected = opt.dataset.lang === state.lang;
    opt.setAttribute("aria-selected", selected ? "true" : "false");
    opt.classList.toggle("is-active", selected);
  });
  if (state.snapshot) render(state.snapshot);
  if (state.notifications) fillNotifications(state.notifications);
  if (state.metrics) drawChart();
}

async function setLanguage(lang, persist) {
  const next = normalizeLang(lang) || "en";
  await loadPack("en");
  if (next !== "en") {
    try {
      await loadPack(next);
    } catch (_) {
      state.lang = "en";
      applyLanguage();
      return;
    }
  }
  state.lang = next;
  if (persist) {
    try { localStorage.setItem("netshift.lang", state.lang); } catch (_) {}
    try {
      await fetch("/api/v1/web-lang", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ language: state.lang }),
      });
    } catch (_) {}
  }
  applyLanguage();
  closeLangMenu();
}

function langMenuOpen() {
  const menu = document.getElementById("lang-menu");
  return !!(menu && !menu.hidden);
}

function closeLangMenu() {
  const menu = document.getElementById("lang-menu");
  const btn = document.getElementById("lang-btn");
  if (menu) menu.hidden = true;
  if (btn) btn.setAttribute("aria-expanded", "false");
}

function openLangMenu() {
  const menu = document.getElementById("lang-menu");
  const btn = document.getElementById("lang-btn");
  if (!menu || !btn) return;
  menu.hidden = false;
  btn.setAttribute("aria-expanded", "true");
  placeLangMenu();
  const active = menu.querySelector("[aria-selected='true']") || menu.querySelector("[data-lang]");
  if (active) active.focus();
}

function placeLangMenu() {
  const menu = document.getElementById("lang-menu");
  const picker = document.getElementById("lang-picker");
  if (!menu || !picker || menu.hidden) return;
  menu.style.left = "";
  menu.style.right = "";
  menu.style.insetInlineStart = "";
  menu.style.insetInlineEnd = "0";
  const rect = menu.getBoundingClientRect();
  const pad = 8;
  if (rect.left < pad) {
    menu.style.insetInlineEnd = "auto";
    menu.style.insetInlineStart = "0";
  }
  const again = menu.getBoundingClientRect();
  if (again.right > window.innerWidth - pad) {
    const shift = again.right - (window.innerWidth - pad);
    menu.style.insetInlineEnd = "auto";
    menu.style.left = Math.max(pad, again.left - shift) + "px";
  }
  if (again.left < pad) {
    menu.style.insetInlineEnd = "auto";
    menu.style.left = pad + "px";
  }
}

function moveLangOption(delta) {
  const menu = document.getElementById("lang-menu");
  if (!menu) return;
  const opts = Array.from(menu.querySelectorAll("[data-lang]"));
  if (!opts.length) return;
  const idx = Math.max(0, opts.indexOf(document.activeElement));
  const next = opts[(idx + delta + opts.length) % opts.length];
  next.focus();
}

function bindLanguageMenu() {
  const picker = document.getElementById("lang-picker");
  const btn = document.getElementById("lang-btn");
  const menu = document.getElementById("lang-menu");
  if (!picker || !btn || !menu) return;

  btn.addEventListener("click", (ev) => {
    ev.stopPropagation();
    if (langMenuOpen()) closeLangMenu();
    else openLangMenu();
  });
  btn.addEventListener("keydown", (ev) => {
    if (ev.key === "ArrowDown" || ev.key === "Enter" || ev.key === " ") {
      ev.preventDefault();
      openLangMenu();
    } else if (ev.key === "Escape") {
      closeLangMenu();
    }
  });
  menu.addEventListener("click", (ev) => {
    const opt = ev.target.closest("[data-lang]");
    if (!opt) return;
    setLanguage(opt.dataset.lang, true);
    btn.focus();
  });
  menu.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape") {
      ev.preventDefault();
      closeLangMenu();
      btn.focus();
    } else if (ev.key === "ArrowDown") {
      ev.preventDefault();
      moveLangOption(1);
    } else if (ev.key === "ArrowUp") {
      ev.preventDefault();
      moveLangOption(-1);
    } else if (ev.key === "Home") {
      ev.preventDefault();
      const first = menu.querySelector("[data-lang]");
      if (first) first.focus();
    } else if (ev.key === "End") {
      ev.preventDefault();
      const opts = menu.querySelectorAll("[data-lang]");
      if (opts.length) opts[opts.length - 1].focus();
    } else if (ev.key === "Enter" || ev.key === " ") {
      ev.preventDefault();
      const opt = document.activeElement && document.activeElement.closest("[data-lang]");
      if (opt) {
        setLanguage(opt.dataset.lang, true);
        btn.focus();
      }
    } else if (ev.key === "Tab") {
      closeLangMenu();
    }
  });
  document.addEventListener("click", (ev) => {
    if (!picker.contains(ev.target)) closeLangMenu();
  });
  document.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape" && langMenuOpen()) {
      closeLangMenu();
      btn.focus();
    }
  });
  window.addEventListener("resize", () => {
    if (langMenuOpen()) placeLangMenu();
  });
}

async function resolveInitialLang() {
  const saved = storedLang();
  if (saved) return { lang: saved, persist: true };
  let server = "";
  try {
    const ui = await fetch("/api/v1/ui", { credentials: "same-origin" }).then((r) => r.json());
    server = normalizeLang(ui && ui.language);
  } catch (_) {}
  if (server) return { lang: server, persist: false };
  return { lang: browserLang(), persist: false };
}

async function initLanguage() {
  bindLanguageMenu();
  try {
    await loadPack("en");
  } catch (_) {}
  const choice = await resolveInitialLang();
  await setLanguage(choice.lang, choice.persist);
}
