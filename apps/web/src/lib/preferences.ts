// User preferences kept in the browser. Never a secret.
const HIBP_KEY = "keyfold.hibp";
// Project names are vault data: the tab's sessionStorage keeps them through a reload, not past the tab.
const EXPANDED_PROJECTS_KEY = "keyfold.expanded-projects";
const LANG_KEY = "keyfold.lang";

export const LANGS = ["en", "fr"] as const;
export type Lang = (typeof LANGS)[number];

/** The saved language; without a valid one, French when the browser's first language is French, else English. */
export function preferredLang(): Lang {
  let saved: string | null = null;
  try {
    saved = localStorage.getItem(LANG_KEY);
  } catch {
    // Storage refused: the browser's language decides.
  }
  const lang = LANGS.find((known) => known === saved);
  if (lang) return lang;
  const first = navigator.languages?.[0] || navigator.language || "";
  return first.toLowerCase().startsWith("fr") ? "fr" : "en";
}

export function setPreferredLang(lang: Lang): void {
  localStorage.setItem(LANG_KEY, lang);
}

/** Whether the user turned on the Have I Been Pwned check. */
export function hibpEnabled(): boolean {
  return localStorage.getItem(HIBP_KEY) === "on";
}

export function setHibpEnabled(on: boolean): void {
  if (on) localStorage.setItem(HIBP_KEY, "on");
  else {
    localStorage.removeItem(HIBP_KEY);
    localStorage.removeItem("keyfold.hibp.daily");
  }
  window.dispatchEvent(new Event("keyfold.hibp.daily"));
}

/** Keys of the sidebar projects left expanded in this tab. */
export function expandedProjects(): ReadonlySet<string> {
  try {
    const keys: unknown = JSON.parse(sessionStorage.getItem(EXPANDED_PROJECTS_KEY) ?? "[]");
    return new Set(Array.isArray(keys) ? keys.filter((key) => typeof key === "string") : []);
  } catch {
    return new Set();
  }
}

export function setExpandedProjects(keys: ReadonlySet<string>): void {
  if (keys.size > 0) sessionStorage.setItem(EXPANDED_PROJECTS_KEY, JSON.stringify([...keys]));
  else sessionStorage.removeItem(EXPANDED_PROJECTS_KEY);
}
