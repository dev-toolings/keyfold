import { type FormEvent, useCallback, useEffect, useState } from "react";
import { TotpCodeInput } from "@/components/totp-code-input";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useLang } from "@/i18n";
import { webAuthn } from "@/vault";

type Key = { id: string; name: string };

export function SecurityKeys() {
  const fr = useLang().lang === "fr";
  const [keys, setKeys] = useState<Key[]>();
  const [remove, setRemove] = useState<Key>();
  const [name, setName] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  const supported =
    location.protocol === "https:" &&
    typeof PublicKeyCredential !== "undefined" &&
    typeof PublicKeyCredential.parseCreationOptionsFromJSON === "function";
  const reload = useCallback(async (signal?: AbortSignal) => {
    setFailed(false);
    try {
      const list = await webAuthn<Key[]>("list");
      if (!signal?.aborted) setKeys(list);
    } catch {
      if (!signal?.aborted) setFailed(true);
    }
  }, []);
  useEffect(() => {
    if (!supported) return;
    const controller = new AbortController();
    void reload(controller.signal);
    return () => controller.abort();
  }, [supported, reload]);
  if (!supported) return null;
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy || code.length !== 6) return;
    setBusy(true);
    setFailed(false);
    setCode("");
    try {
      if (remove) await webAuthn("remove", { code, id: remove.id });
      else {
        const { id, options } = await webAuthn<{
          id: string;
          options: { publicKey: PublicKeyCredentialCreationOptionsJSON };
        }>("register", { code, name: name.trim() });
        const result = await navigator.credentials.create({
          publicKey: PublicKeyCredential.parseCreationOptionsFromJSON(options.publicKey),
        });
        if (!(result instanceof PublicKeyCredential)) throw new Error("Unavailable");
        await webAuthn("confirm", { id, credential: result.toJSON() });
      }
      setRemove(undefined);
      setName("");
      setKeys(undefined);
      await reload();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{fr ? "Clés d’accès et de sécurité" : "Passkeys and security keys"}</CardTitle>
        <CardDescription>
          {fr
            ? "Ces clés remplacent le code à la connexion web. Le mot de passe principal déchiffre toujours le coffre. Désactiver le deuxième facteur retire toutes les clés."
            : "These keys replace the code at web sign-in. Your master password still decrypts the vault. Disabling two-step login removes all keys."}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4" aria-busy={busy || (!keys && !failed)}>
        {keys?.length === 0 && (
          <p className="text-sm text-muted-foreground">{fr ? "Aucune clé enregistrée." : "No registered keys."}</p>
        )}
        {keys?.map((key) => (
          <div key={key.id} className="flex items-center justify-between gap-2">
            <span className="min-w-0 wrap-anywhere">{key.name}</span>
            <Button
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() => {
                setRemove(key);
                setCode("");
              }}
            >
              {fr ? "Retirer" : "Remove"}
            </Button>
          </div>
        ))}
        {keys && (
          <form className="grid gap-3" onSubmit={save}>
            {remove ? (
              <p className="text-sm wrap-anywhere">
                {fr ? `Retirer la clé « ${remove.name} » ?` : `Remove “${remove.name}”?`}
              </p>
            ) : (
              <>
                <Label htmlFor="key-label">{fr ? "Nom de la nouvelle clé" : "New key name"}</Label>
                <Input
                  id="key-label"
                  maxLength={50}
                  required
                  disabled={busy}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </>
            )}
            <Label htmlFor="key-code">
              {fr ? "Code de l’application d’authentification" : "Authenticator app code"}
            </Label>
            <TotpCodeInput id="key-code" disabled={busy} value={code} onChange={setCode} />
            <div className="flex flex-wrap gap-2">
              <Button
                type="submit"
                variant={remove ? "destructive" : "default"}
                disabled={busy || code.length !== 6 || (!remove && !name.trim())}
              >
                {busy
                  ? "…"
                  : remove
                    ? fr
                      ? "Confirmer le retrait"
                      : "Confirm removal"
                    : fr
                      ? "Enregistrer une clé"
                      : "Register key"}
              </Button>
              {remove && (
                <Button
                  type="button"
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    setRemove(undefined);
                    setCode("");
                  }}
                >
                  {fr ? "Annuler" : "Cancel"}
                </Button>
              )}
            </div>
          </form>
        )}
        {failed && (
          <>
            <p role="alert" className="text-sm text-destructive">
              {fr
                ? "Vérification impossible. Vérifiez le serveur et utilisez un nouveau code."
                : "Unable to verify. Check the server and use a new code."}
            </p>
            <Button variant="outline" onClick={() => void reload()}>
              {fr ? "Actualiser" : "Refresh"}
            </Button>
          </>
        )}
      </CardContent>
    </Card>
  );
}
