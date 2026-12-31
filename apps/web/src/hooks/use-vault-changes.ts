import { useEffect, useEffectEvent } from "react";
import { isUnlocked, offlineState } from "@/vault";

// Keep the regular visibility and interval checks for older servers. Long
// polls carry only an opaque revision. A resumed tab first reconciles writes
// missed while its request was suspended or the server was restarting.
export function useVaultChanges(enabled: boolean, synchronize: () => Promise<void>) {
  const refresh = useEffectEvent(synchronize);
  useEffect(() => {
    if (!enabled) return;
    let controller: AbortController | undefined;
    let timer: number | undefined;
    let revision = "";
    let unsupported = false;
    const active = () =>
      isUnlocked() && !document.hidden && navigator.onLine && !offlineState().offline && !offlineState().pending;
    const schedule = (delay: number) => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => void poll(), delay);
    };
    async function poll() {
      if (!active() || unsupported) return;
      const request = new AbortController();
      controller = request;
      try {
        const response = await fetch(`/api/v1/changes?since=${revision}`, {
          cache: "no-store",
          signal: AbortSignal.any([request.signal, AbortSignal.timeout(30000)]),
        });
        if (request.signal.aborted || !active()) return;
        if (response.status === 401) {
          await refresh();
          return;
        }
        if (
          response.status === 404 ||
          response.status === 405 ||
          !response.headers.get("content-type")?.includes("application/json")
        ) {
          unsupported = true;
          return;
        }
        if (!response.ok) {
          schedule(15000);
          return;
        }
        const data = await response.json();
        if (request.signal.aborted || !active()) return;
        if (typeof data.revision !== "string" || !/^[a-f0-9]{32}$/.test(data.revision)) {
          unsupported = true;
          return;
        }
        if (data.revision !== revision) {
          // An incoming change must not replace the record behind an open draft.
          if (document.querySelector('[role="dialog"], [role="alertdialog"]')) {
            schedule(2000);
            return;
          }
          revision = data.revision;
          await refresh();
        }
        if (!request.signal.aborted) schedule(500);
      } catch {
        if (!request.signal.aborted) schedule(15000);
      }
    }
    const stop = () => {
      controller?.abort();
      window.clearTimeout(timer);
    };
    const resume = () => {
      stop();
      if (active()) schedule(500);
    };
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("online", resume);
    window.addEventListener("offline", stop);
    resume();
    return () => {
      stop();
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("online", resume);
      window.removeEventListener("offline", stop);
    };
  }, [enabled]);
}
