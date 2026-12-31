import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useLang } from "@/i18n";
import { copySecret } from "@/lib/clipboard";
import {
  decryptItem,
  encryptItem,
  familyAPI,
  fromBase64,
  ITEM_VERSION,
  isItem,
  isUnlocked,
  toBase64,
  verifyMaster,
} from "@/vault";
import { useVault } from "@/vault-context";

type Collection = {
  access: "view" | "edit";
  grants: Record<string, string>;
  recipients: Record<string, string>;
  items: Record<string, string>;
};
type Family = {
  revision: number;
  self: string;
  members: Record<string, { role: "owner" | "admin" | "member" }>;
  invites: Record<string, { status: string; expires: string }>;
  transfer: string;
  collections: Record<string, Collection>;
};
type Action = { action: string; target?: string; role?: string; collection?: string; item?: string };
function id() {
  return crypto.randomUUID().replaceAll("-", "");
}

export function FamilyCard() {
  const { device, entries } = useVault();
  const fr = useLang().lang === "fr";
  const [family, setFamily] = useState<Family>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  const [target, setTarget] = useState("");
  const [selected, setSelected] = useState("");
  const [pending, setPending] = useState<{ command: Action; title: string }>();
  const [copied, setCopied] = useState(false);
  const role = family?.members[family.self]?.role;
  const owner = role === "owner";
  const manager = owner || role === "admin";
  const logins = entries.filter(
    (e) =>
      e.item.kind === "login" &&
      !e.item.archived &&
      !e.item.reprompt &&
      !e.item.attachments?.length &&
      !e.item.passkeys?.length &&
      e.item.value,
  );
  const login = logins.find((e) => `${e.id}.${e.etag}` === selected);
  async function perform(command?: Action, password = "") {
    if (busy || device.offline) return;
    setBusy(true);
    setError(false);
    setCopied(false);
    try {
      if (command && family) {
        const identity = await verifyMaster(password);
        const collection = family.collections[command.collection ?? ""];
        if (command.action === "read") {
          const current = await familyAPI<Family>();
          if (current.revision !== family.revision || current.self !== family.self) throw new Error();
          const ciphertext = current.collections[command.collection ?? ""]?.items[command.item ?? ""];
          if (!ciphertext) throw new Error();
          const record = await decryptItem(fromBase64(ciphertext), identity);
          if (!isItem(record) || record.kind !== "login" || !record.value || !isUnlocked()) throw new Error();
          await copySecret(record.value);
          setCopied(true);
        } else {
          const envelopes: Record<string, string> = {};
          if (command.action === "put") {
            if (!login || login.id !== command.target) throw new Error();
            const { name, username, value } = login.item;
            for (const [member, recipient] of Object.entries(collection.recipients)) {
              const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(recipient));
              if (Array.from(new Uint8Array(digest), (n) => n.toString(16).padStart(2, "0")).join("") !== member)
                throw new Error();
              envelopes[member] = toBase64(
                await encryptItem(
                  {
                    v: ITEM_VERSION,
                    name,
                    username,
                    value,
                    kind: "login",
                    note: "",
                    updated_at: new Date().toISOString(),
                  },
                  recipient,
                ),
              );
            }
          }
          if (!isUnlocked()) throw new Error();
          await familyAPI({
            ...command,
            target: command.action === "put" ? undefined : command.target,
            revision: family.revision,
            envelopes,
          });
        }
      }
      setPending(undefined);
      setTarget("");
      setSelected("");
      setFamily(await familyAPI<Family>());
    } catch {
      setError(true);
      setFamily(undefined);
      setPending(undefined);
    } finally {
      setBusy(false);
    }
  }
  function action(title: string, command: Action, disabled = false) {
    return (
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={busy || disabled}
        onClick={() => setPending({ command, title })}
      >
        {title}
      </Button>
    );
  }
  const labels = {
    owner: fr ? "Propriétaire" : "Owner",
    admin: fr ? "Administrateur" : "Administrator",
    member: fr ? "Membre" : "Member",
  };
  return (
    <Card>
      <CardHeader>
        <CardTitle>{fr ? "Espace familial" : "Family space"}</CardTitle>
        <CardDescription>
          {fr
            ? "Sur les serveurs qui l’autorisent. Retirer un membre ne supprime pas les copies qu’il a déjà enregistrées."
            : "Requires an enabled host. Removing a member cannot erase copies they already saved."}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3 text-sm" aria-busy={busy}>
        {device.offline ? (
          <p>{fr ? "Connexion au serveur requise." : "Server connection required."}</p>
        ) : (
          <>
            {error && (
              <p role="alert">
                {fr
                  ? "Espace indisponible ou action refusée. Rechargez les droits avant de réessayer."
                  : "Unavailable or denied. Refresh permissions before retrying."}
              </p>
            )}
            {copied && <p role="status">{fr ? "Mot de passe copié." : "Password copied."}</p>}
            {pending ? (
              <form
                className="grid gap-2"
                onSubmit={(event) => {
                  event.preventDefault();
                  const f = event.currentTarget;
                  const password = String(new FormData(f).get("master") ?? "");
                  f.reset();
                  void perform(pending.command, password);
                }}
              >
                <strong>{pending.title}</strong>
                {[pending.command.target, pending.command.collection, pending.command.item].map(
                  (x) =>
                    x && (
                      <code key={x} className="break-all">
                        {x}
                      </code>
                    ),
                )}
                {pending.command.action === "put" && family && (
                  <>
                    <p>
                      {login?.item.name} ·{" "}
                      {fr
                        ? "Nom, identifiant et mot de passe uniquement. Destinataires"
                        : "Only name, username and password. Recipients"}
                    </p>
                    {Object.keys(family.collections[pending.command.collection ?? ""].recipients).map((key) => (
                      <code key={key} className="break-all">
                        {key}
                      </code>
                    ))}
                  </>
                )}
                <Label htmlFor="family-master">{fr ? "Mot de passe principal" : "Master password"}</Label>
                <PasswordInput
                  id="family-master"
                  name="master"
                  required
                  label={fr ? "Mot de passe principal" : "Master password"}
                  autoComplete="current-password"
                />
                <Button disabled={busy}>{fr ? "Confirmer" : "Confirm"}</Button>
                <Button disabled={busy} type="button" variant="outline" onClick={() => setPending(undefined)}>
                  {fr ? "Annuler" : "Cancel"}
                </Button>
              </form>
            ) : (
              <>
                <Button variant="outline" disabled={busy} onClick={() => void perform()}>
                  {fr ? "Afficher ou actualiser" : "Show or refresh"}
                </Button>
                {family && (
                  <>
                    <p>
                      {fr ? "Votre identifiant" : "Your ID"} <code className="break-all">{family.self}</code>
                    </p>
                    {manager && (
                      <>
                        <Label htmlFor="invite">{fr ? "Identifiant du membre à inviter" : "Member ID to invite"}</Label>
                        <Input id="invite" value={target} onChange={(e) => setTarget(e.target.value.trim())} />
                        {action(
                          fr ? "Inviter" : "Invite",
                          { action: "invite", target },
                          !/^[a-f0-9]{64}$/.test(target),
                        )}
                      </>
                    )}
                    {Object.entries(family.invites).map(([key, invite]) => (
                      <div key={key} className="grid gap-1">
                        <code className="break-all">{key}</code>
                        <p>
                          {invite.status} · {new Date(invite.expires).toLocaleString()}
                        </p>
                        {invite.status === "pending" &&
                          (key === family.self
                            ? action(fr ? "Accepter l’invitation" : "Accept invitation", { action: "accept" })
                            : manager && action(fr ? "Révoquer" : "Revoke", { action: "revoke", target: key }))}
                      </div>
                    ))}
                    {Object.entries(family.members).map(([key, member]) => (
                      <div key={key} className="grid gap-2">
                        <code className="break-all">{key}</code>
                        <strong>{labels[member.role]}</strong>
                        {key !== family.self && member.role !== "owner" && manager && (
                          <div className="flex flex-wrap gap-2">
                            {owner &&
                              action(fr ? "Transférer la propriété" : "Transfer ownership", {
                                action: "transfer",
                                target: key,
                              })}
                            {owner &&
                              action(member.role === "admin" ? labels.member : labels.admin, {
                                action: "role",
                                target: key,
                                role: member.role === "admin" ? "member" : "admin",
                              })}
                            {(owner || member.role === "member") &&
                              action(fr ? "Retirer" : "Remove", { action: "remove", target: key })}
                          </div>
                        )}
                      </div>
                    ))}
                    {role && !owner && action(fr ? "Quitter la famille" : "Leave family", { action: "leave" })}
                    {family.transfer === family.self &&
                      action(fr ? "Accepter la propriété" : "Accept ownership", { action: "accept-transfer" })}
                    {manager &&
                      action(fr ? "Créer une collection" : "Create collection", { action: "create", collection: id() })}
                    {Object.entries(family.collections).map(([collection, c]) => (
                      <section className="grid gap-2 border-t pt-3" key={collection}>
                        <strong className="break-all">Collection {collection}</strong>
                        {owner &&
                          Object.keys(family.members)
                            .filter((key) => key !== family.self)
                            .map((key) => (
                              <div key={key}>
                                <code className="break-all">{key}</code>
                                <div className="flex flex-wrap gap-2">
                                  {[
                                    ["view", fr ? "Lecture" : "View"],
                                    ["edit", fr ? "Modification" : "Edit"],
                                    ["deny", fr ? "Refuser" : "Deny"],
                                    ["inherit", fr ? "Hériter" : "Inherit"],
                                  ].map(([permission, title]) => (
                                    <span key={permission}>
                                      {action(
                                        title,
                                        { action: "grant", collection, target: key, role: permission },
                                        (c.grants[key] ?? "inherit") === permission,
                                      )}
                                    </span>
                                  ))}
                                </div>
                              </div>
                            ))}
                        {c.access === "edit" && logins.length > 0 && (
                          <>
                            <Select value={selected} onValueChange={setSelected}>
                              <SelectTrigger aria-label={fr ? "Identifiant à partager" : "Login to share"}>
                                <SelectValue placeholder={fr ? "Choisir un identifiant" : "Choose a login"} />
                              </SelectTrigger>
                              <SelectContent>
                                {logins.map((e) => (
                                  <SelectItem key={e.id} value={`${e.id}.${e.etag}`}>
                                    {e.item.name}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            {action(
                              fr ? "Partager une copie" : "Share a copy",
                              { action: "put", collection, item: id(), target: login?.id },
                              !login,
                            )}
                          </>
                        )}
                        {Object.keys(c.items).map((item) => (
                          <div className="grid gap-1" key={item}>
                            <code className="break-all">{item}</code>
                            {action(fr ? "Copier le mot de passe partagé" : "Copy shared password", {
                              action: "read",
                              collection,
                              item,
                            })}
                            {c.access === "edit" &&
                              action(fr ? "Supprimer la copie partagée" : "Delete shared copy", {
                                action: "delete",
                                collection,
                                item,
                              })}
                          </div>
                        ))}
                      </section>
                    ))}
                  </>
                )}
              </>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
