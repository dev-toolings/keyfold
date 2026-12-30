// Updates of the installed app (PWA). An installed app stays open for days: it
// looks for a new version by itself and offers it. A browser tab never does,
// since it gets the new version on its next load.
import { useSyncExternalStore } from "react";

const CHECK_MS = 60 * 60 * 1000;
/** A worker that never takes over must not leave the button turning. */
const TAKEOVER_MS = 10_000;

const isInstalledApp = () =>
  window.matchMedia("(display-mode: standalone)").matches ||
  // iOS before it knew display-mode.
  (navigator as { standalone?: boolean }).standalone === true;

let ready: ServiceWorker | null = null;
const listeners = new Set<() => void>();

/** Whether this page already runs the worker's version: a load asks the server before the cache. */
function runs(worker: ServiceWorker) {
  const assets = [...document.querySelectorAll<HTMLScriptElement | HTMLLinkElement>("script[src], link[href]")]
    .map((node) => new URL("src" in node ? node.src : node.href).pathname)
    .filter((path) => path.startsWith("/assets/"));
  const { port1, port2 } = new MessageChannel();
  return new Promise<boolean>((resolve) => {
    port1.onmessage = (event) => resolve(event.data === true);
    worker.postMessage({ kind: "holds", assets }, [port2]);
  });
}

export function followUpdates(registration: ServiceWorkerRegistration) {
  if (!isInstalledApp()) return;
  const look = async () => {
    const worker = registration.waiting;
    if (!worker || (await runs(worker))) return;
    ready = worker;
    for (const listener of listeners) listener();
  };
  const check = () => {
    if (document.visibilityState === "visible") registration.update().catch(() => {});
  };
  registration.addEventListener("updatefound", () => {
    registration.installing?.addEventListener("statechange", () => void look());
  });
  document.addEventListener("visibilitychange", check);
  setInterval(check, CHECK_MS);
  void look();
}

/** True once a new version is downloaded and waits for the user. */
export const useUpdateReady = () =>
  useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => ready !== null,
  );

/** Hands the app over to the new version, then reloads on it. */
export function applyUpdate() {
  const reload = () => window.location.reload();
  // Another window of the app already did it.
  if (ready?.state !== "installed") return reload();
  navigator.serviceWorker.addEventListener("controllerchange", reload, { once: true });
  setTimeout(reload, TAKEOVER_MS);
  ready.postMessage({ kind: "activate" });
}

/** Whether a text is being written, which a reload would lose. */
export const isWriting = () =>
  [
    ...document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
      'textarea, input:not([type="checkbox"], [type="radio"], [type="search"], [type="hidden"])',
    ),
  ].some((field) => field.value.trim() !== "");
