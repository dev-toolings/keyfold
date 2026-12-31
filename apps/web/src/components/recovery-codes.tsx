import { type FormEvent, useState } from "react";
import { useNavigate } from "react-router";
import { TotpCodeInput } from "@/components/totp-code-input";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { useLang } from "@/i18n";
import { generateRecoveryCodes, LockedError } from "@/vault";

const text = {
  fr: {
    title: "Codes de récupération",
    intro:
      "En cas de perte du téléphone, utilisez un code à la connexion avec votre mot de passe principal. Utilisez un autre code pour désactiver le deuxième facteur, puis configurez-le de nouveau.",
    sessions:
      "Les sessions ouvertes restent actives. En cas de perte, déconnectez-les dans Appareils et sessions. La récupération locale sur le serveur reste possible.",
    warning: "Créer dix codes invalide tous les précédents.",
    code: "Code actuel de l’application d’authentification",
    generate: "Créer dix nouveaux codes",
    working: "Création…",
    error: "Création non confirmée. Vérifiez la connexion et utilisez un nouveau code de l’application.",
    save: "Conservez ces codes à usage unique hors du coffre, en lieu sûr. Vous ne pourrez plus les afficher après avoir fermé cette liste.",
    hide: "J’ai conservé les codes",
  },
  en: {
    title: "Recovery codes",
    intro:
      "If you lose your phone, sign in with one code and your master password. Use another code to turn off two-step login, then enroll again.",
    sessions:
      "Existing sessions stay signed in. If you lose your device, sign them out under Devices and sessions. Local recovery on the server remains available.",
    warning: "Generating ten codes invalidates all previous codes.",
    code: "Current authenticator app code",
    generate: "Generate ten new codes",
    working: "Generating…",
    error: "Generation not confirmed. Check your connection and try a fresh authenticator code.",
    save: "Keep these single-use codes somewhere safe outside the vault. You cannot display them again once you close this list.",
    hide: "I saved the codes",
  },
};
export function RecoveryCodes() {
  const { lang } = useLang();
  const m = text[lang];
  const navigate = useNavigate();
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const [codes, setCodes] = useState<string[]>([]);
  async function generate(e: FormEvent) {
    e.preventDefault();
    if (busy || code.length !== 6) return;
    setBusy(true);
    setFailed(false);
    try {
      const result = await generateRecoveryCodes(code);
      setCodes(result.codes);
    } catch (err) {
      if (err instanceof LockedError) navigate("/personal/unlock", { replace: true });
      else setFailed(true);
    } finally {
      setCode("");
      setBusy(false);
    }
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{m.title}</CardTitle>
        <CardDescription>{m.intro}</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3 text-sm">
        <p>{m.sessions}</p>
        {codes.length > 0 ? (
          <>
            <p role="status">{m.save}</p>
            <ol className="grid gap-1 font-mono text-xs break-all">
              {codes.map((value) => (
                <li key={value}>{value}</li>
              ))}
            </ol>
            <Button type="button" className="justify-self-start" onClick={() => setCodes([])}>
              {m.hide}
            </Button>
          </>
        ) : (
          <form className="grid gap-3" onSubmit={generate} aria-busy={busy}>
            <p>{m.warning}</p>
            <Label htmlFor="recovery-factor">{m.code}</Label>
            <TotpCodeInput id="recovery-factor" value={code} onChange={setCode} disabled={busy} />
            {failed && (
              <p role="alert" className="text-destructive">
                {m.error}
              </p>
            )}
            <Button type="submit" className="justify-self-start" disabled={busy || code.length !== 6}>
              {busy ? m.working : m.generate}
            </Button>
          </form>
        )}
      </CardContent>
    </Card>
  );
}
