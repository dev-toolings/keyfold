import { Copy, KeyRound, LoaderCircle, Trash } from "lucide-react";
import { type FormEvent, useCallback, useEffect, useState } from "react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { FieldError } from "@/components/ui/field-error";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { useToast } from "@/components/ui/toast";
import { useT } from "@/i18n";
import { errorMessage, formatShortDate } from "@/lib/labels";
import * as vault from "@/vault";
import { useVault } from "@/vault-context";
import { AgentProfileCard } from "./agent-profile";

export function AiPage() {
  const t = useT();
  return (
    <div className="mx-auto container flex max-w-2xl flex-col gap-4">
      <DepositsCard />
      <AgentProfileCard />
      <DepositKeysCard />
      <Card>
        <CardHeader>
          <CardTitle>
            <h2>{t.ai.fullAccess}</h2>
          </CardTitle>
          <CardDescription>
            {t.ai.fullAccessAdds} <code>kf.vaultHealth</code> {t.ai.fullAccessReads}{" "}
            <code>{`kf -server ${window.location.origin} unlock`}</code> {t.ai.fullAccessBefore}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <pre className="overflow-x-auto rounded-lg bg-muted p-3 font-mono text-xs">
            <code>{`claude mcp add keyfold -s user -e KEYFOLD_SERVER=${window.location.origin} -- kf mcp`}</code>
          </pre>
        </CardContent>
      </Card>
    </div>
  );
}

/** Deposits whose name already holds another value: the owner decides, the agent never does. */
function DepositsCard() {
  const t = useT();
  const { depositConflicts, depositsAdded, resolveDeposit, error } = useVault();
  const [busy, setBusy] = useState<string | null>(null);
  if (depositConflicts.length === 0 && depositsAdded.length === 0) return null;

  async function choose(conflict: vault.DepositConflict, choice: vault.DepositChoice) {
    setBusy(`${conflict.keyId}/${conflict.id}`);
    await resolveDeposit(conflict, choice);
    setBusy(null);
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>{t.ai.deposits}</h2>
        </CardTitle>
        <CardDescription>
          {depositsAdded.length > 0 && (
            <span role="status" className="block wrap-anywhere">
              {t.ai.depositsAdded(depositsAdded.join(", "))}
            </span>
          )}
          {depositConflicts.length > 0 && t.ai.conflictsText}
        </CardDescription>
      </CardHeader>
      {depositConflicts.length > 0 && (
        <CardContent className="grid gap-3">
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          <ul className="grid gap-3">
            {depositConflicts.map((c) => {
              const key = `${c.keyId}/${c.id}`;
              return (
                <li key={key} className="grid gap-3 rounded-lg border p-3">
                  <div className="min-w-0 text-sm">
                    <p className="font-medium wrap-anywhere">{c.item.name}</p>
                    <p className="text-muted-foreground wrap-anywhere">
                      {t.ai.depositedBy(c.keyName, formatShortDate(c.created))}
                    </p>
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <AlertDialog>
                      <AlertDialogTrigger asChild>
                        <Button size="sm" variant="outline" disabled={busy === key}>
                          {t.ai.replace}
                        </Button>
                      </AlertDialogTrigger>
                      <AlertDialogContent>
                        <AlertDialogHeader>
                          <AlertDialogTitle className="wrap-anywhere">
                            {t.ai.replaceTitle(c.item.name)}
                          </AlertDialogTitle>
                          <AlertDialogDescription>{t.ai.replaceText(c.keyName)}</AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                          <AlertDialogCancel>{t.common.cancel}</AlertDialogCancel>
                          <AlertDialogAction onClick={() => choose(c, "replace")}>{t.ai.replace}</AlertDialogAction>
                        </AlertDialogFooter>
                      </AlertDialogContent>
                    </AlertDialog>
                    <Button size="sm" variant="outline" disabled={busy === key} onClick={() => choose(c, "keep-both")}>
                      {t.ai.keepBoth}
                    </Button>
                    <Button size="sm" variant="ghost" disabled={busy === key} onClick={() => choose(c, "reject")}>
                      {busy === key && <LoaderCircle aria-hidden="true" className="animate-spin" />}
                      {t.ai.reject}
                    </Button>
                  </div>
                </li>
              );
            })}
          </ul>
        </CardContent>
      )}
    </Card>
  );
}

/** Keys that let an agent deposit items and list names without unlocking the vault. */
function DepositKeysCard() {
  const t = useT();
  const notify = useToast();
  const [keys, setKeys] = useState<vault.DepositKeyInfo[] | null>(null);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [nameError, setNameError] = useState("");
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState<{ name: string; value: string } | null>(null);

  const load = useCallback(async () => {
    setError("");
    try {
      setKeys(await vault.depositKeys());
    } catch (e) {
      setError(errorMessage(e));
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  async function create(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const trimmed = name.trim();
    if (!trimmed) {
      setNameError(t.ai.keyNameRequired);
      e.currentTarget.querySelector<HTMLInputElement>("#deposit-key-name")?.focus();
      return;
    }
    setNameError("");
    setBusy(true);
    setError("");
    try {
      const value = await vault.createDepositKey(trimmed);
      setCreated({ name: trimmed, value });
      setName("");
      // The agent can list names right away, from a fresh listing: another
      // client may have changed the vault since this page loaded.
      await vault.refreshCatalogs((await vault.listItems()).entries);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  async function revoke(key: vault.DepositKeyInfo) {
    setError("");
    try {
      await vault.revokeDepositKey(key.id);
      notify("success", t.ai.keyRevoked(key.name));
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  const command =
    created &&
    `claude mcp add keyfold -s user -e KEYFOLD_SERVER=${window.location.origin} -e KEYFOLD_DEPOSIT_KEY=${created.value} -- kf mcp -deposit`;

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>{t.ai.depositKeys}</h2>
        </CardTitle>
        <CardDescription>
          {t.ai.depositKeysAgent}
          <code>kf mcp -deposit</code>
          {t.ai.depositKeysText}
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        {created && command && (
          <div role="status" className="grid gap-2 rounded-lg border p-3">
            <p className="text-sm font-medium wrap-anywhere">{t.ai.keyCreated(created.name)}</p>
            <pre className="overflow-x-auto rounded-lg bg-muted p-3 font-mono text-xs">
              <code>{command}</code>
            </pre>
            <p className="text-sm text-muted-foreground">
              <code>kf</code> {t.ai.pathMustHold} <code>PATH</code>
              {t.ai.pathPrivateCertificate} <code>-e SSL_CERT_DIR=</code> {t.ai.pathCertificateFolder}
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="outline"
                onClick={async () => {
                  await navigator.clipboard.writeText(command);
                  notify("success", t.ai.commandCopied);
                }}
              >
                <Copy aria-hidden="true" />
                {t.ai.copyCommand}
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setCreated(null)}>
                {t.ai.keyCopied}
              </Button>
            </div>
          </div>
        )}
        {keys === null ? (
          error ? null : (
            <Skeleton className="h-16" />
          )
        ) : keys.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t.ai.noKey}</p>
        ) : (
          <ul className="grid gap-2">
            {keys.map((k) => (
              <li key={k.id} className="flex items-center justify-between gap-3 rounded-lg border p-3">
                <div className="flex min-w-0 items-center gap-2.5 text-sm">
                  <KeyRound aria-hidden="true" className="size-4 shrink-0" />
                  <div className="min-w-0">
                    <p className="font-medium wrap-anywhere">{k.name}</p>
                    <p className="text-muted-foreground">{t.ai.createdOn(formatShortDate(k.created))}</p>
                  </div>
                </div>
                <AlertDialog>
                  <AlertDialogTrigger asChild>
                    <Button size="sm" variant="ghost" aria-label={t.ai.revokeKey(k.name)}>
                      <Trash aria-hidden="true" />
                      {t.ai.revoke}
                    </Button>
                  </AlertDialogTrigger>
                  <AlertDialogContent>
                    <AlertDialogHeader>
                      <AlertDialogTitle className="wrap-anywhere">{t.ai.revokeTitle(k.name)}</AlertDialogTitle>
                      <AlertDialogDescription>{t.ai.revokeText}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                      <AlertDialogCancel>{t.common.cancel}</AlertDialogCancel>
                      <AlertDialogAction variant="destructive" onClick={() => revoke(k)}>
                        {t.ai.revoke}
                      </AlertDialogAction>
                    </AlertDialogFooter>
                  </AlertDialogContent>
                </AlertDialog>
              </li>
            ))}
          </ul>
        )}
        <form noValidate onSubmit={create} className="flex flex-col gap-2 sm:flex-row sm:items-end">
          <div className="flex min-w-0 flex-1 flex-col gap-2">
            <Label htmlFor="deposit-key-name">{t.ai.newKeyName}</Label>
            <Input
              id="deposit-key-name"
              maxLength={64}
              autoComplete="off"
              aria-invalid={!!nameError}
              aria-describedby={nameError ? "deposit-key-name-error" : undefined}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
            <FieldError id="deposit-key-name" error={nameError} />
          </div>
          <Button type="submit" size="sm" disabled={busy}>
            {busy && <LoaderCircle aria-hidden="true" className="animate-spin" />}
            {t.ai.createKey}
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}
