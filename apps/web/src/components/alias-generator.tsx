import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { useLang } from "@/i18n";
import { type AliasProvider, createAlias } from "@/lib/alias";
import { status } from "@/vault";
import { useVault } from "@/vault-context";

export function AliasGenerator({ onAccept }: { onAccept: (username: string) => void }) {
  const fr = useLang().lang === "fr";
  const { device } = useVault();
  const [providers, setProviders] = useState<AliasProvider[]>([]);
  const [provider, setProvider] = useState<AliasProvider>("simplelogin");
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [alias, setAlias] = useState("");
  const [domain, setDomain] = useState("anonaddy.me");
  const [keys, setKeys] = useState({ simplelogin: "", addy: "" });
  useEffect(() => {
    let active = true;
    if (!device.offline)
      void status()
        .then((response) => {
          const names = (response as { aliasProviders?: string[] }).aliasProviders ?? [];
          const enabled = (["simplelogin", "addy"] as const).filter((n) => names.includes(n));
          if (active && enabled.length) {
            setProviders(enabled);
            setProvider(enabled[0]);
          }
        })
        .catch(() => {});
    return () => {
      active = false;
    };
  }, [device.offline]);
  if (!providers.length) return null;
  function toggle(value: boolean) {
    if (busy) return;
    setOpen(value);
    setKeys({ simplelogin: "", addy: "" });
    setAlias("");
    setError("");
  }
  async function request() {
    if (device.offline || busy || error === "unknown" || alias) return;
    setError("");
    setBusy(true);
    try {
      setAlias(await createAlias(provider, keys[provider], domain, navigator.onLine));
    } catch (e) {
      setError(e instanceof Error ? e.message : "unknown");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog open={open} onOpenChange={toggle}>
      <DialogTrigger asChild>
        <Button type="button" disabled={device.offline} variant="outline" size="sm">
          {fr ? "Créer un alias e-mail" : "Create email alias"}
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{fr ? "Nouvel alias" : "New alias"}</DialogTitle>
          <DialogDescription>
            {fr
              ? "Le fournisseur reçoit uniquement sa clé API et, pour Addy.io, le domaine et le format. La fermeture efface ces clés de ce formulaire."
              : "The provider receives only its API key and, for Addy.io, the domain and format. Closing this form clears both keys."}
          </DialogDescription>
        </DialogHeader>
        <div className="flex flex-wrap gap-2">
          {providers.map((p) => (
            <Button
              key={p}
              type="button"
              variant={provider === p ? "default" : "outline"}
              aria-pressed={p === provider}
              disabled={busy || !!alias || error === "unknown"}
              onClick={() => {
                setProvider(p);
                setError("");
              }}
            >
              {p === "addy" ? "Addy.io" : "SimpleLogin"}
            </Button>
          ))}
        </div>
        <Label htmlFor="alias-key">{fr ? "Clé API" : "API key"}</Label>
        <PasswordInput
          id="alias-key"
          key={provider}
          label="API"
          autoComplete="off"
          disabled={busy}
          value={keys[provider]}
          onChange={(e) => setKeys({ ...keys, [provider]: e.target.value })}
        />
        {provider === "addy" && (
          <>
            <Label htmlFor="alias-domain">{fr ? "Domaine" : "Domain"}</Label>
            <Input
              id="alias-domain"
              disabled={busy}
              value={domain}
              onChange={(e) => setDomain(e.target.value.trim())}
            />
          </>
        )}
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error === "quota"
              ? fr
                ? "Quota atteint."
                : "Quota exceeded."
              : error === "denied"
                ? fr
                  ? "Accès refusé. Vérifiez la clé."
                  : "Access denied. Check the key."
                : error === "offline"
                  ? fr
                    ? "Connexion requise."
                    : "Connection required."
                  : error === "invalid"
                    ? fr
                      ? "Vérifiez le domaine et la clé."
                      : "Check the domain and key."
                    : fr
                      ? "Création incertaine. Consultez le fournisseur avant tout nouvel essai."
                      : "Creation uncertain. Check your provider before trying again."}
          </p>
        )}
        {alias ? (
          <>
            <output className="wrap-anywhere">{alias}</output>
            <Button
              type="button"
              disabled={device.offline}
              onClick={() => {
                onAccept(alias);
                toggle(false);
              }}
            >
              {fr ? "Insérer cette adresse" : "Insert address"}
            </Button>
          </>
        ) : (
          <Button
            type="button"
            disabled={busy || !keys[provider].trim() || device.offline || error === "unknown"}
            onClick={request}
          >
            {busy ? "…" : fr ? "Demander un alias" : "Request alias"}
          </Button>
        )}
      </DialogContent>
    </Dialog>
  );
}
