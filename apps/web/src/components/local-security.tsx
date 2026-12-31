import { useEffect, useState } from "react";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useLang } from "@/i18n";
import { CLIPBOARD_SECONDS, clipboardOptions, clipboardSeconds } from "@/lib/clipboard";
import { IDLE_MINUTES, idle, idleOptions } from "@/lib/idle";

function Duration({
  name,
  label,
  options,
  unit,
  value,
  onChange,
}: {
  name: string;
  label: string;
  options: number[];
  unit: string;
  value: number;
  onChange: (name: string, value: string) => void;
}) {
  const { lang } = useLang();
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <Label htmlFor={name}>{label}</Label>
      <Select value={String(value)} onValueChange={(next) => onChange(name, next)}>
        <SelectTrigger id={name}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {options.map((n) => (
            <SelectItem key={n} value={String(n)}>
              {n ? `${n} ${unit}` : lang === "fr" ? "Désactivé" : "Off"}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

function current() {
  return { minutes: idle.minutes, seconds: clipboardSeconds() };
}

export function LocalSecurity() {
  const fr = useLang().lang === "fr";
  const [settings, setSettings] = useState(current);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const refresh = () => setSettings(current());
    window.addEventListener("storage", refresh);
    return () => window.removeEventListener("storage", refresh);
  }, []);
  function change(name: string, value: string) {
    try {
      localStorage.setItem(name, value);
      setSettings(current());
      setFailed(false);
      if (name === IDLE_MINUTES) window.dispatchEvent(new Event("keyfold:timeout"));
    } catch {
      setFailed(true);
    }
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{fr ? "Sur cet appareil" : "On this device"}</CardTitle>
        <CardDescription>
          {fr
            ? "Le verrouillage s’applique à tous les onglets de ce navigateur. La copie chiffrée hors ligne reste disponible."
            : "Locking applies to all tabs in this browser. Your encrypted offline copy stays available."}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        <Duration
          name={IDLE_MINUTES}
          label={fr ? "Verrouiller après inactivité" : "Lock after inactivity"}
          value={settings.minutes}
          options={idleOptions}
          unit="min"
          onChange={change}
        />
        <Duration
          name={CLIPBOARD_SECONDS}
          label={fr ? "Effacer le secret copié après" : "Clear copied secrets after"}
          value={settings.seconds}
          options={clipboardOptions}
          unit="s"
          onChange={change}
        />
        <p className="text-sm text-muted-foreground">
          {fr
            ? "Pour effacer un secret, Keyfold doit relire le presse-papiers et vérifier que son contenu correspond. Si l’onglet est inactif ou si le navigateur refuse l’accès, effacez-le vous-même."
            : "To clear a secret, Keyfold must read the clipboard and check that its contents still match. If the tab is inactive or the browser denies access, clear it yourself."}
        </p>
        {failed && (
          <p role="alert" className="text-sm text-destructive">
            {fr ? "Le navigateur a refusé d’enregistrer ce réglage." : "The browser could not save this setting."}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
