// Light or dark theme (BoardUI): the `dark` class on <html>, kept in localStorage.
// public/theme-init.js applies the saved theme before the first paint.
import { flushSync } from "react-dom";

export type Theme = "light" | "dark";

const THEME_KEY = "keyfold.theme";
const THEME_EVENT = "keyfold:theme-change";
/** Browser chrome colour of each theme: the --background token. */
const THEME_COLORS = { light: "#ffffff", dark: "#121212" } as const;

let switching = false;

export function currentTheme(): Theme {
  return document.documentElement.classList.contains("dark") ? "dark" : "light";
}

function applyTheme(theme: Theme, persist = true) {
  document.documentElement.classList.toggle("dark", theme === "dark");
  document.querySelector('meta[name="theme-color"]')?.setAttribute("content", THEME_COLORS[theme]);
  if (persist) localStorage.setItem(THEME_KEY, theme);
  window.dispatchEvent(new Event(THEME_EVENT));
}

/** useSyncExternalStore subscription: a switch in this tab or in another one. */
export function subscribeTheme(onChange: () => void) {
  const onStorage = (event: StorageEvent) => {
    if (event.key === THEME_KEY) applyTheme(event.newValue === "dark" ? "dark" : "light", false);
  };
  window.addEventListener(THEME_EVENT, onChange);
  window.addEventListener("storage", onStorage);
  return () => {
    window.removeEventListener(THEME_EVENT, onChange);
    window.removeEventListener("storage", onStorage);
  };
}

/**
 * Switches the theme with the BoardUI reveal: the new theme grows as a soft-edged
 * circle from the click point (the control's centre from the keyboard) until it
 * covers the farthest corner. Instant under reduced motion or without the View
 * Transitions API. The keyframes live in index.css (.theme-transitioning).
 */
export async function switchTheme(theme: Theme, origin: { x: number; y: number } | null, control: HTMLElement) {
  if (currentTheme() === theme) return;
  if (!("startViewTransition" in document) || window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
    applyTheme(theme);
    return;
  }
  if (switching) return;
  const rect = control.getBoundingClientRect();
  const x = Math.min(Math.max(origin?.x ?? rect.left + rect.width / 2, 0), window.innerWidth);
  const y = Math.min(Math.max(origin?.y ?? rect.top + rect.height / 2, 0), window.innerHeight);
  const radius = Math.hypot(Math.max(x, window.innerWidth - x), Math.max(y, window.innerHeight - y));
  const root = document.documentElement;
  root.style.setProperty("--theme-reveal-x", `${x}px`);
  root.style.setProperty("--theme-reveal-y", `${y}px`);
  // The mask's circle spans 84% of its box and is blurred: 2.5 radii cover the corner with a soft edge.
  root.style.setProperty("--theme-reveal-size", `${radius * 2.5}px`);
  switching = true;
  root.classList.add("theme-transitioning");
  try {
    await document.startViewTransition(() => flushSync(() => applyTheme(theme))).finished;
  } finally {
    root.classList.remove("theme-transitioning");
    for (const name of ["--theme-reveal-x", "--theme-reveal-y", "--theme-reveal-size"]) root.style.removeProperty(name);
    switching = false;
  }
}
