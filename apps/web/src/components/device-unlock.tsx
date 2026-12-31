import { type FormEvent, useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { useLang, useT } from "@/i18n";
import { deviceSupported } from "@/lib/device-unlock";
import { configureDevice, deviceMode, unlockDevice } from "@/vault";

function useDevice() {
  const [mode, setMode] = useState<"pin" | "platform" | null>();
  useEffect(() => {
    let active = true;
    async function check() {
      if (!(await deviceSupported())) return;
      const available = await deviceMode();
      if (active) setMode(available);
    }
    void check().catch(() => {});
    return () => {
      active = false;
    };
  }, []);
  return { mode, setMode };
}

function Pin({ required }: { required: boolean }) {
  const fr = useLang().lang === "fr";
  return (
    <div className="grid gap-2">
      <Label htmlFor="device-pin">
        {required
          ? fr
            ? "Code PIN"
            : "PIN"
          : fr
            ? "Nouveau code PIN facultatif (6 à 12 chiffres)"
            : "Optional new PIN (6 to 12 digits)"}
      </Label>
      <PasswordInput
        id="device-pin"
        name="pin"
        label="PIN"
        inputMode="numeric"
        pattern="[0-9]{6,12}"
        maxLength={12}
        autoComplete="off"
        required={required}
      />
    </div>
  );
}

export function DeviceUnlockSettings() {
  const { mode, setMode } = useDevice();
  const fr = useLang().lang === "fr";
  const t = useT();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  if (mode === undefined) return null;
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    const form = e.currentTarget;
    const remove = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("name") === "remove";
    const values = new FormData(form);
    const pin = remove ? null : String(values.get("pin") ?? "");
    form.reset();
    setBusy(true);
    setFailed(false);
    try {
      await configureDevice(String(values.get("master") ?? ""), pin);
      setMode(await deviceMode());
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{fr ? "Déverrouillage local" : "Local unlock"}</CardTitle>
        <CardDescription>
          {fr
            ? "Utilisez la vérification de cet appareil, avec ou sans code PIN supplémentaire. Après cinq codes incorrects, réactivez cette option avec votre mot de passe principal."
            : "Use this device’s verification with an optional additional PIN. After five incorrect PINs, enable this again with your master password."}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={save} className="grid gap-4">
          <p role="status" className="text-sm">
            {mode === "pin"
              ? fr
                ? "Vérification et code PIN activés"
                : "Device verification and PIN enabled"
              : mode === "platform"
                ? fr
                  ? "Vérification de l’appareil activée"
                  : "Device verification enabled"
                : fr
                  ? "Désactivé"
                  : "Off"}
          </p>
          <div className="grid gap-2">
            <Label htmlFor="device-master">{t.common.masterPassword}</Label>
            <PasswordInput
              id="device-master"
              label={t.common.masterPassword}
              name="master"
              required
              autoComplete="current-password"
              disabled={busy}
            />
          </div>
          <Pin required={false} />
          {mode === "pin" && (
            <p className="text-sm text-muted-foreground">
              {fr
                ? "Un code vide retire le code PIN lors du remplacement."
                : "Leaving this blank removes the PIN on replacement."}
            </p>
          )}
          {failed && (
            <p role="alert" className="text-sm text-destructive">
              {fr
                ? "Modification impossible. Vérifiez le mot de passe et la disponibilité de votre appareil."
                : "Could not update local unlock. Check your password and device availability."}
            </p>
          )}
          <div className="flex flex-wrap gap-2">
            <Button type="submit" disabled={busy}>
              {busy ? "…" : mode ? (fr ? "Remplacer" : "Replace") : fr ? "Activer" : "Enable"}
            </Button>
            {mode && (
              <Button type="submit" variant="outline" name="remove" disabled={busy}>
                {fr ? "Désactiver" : "Disable"}
              </Button>
            )}
          </div>
        </form>
      </CardContent>
    </Card>
  );
}

export function DeviceUnlock({
  busy,
  setBusy,
  onDone,
}: {
  busy: boolean;
  setBusy: (busy: boolean) => void;
  onDone: () => void;
}) {
  const { mode, setMode } = useDevice();
  const fr = useLang().lang === "fr";
  const [failed, setFailed] = useState(false);
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    const pin = String(new FormData(e.currentTarget).get("pin") ?? "");
    e.currentTarget.reset();
    setBusy(true);
    setFailed(false);
    try {
      await unlockDevice(pin);
      onDone();
    } catch {
      setFailed(true);
      setMode(await deviceMode().catch(() => null));
      setBusy(false);
    }
  }
  return (
    <>
      {mode && (
        <form onSubmit={submit} className="grid gap-3">
          {mode === "pin" && <Pin required />}
          <Button type="submit" disabled={busy} variant="outline">
            {fr ? "Vérifier sur cet appareil" : "Verify on this device"}
          </Button>
        </form>
      )}
      {failed && (
        <p role="alert" className="text-sm text-destructive">
          {fr
            ? "Déverrouillage local impossible. Utilisez votre mot de passe principal."
            : "Local unlock failed. Use your master password."}
        </p>
      )}
    </>
  );
}
