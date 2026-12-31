import { type FormEvent, useEffect, useState } from "react";
import { Link } from "react-router";
import { TotpCodeInput } from "@/components/totp-code-input";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useLang, useT } from "@/i18n";
import { copySecret } from "@/lib/clipboard";
import {
  decryptItem,
  encryptItem,
  familyAPI,
  fromBase64,
  ITEM_VERSION,
  isItem,
  isUnlocked,
  status,
  toBase64,
  verifyMaster,
} from "@/vault";
import { useVault } from "@/vault-context";

const states = {
  invited: ["Invitation envoyée", "Invited"],
  accepted: ["Invitation acceptée", "Accepted"],
  active: ["Actif", "Active"],
  waiting: ["Accès demandé", "Access requested"],
  denied: ["Refusé", "Denied"],
  released: ["Accès accordé", "Released"],
  revoked: ["Révoqué", "Revoked"],
  expired: ["Expiré", "Expired"],
};
type Grant = {
  owner: string;
  contact: string;
  delay: number;
  expires: string;
  available: string;
  status: keyof typeof states;
  envelope?: string;
};
type Family = { self: string; revision: number; members: Record<string, { recipient: string }>; emergency?: Grant[] };
const actions = {
  invite: ["Inviter", "Invite"],
  accept: ["Accepter", "Accept"],
  confirm: ["Confirmer le partage", "Confirm sharing"],
  request: ["Demander l’accès", "Request access"],
  release: ["Obtenir l’accès", "Get access"],
  cancel: ["Annuler la demande", "Cancel request"],
  deny: ["Refuser", "Deny"],
  revoke: ["Révoquer", "Revoke"],
  read: ["Copier le mot de passe", "Copy password"],
};

async function enabled() {
  const response = (await status()) as { family?: boolean };
  return response.family === true;
}

export function EmergencyNotice() {
  const { device, loading } = useVault();
  const [waiting, setWaiting] = useState(false);
  const fr = useLang().lang === "fr";
  useEffect(() => {
    if (loading || device.offline) return;
    let active = true;
    async function check() {
      if (document.hidden || !isUnlocked() || !(await enabled())) return;
      const family = await familyAPI<Family>();
      if (active) setWaiting(!!family.emergency?.some((g) => g.owner === family.self && g.status === "waiting"));
    }
    const refresh = () => void check().catch(() => {});
    refresh();
    window.addEventListener("focus", refresh);
    window.addEventListener("keyfold:emergency", refresh);
    const timer = window.setInterval(refresh, 300000);
    return () => {
      active = false;
      window.removeEventListener("focus", refresh);
      window.removeEventListener("keyfold:emergency", refresh);
      window.clearInterval(timer);
    };
  }, [device.offline, loading]);
  if (!waiting || device.offline) return null;
  return (
    <p role="alert" className="bg-warning text-warning-foreground p-2 text-center text-sm">
      <Link className="underline" to="/personal/settings#emergency">
        {fr
          ? "Un contact demande un accès d’urgence. Examiner la demande"
          : "A contact requested emergency access. Review request"}
      </Link>
    </p>
  );
}

type Command = { action: keyof typeof actions; target: string };
export function EmergencyCard() {
  const { device, entries } = useVault();
  const fr = useLang().lang === "fr";
  const lang = fr ? 0 : 1;
  const t = useT();
  const [family, setFamily] = useState<Family>();
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [contact, setContact] = useState("");
  const [delay, setDelay] = useState("7");
  const [login, setLogin] = useState("");
  const [pending, setPending] = useState<Command>();
  const [code, setCode] = useState("");
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    let active = true;
    if (!device.offline)
      void enabled()
        .then(async (on) => {
          if (!on) return;
          const view = await familyAPI<Family>();
          if (active) setFamily(view);
        })
        .catch(() => {
          if (active) setFailed(true);
        });
    return () => {
      active = false;
    };
  }, [device.offline]);
  if (device.offline || (!family?.emergency && !failed)) return null;
  const logins = entries.filter((e) => e.item.kind === "login" && e.item.value && !e.item.archived && !e.item.reprompt);
  const contacts = Object.keys(family?.members ?? {}).filter((id) => id !== family?.self);
  async function refresh() {
    setFailed(false);
    try {
      setFamily(await familyAPI<Family>());
      window.dispatchEvent(new Event("keyfold:emergency"));
    } catch {
      setFailed(true);
    }
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!pending || busy || !family || device.offline) return;
    const password = String(new FormData(event.currentTarget).get("master") ?? "");
    event.currentTarget.reset();
    setBusy(true);
    setFailed(false);
    setCopied(false);
    setCode("");
    const { action, target } = pending;
    try {
      const identity = await verifyMaster(password);
      if (action === "read") {
        const current = await familyAPI<Family>();
        const snapshot = current.emergency?.find(
          (g) => g.owner === target && g.contact === current.self && g.status === "released",
        );
        if (!snapshot?.envelope) throw new Error();
        const item = await decryptItem(fromBase64(snapshot.envelope), identity);
        if (!isItem(item) || item.kind !== "login" || !item.value || !isUnlocked()) throw new Error();
        await copySecret(item.value);
        setCopied(true);
      } else {
        const envelopes: Record<string, string> = {};
        if (action === "confirm") {
          const entry = logins.find((e) => `${e.id}.${e.etag}` === login);
          const recipient = family.members[target]?.recipient;
          if (!entry || !recipient) throw new Error();
          const fingerprint = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(recipient));
          if (Array.from(new Uint8Array(fingerprint), (n) => n.toString(16).padStart(2, "0")).join("") !== target)
            throw new Error();
          envelopes[target] = toBase64(
            await encryptItem(
              {
                v: ITEM_VERSION,
                name: entry.item.name,
                kind: "login",
                value: entry.item.value,
                note: "",
                updated_at: new Date().toISOString(),
              },
              recipient,
            ),
          );
        }
        if (!isUnlocked()) throw new Error();
        await familyAPI({
          revision: family.revision,
          action: `emergency-${action}`,
          target,
          delay: Number(delay),
          envelopes,
          code: action === "confirm" ? code : undefined,
        });
      }
      setPending(undefined);
      setLogin("");
      await refresh();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }
  function action(name: keyof typeof actions, target: string) {
    return (
      <Button
        type="button"
        disabled={busy || !target}
        variant="outline"
        size="sm"
        onClick={() => {
          setPending({ action: name, target });
          setCode("");
          setLogin("");
          setCopied(false);
        }}
      >
        {actions[name][lang]}
      </Button>
    );
  }
  return (
    <Card id="emergency">
      <CardHeader>
        <CardTitle>{fr ? "Accès d’urgence" : "Emergency access"}</CardTitle>
        <CardDescription>
          {fr
            ? "Confirmez l’identifiant du contact hors de Keyfold. L’invitation expire après 24 h. Une copie du nom et du mot de passe choisis reste disponible 90 jours, sans mises à jour. Les alertes apparaissent uniquement dans le coffre ouvert."
            : "Confirm the contact ID outside Keyfold. Invitations expire in 24 hours. A static copy of the selected name and password lasts 90 days. Alerts appear only in the open vault."}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">
        <Button type="button" variant="outline" disabled={busy} onClick={refresh}>
          {fr ? "Actualiser" : "Refresh"}
        </Button>
        {contacts.length ? (
          <>
            <Label htmlFor="emergency-contact">{fr ? "Contact de confiance" : "Trusted contact"}</Label>
            <Select value={contact} onValueChange={setContact}>
              <SelectTrigger id="emergency-contact" className="max-w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {contacts.map((id) => (
                  <SelectItem key={id} value={id}>
                    {id}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Label htmlFor="emergency-delay">{fr ? "Délai avant accès" : "Waiting period"}</Label>
            <Select value={delay} onValueChange={setDelay}>
              <SelectTrigger id="emergency-delay">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {[1, 3, 7, 14, 30].map((n) => (
                  <SelectItem key={n} value={String(n)}>
                    {n} {fr ? "j" : "d"}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {action("invite", contact)}
          </>
        ) : (
          <p>{fr ? "Ajoutez un membre pour commencer." : "Add a member to begin."}</p>
        )}
        {family?.emergency?.map((g) => {
          const mine = g.owner === family.self;
          const target = mine ? g.contact : g.owner;
          return (
            <div key={g.owner + g.contact} className="grid gap-2 border-t pt-3">
              <p className="font-mono text-xs wrap-anywhere">{target}</p>
              <p className="text-sm">
                {states[g.status][lang]} · {g.delay} {fr ? "j" : "d"} · {fr ? "Échéance" : "Expires"}{" "}
                {new Date(g.expires).toLocaleString()}
              </p>
              {g.status === "waiting" && (
                <p role="status">
                  {fr ? "Accès possible le" : "Available from"} {new Date(g.available).toLocaleString()}
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                {!mine && g.status === "invited" && action("accept", target)}
                {mine && g.status === "accepted" && action("confirm", target)}
                {!mine && g.status === "active" && action("request", target)}
                {!mine && g.status === "waiting" && action("cancel", target)}
                {!mine && g.status === "waiting" && Date.parse(g.available) <= Date.now() && action("release", target)}
                {!mine && g.status === "released" && action("read", target)}
                {mine && g.status === "waiting" && action("deny", target)}
                {mine && !["revoked", "denied", "expired"].includes(g.status) && action("revoke", target)}
              </div>
            </div>
          );
        })}
        {pending && (
          <form className="grid gap-3" onSubmit={submit} key={pending.action + pending.target}>
            <p className="text-sm wrap-anywhere">
              {actions[pending.action][lang]} · {pending.target}
            </p>
            {pending.action === "confirm" && (
              <>
                <Label htmlFor="emergency-login">{fr ? "Connexion à transmettre" : "Login to share"}</Label>
                <Select value={login} onValueChange={setLogin}>
                  <SelectTrigger id="emergency-login">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {logins.map((e) => (
                      <SelectItem key={e.id} value={`${e.id}.${e.etag}`}>
                        {e.item.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Label htmlFor="emergency-code">{t.common.twoFactorCode}</Label>
                <TotpCodeInput id="emergency-code" value={code} onChange={setCode} disabled={busy} />
              </>
            )}
            <Label htmlFor="emergency-master">{t.common.masterPassword}</Label>
            <PasswordInput
              name="master"
              id="emergency-master"
              required
              autoComplete="current-password"
              label={t.common.masterPassword}
              disabled={busy}
            />
            <Button type="submit" disabled={busy || (pending.action === "confirm" && (!login || code.length !== 6))}>
              {busy ? "…" : actions[pending.action][lang]}
            </Button>
            <Button type="button" variant="ghost" disabled={busy} onClick={() => setPending(undefined)}>
              {t.common.cancel}
            </Button>
          </form>
        )}
        {copied && <p role="status">{fr ? "Mot de passe copié." : "Password copied."}</p>}
        {failed && (
          <p role="alert" className="text-sm text-destructive">
            {fr
              ? "Action non confirmée. Actualisez et vérifiez les informations."
              : "Action unconfirmed. Refresh and check the details."}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
