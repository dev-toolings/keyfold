import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { useLang } from "@/i18n";
import { copySecret } from "@/lib/clipboard";
import {
  downloadAttachment,
  fromBase64,
  isUnlocked,
  offlineState,
  toBase64,
  unwrapIdentity,
  wrapIdentity,
} from "@/vault";
import { useVault } from "@/vault-context";

const labels = {
  fr: {
    title: "Lien temporaire",
    intro:
      "Le destinataire doit pouvoir joindre ce serveur privé. Le lien expire aussi au redémarrage du serveur. Envoyez le mot de passe séparément.",
    select: "Choisir une valeur ou un fichier",
    value: "Valeur",
    file: "Fichier",
    minutes: "Durée en minutes (1 à 1 440)",
    reads: "Lectures (1 à 10)",
    password: "Mot de passe supplémentaire",
    optional: "facultatif",
    create: "Créer le lien",
    copy: "Copier",
    revoke: "Révoquer",
    list: "Actualiser les liens",
    empty: "Aucun lien actif.",
    failed: "Partage indisponible. Vérifiez la connexion et l’activation du partage sur ce serveur.",
    copyFailed: "Copie impossible. Autorisez le presse-papiers.",
    copied: "Copié.",
    offline: "Reconnectez-vous au serveur pour gérer les liens.",
    preview: "Le destinataire recevra uniquement",
    small: "Fichiers jusqu’à 384 Kio. Les éléments protégés par une nouvelle saisie du mot de passe sont exclus.",
    expires: "Expiration",
    left: "Lectures restantes",
    open: "Ouvrir",
    download: "Télécharger",
    unavailable: "Lien indisponible. Vérifiez le lien, la connexion au réseau privé et le mot de passe.",
    hint: "L’ouverture consomme une lecture. Fermez cet onglet après consultation.",
    close: "Effacer",
    wait: "Traitement en cours…",
  },
  en: {
    title: "Temporary link",
    intro:
      "The recipient needs access to this private server. A server restart also expires the link. Send the password separately.",
    select: "Choose a value or file",
    value: "Value",
    file: "File",
    minutes: "Minutes (1 to 1440)",
    reads: "Reads (1 to 10)",
    password: "Additional password",
    optional: "optional",
    create: "Create link",
    copy: "Copy",
    revoke: "Revoke",
    list: "Refresh links",
    empty: "No active links.",
    failed: "Sharing unavailable. Check your connection and whether sharing is enabled on this server.",
    copyFailed: "Could not copy. Allow clipboard access.",
    copied: "Copied.",
    offline: "Reconnect to manage links.",
    preview: "The recipient will receive only",
    small: "Files up to 384 KiB. Items requiring a password re-prompt are excluded.",
    expires: "Expires",
    left: "Reads left",
    open: "Open",
    download: "Download",
    unavailable: "Link unavailable. Check your link, private network connection and password.",
    hint: "Opening consumes a read. Close this tab after viewing.",
    close: "Clear",
    wait: "Working…",
  },
};

type Link = { id: string; expires: string; reads: number };
type Payload = { value: string; file?: string };
const maxFile = 384 * 1024;
async function request<T>(path: string, body?: unknown): Promise<T> {
  const recipient = path === "/open";
  if (!recipient && (!isUnlocked() || offlineState().offline)) throw new Error();
  const res = await fetch(`/api/v1/shares${path}`, {
    method: body ? "POST" : "GET",
    cache: "no-store",
    credentials: recipient ? "omit" : "same-origin",
    headers: { "X-Keyfold-CSRF": "1", "Content-Type": "application/json" },
    body: body ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(15000),
  });
  if (!res.ok) throw new Error();
  return res.status === 204 ? (undefined as T) : await res.json();
}

export function ShareCard() {
  const { lang } = useLang();
  const text = labels[lang];
  const { entries, device } = useVault();
  const [chosen, setChosen] = useState("");
  const [password, setPassword] = useState("");
  const [minutes, setMinutes] = useState(60);
  const [reads, setReads] = useState(1);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const [links, setLinks] = useState<Link[] | null>(null);
  const [created, setCreated] = useState<{ url: string; id: string } | null>(null);
  const options = entries
    .filter((e) => !e.item.reprompt && !e.item.archived)
    .flatMap(({ id, item, etag }) => {
      const prefix = `${id}.${etag}`;
      const title = `${item.name} · `;
      const values = item.value ? [{ id: prefix, title: title + text.value, value: item.value, ref: undefined }] : [];
      const files = (item.attachments ?? [])
        .filter((file) => file.size <= maxFile)
        .map((file) => ({
          id: `${prefix}.${file.id}`,
          title: `${title}${text.file} · ${file.name}`,
          value: "",
          ref: file,
        }));
      return [...values, ...files];
    });
  const selected = options.find((o) => o.id === chosen);
  async function perform(action: "list" | "create" | "revoke", id?: string) {
    if (busy || device.offline) return;
    setBusy(true);
    setError("");
    setCopied(false);
    try {
      if (action === "create" && selected) {
        const payload: Payload = selected.ref
          ? { file: selected.ref.name, value: toBase64(await downloadAttachment(selected.ref)) }
          : { value: selected.value };
        const key = Array.from(crypto.getRandomValues(new Uint8Array(32)), (b) => b.toString(16).padStart(2, "0")).join(
          "",
        );
        const ciphertext = toBase64(await wrapIdentity(JSON.stringify(payload), key + password));
        const result = await request<{ id: string; token: string }>("", { ciphertext, minutes, reads });
        if (!/^[a-f0-9]{64}$/.test(result.token)) throw new Error();
        setCreated({
          url: `${location.origin}/personal/share#${result.token}.${key}.${password ? "1" : "0"}`,
          id: result.id,
        });
        setChosen("");
        setPassword("");
      } else if (action === "revoke") {
        await request("/revoke", { id });
        if (id === created?.id) setCreated(null);
      }
      const rows = await request<Link[]>("");
      setLinks(rows);
      setCreated((previous) => (previous && rows.some((r) => r.id === previous.id) ? previous : null));
    } catch {
      setError(text.failed);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{text.title}</CardTitle>
        <CardDescription>{text.intro}</CardDescription>
        <CardDescription>{text.small}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3" aria-busy={busy}>
        {device.offline ? (
          <p role="status">{text.offline}</p>
        ) : (
          <>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void perform("create");
              }}
            >
              <fieldset className="grid gap-3" disabled={busy}>
                <Label htmlFor="share-item">{text.select}</Label>
                <select
                  id="share-item"
                  required
                  className="w-full min-w-0 rounded-lg border border-input bg-background p-2 text-sm"
                  value={chosen}
                  onChange={(e) => setChosen(e.target.value)}
                >
                  <option value="">{text.select}</option>
                  {options.map((o) => (
                    <option key={o.id} value={o.id}>
                      {o.title}
                    </option>
                  ))}
                </select>
                <Label htmlFor="share-password">
                  {text.password} ({text.optional})
                </Label>
                <PasswordInput
                  id="share-password"
                  label={text.password}
                  autoComplete="new-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                />
                <Label htmlFor="share-minutes">{text.minutes}</Label>
                <Input
                  id="share-minutes"
                  type="number"
                  min={1}
                  max={1440}
                  required
                  value={minutes}
                  onChange={(e) => setMinutes(Number(e.target.value))}
                />
                <Label htmlFor="share-reads">{text.reads}</Label>
                <Input
                  id="share-reads"
                  type="number"
                  min={1}
                  max={10}
                  required
                  value={reads}
                  onChange={(e) => setReads(Number(e.target.value))}
                />
                {selected && (
                  <p className="wrap-anywhere text-sm">
                    {text.preview} · {selected.title}
                  </p>
                )}
                <Button type="submit" disabled={!selected}>
                  {text.create}
                </Button>
              </fieldset>
            </form>
            {created && (
              <div className="flex items-center gap-2">
                <code>{created.id.slice(0, 8)}</code>
                <Button
                  type="button"
                  onClick={() =>
                    void copySecret(created.url).then(
                      () => setCopied(true),
                      () => setError(text.copyFailed),
                    )
                  }
                >
                  {text.copy}
                </Button>
                {copied && <span role="status">{text.copied}</span>}
              </div>
            )}
            <Button type="button" variant="outline" disabled={busy} onClick={() => void perform("list")}>
              {text.list}
            </Button>
            {busy && <p role="status">{text.wait}</p>}
            {error && <p role="alert">{error}</p>}
            {links?.length === 0 && <p role="status">{text.empty}</p>}
            {links?.map((link) => (
              <div key={link.id} className="flex flex-wrap items-center gap-2 border-t pt-2 text-sm">
                <code>{link.id.slice(0, 8)}</code>
                <span>
                  {text.expires} · {new Date(link.expires).toLocaleString(lang)}
                </span>
                <span>
                  {text.left} · {link.reads}
                </span>
                <Button
                  type="button"
                  disabled={busy}
                  variant="outline"
                  size="sm"
                  onClick={() => void perform("revoke", link.id)}
                >
                  {text.revoke}
                </Button>
              </div>
            ))}
          </>
        )}
      </CardContent>
    </Card>
  );
}

export function ShareReceiver() {
  const { lang } = useLang();
  const text = labels[lang];
  const [parts, setParts] = useState(() => /^#([a-f0-9]{64})\.([a-f0-9]{64})\.([01])$/.exec(location.hash));
  const [password, setPassword] = useState("");
  const [encrypted, setEncrypted] = useState<string | null>(null);
  const [payload, setPayload] = useState<Payload | null>(null);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  useEffect(() => {
    history.replaceState(history.state, "", location.pathname);
  }, []);
  async function open() {
    if (!parts || busy) return;
    setBusy(true);
    setStatus("");
    try {
      const ciphertext = encrypted ?? (await request<{ ciphertext: string }>("/open", { token: parts[1] })).ciphertext;
      setEncrypted(ciphertext);
      const item: Payload = JSON.parse(await unwrapIdentity(fromBase64(ciphertext), parts[2] + password));
      if (typeof item.value !== "string" || (item.file !== undefined && typeof item.file !== "string"))
        throw new Error();
      setPayload(item);
      setParts(null);
      setEncrypted(null);
    } catch {
      setStatus(text.unavailable);
    } finally {
      setBusy(false);
      setPassword("");
    }
  }
  function download(file: string, value: string) {
    const href = URL.createObjectURL(
      new Blob([fromBase64(value) as Uint8Array<ArrayBuffer>], { type: "application/octet-stream" }),
    );
    const link = document.createElement("a");
    link.download = file;
    link.href = href;
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(href), 30000);
  }
  return (
    <main className="mx-auto max-w-lg p-4">
      <Card>
        <CardHeader>
          <CardTitle>{text.title}</CardTitle>
          <CardDescription>{text.hint}</CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3" aria-busy={busy}>
          {payload ? (
            <>
              {payload.file ? (
                <Button type="button" onClick={() => download(payload.file ?? "download", payload.value)}>
                  {text.download} · {payload.file}
                </Button>
              ) : (
                <>
                  <pre className="whitespace-pre-wrap wrap-anywhere">{payload.value}</pre>
                  <Button
                    type="button"
                    onClick={() =>
                      void copySecret(payload.value).then(
                        () => setStatus(text.copied),
                        () => setStatus(text.copyFailed),
                      )
                    }
                  >
                    {text.copy}
                  </Button>
                </>
              )}
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setPayload(null);
                  setStatus("");
                }}
              >
                {text.close}
              </Button>
            </>
          ) : parts ? (
            <form
              className="grid gap-3"
              onSubmit={(e) => {
                e.preventDefault();
                void open();
              }}
            >
              {parts[3] === "1" && (
                <>
                  <Label htmlFor="receiver-password">{text.password}</Label>
                  <PasswordInput
                    id="receiver-password"
                    label={text.password}
                    autoComplete="off"
                    disabled={busy}
                    required
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                  />
                </>
              )}
              <Button type="submit" disabled={busy}>
                {busy ? text.wait : text.open}
              </Button>
            </form>
          ) : (
            <p>{text.unavailable}</p>
          )}
          {status && <p role="status">{status}</p>}
        </CardContent>
      </Card>
    </main>
  );
}
