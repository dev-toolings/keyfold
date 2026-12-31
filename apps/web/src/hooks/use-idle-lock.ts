import { useLayoutEffect, useState } from "react";
import { flushSync } from "react-dom";
import { idle } from "@/lib/idle";
import { isUnlocked, localLock } from "@/vault";

export function useIdleLock() {
  const [generation, setGeneration] = useState(0);
  useLayoutEffect(() => {
    let timer: number | undefined;
    const controller = new AbortController();
    const options = { signal: controller.signal, capture: true };
    function check(interaction = false) {
      window.clearTimeout(timer);
      if (!isUnlocked()) return;
      const left = idle.remaining(Date.now(), interaction);
      if (left > 0) {
        timer = window.setTimeout(() => check(), left);
        return;
      }
      // Unmount decrypted forms (including navigation blockers) before showing the page again.
      localLock();
      setGeneration((n) => n + 1);
    }
    function resume() {
      flushSync(() => check());
      document.documentElement.style.removeProperty("visibility");
    }
    function hide() {
      if (isUnlocked()) document.documentElement.style.visibility = "hidden";
    }
    function interact(event: Event) {
      if (!event.isTrusted || document.hidden || !isUnlocked()) return;
      check(true);
      if (!isUnlocked()) {
        event.preventDefault();
        event.stopImmediatePropagation();
      }
    }
    for (const name of ["pointerdown", "keydown", "wheel", "touchstart", "input"])
      window.addEventListener(name, interact, options);
    for (const name of ["storage", "keyfold:unlocked", "keyfold:timeout"])
      window.addEventListener(name, () => check(), options);
    window.addEventListener("pagehide", hide, options);
    window.addEventListener("pageshow", resume, options);
    window.addEventListener("focus", () => check(), { signal: controller.signal });
    document.addEventListener("visibilitychange", () => (document.hidden ? hide() : resume()), options);
    check();
    return () => {
      window.clearTimeout(timer);
      controller.abort();
      document.documentElement.style.removeProperty("visibility");
    };
  }, []);
  return generation;
}
