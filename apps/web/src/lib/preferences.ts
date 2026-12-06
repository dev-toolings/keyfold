// User preferences kept in the browser. Never a secret.
const HIBP_KEY = "keyfold.hibp";
// Project names are vault data: the tab's sessionStorage keeps them through a reload, not past the tab.
const EXPANDED_PROJECTS_KEY = "keyfold.expanded-projects";

/** Whether the user turned on the Have I Been Pwned check. */
export function hibpEnabled(): boolean {
  return localStorage.getItem(HIBP_KEY) === "on";
}

export function setHibpEnabled(on: boolean): void {
  if (on) localStorage.setItem(HIBP_KEY, "on");
  else localStorage.removeItem(HIBP_KEY);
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
