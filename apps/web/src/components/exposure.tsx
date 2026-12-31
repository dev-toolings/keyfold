import { useEffect, useEffectEvent, useRef, useState } from "react";
import { Link } from "react-router";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { useLang } from "@/i18n";
import { scanExposures } from "@/lib/exposure";
import { hibpEnabled } from "@/lib/preferences";
import { isUnlocked, offlineState } from "@/vault";
import { useVault } from "@/vault-context";

const key = "keyfold.hibp.daily";
function optedIn() {
  try {
    return hibpEnabled() && localStorage.getItem(key) === "on";
  } catch {
    return false;
  }
}
export function DailyChecks() {
  const fr = useLang().lang === "fr";
  const [enabled, setEnabled] = useState(optedIn);
  const [error, setError] = useState(false);
  return (
    <>
      <Label>
        <Checkbox
          checked={enabled}
          onCheckedChange={(v) => {
            try {
              if (v === true) localStorage.setItem(key, "on");
              else localStorage.removeItem(key);
              setEnabled(v === true);
              setError(false);
              window.dispatchEvent(new Event(key));
            } catch {
              setError(true);
            }
          }}
        />
        {fr
          ? "Vérifier aussi chaque jour pendant l’utilisation du coffre en ligne"
          : "Also check daily while using the unlocked vault online"}
      </Label>
      {error && <p role="alert">{fr ? "Préférence non enregistrée." : "Could not save your preference."}</p>}
    </>
  );
}

export function ExposureNotice() {
  const { device, entries, loading } = useVault();
  const fr = useLang().lang === "fr";
  const [failed, setFailed] = useState(false);
  const [affected, setAffected] = useState<string[]>([]);
  const [dismissed, setDismissed] = useState("");
  const next = useRef(0);
  const running = useRef(false);
  const scan = useEffectEvent(async (signal: AbortSignal) => {
    if (!optedIn()) {
      next.current = 0;
      setAffected([]);
      setFailed(false);
      setDismissed("");
      return;
    }
    const allowed = () =>
      !signal.aborted && isUnlocked() && optedIn() && !offlineState().offline && navigator.onLine && !document.hidden;
    if (!allowed() || loading || running.current || next.current > Date.now()) return;
    running.current = true;
    try {
      const found = await scanExposures(entries, allowed);
      if (!found) return;
      setFailed(false);
      const ids = [...found.keys()].sort();
      setAffected(ids);
      setDismissed((previous) => (previous === ids.join(",") ? previous : ""));
      next.current = Date.now() + 86400000;
    } catch {
      if (allowed()) {
        setFailed(true);
        next.current = Date.now() + 3600000;
      }
    } finally {
      running.current = false;
    }
  });
  useEffect(() => {
    if (loading || device.offline) return;
    const controller = new AbortController();
    const run = () => void scan(controller.signal);
    run();
    const timer = window.setInterval(run, 60000);
    for (const name of ["storage", "online", key]) window.addEventListener(name, run, { signal: controller.signal });
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [loading, device.offline]);
  if (device.offline || !optedIn()) return null;
  if (failed)
    return (
      <p role="alert">
        {fr
          ? "Vérification des fuites interrompue. Nouvel essai dans une heure."
          : "Exposure check interrupted. Retrying in an hour."}
      </p>
    );
  if (!affected.length || affected.join(",") === dismissed) return null;
  return (
    <div role="status" className="flex flex-wrap items-center gap-3 rounded-md border p-3 text-sm">
      <Link className="underline" to="/personal/dashboard?tab=security">
        {fr ? `Mots de passe exposés à vérifier (${affected.length})` : `Review exposed passwords (${affected.length})`}
      </Link>
      <Button variant="ghost" size="sm" onClick={() => setDismissed(affected.join(","))}>
        {fr ? "Masquer" : "Dismiss"}
      </Button>
    </div>
  );
}
