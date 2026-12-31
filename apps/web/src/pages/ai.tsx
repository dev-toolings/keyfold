import { Copy, KeyRound, LoaderCircle, Trash } from "lucide-react";
import { type FormEvent, useCallback, useEffect, useState } from "react";
import { z } from "zod";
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
import { ProjectAccessCard } from "./project-access";

export function AiPage() {
  const t = useT();
  return (
    <div className="mx-auto container flex max-w-2xl flex-col gap-4">
      <DepositsCard />
      <ProjectAccessCard />
      <AgentProfileCard />
      <IntegrationsCard />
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
  const { device, loading } = useVault();
  const t = useT();
  const notify = useToast();
  const [keys, setKeys] = useState<vault.DepositKeyInfo[] | null>(null);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [nameError, setNameError] = useState("");
  const [busy, setBusy] = useState(false);
  const blocked = busy || loading || device.offline;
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
    if (blocked) return;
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
    if (blocked) return;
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
          <Button type="submit" size="sm" disabled={blocked}>
            {busy && <LoaderCircle aria-hidden="true" className="animate-spin" />}
            {t.ai.createKey}
          </Button>
        </form>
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
            <div
              role="status"
              aria-label={t.common.loading}
              className="flex items-center gap-2.5 rounded-lg border p-3"
            >
              <Skeleton className="size-4 shrink-0" />
              <div className="flex-1 space-y-2">
                <Skeleton className="h-3.5 w-2/3 max-w-44" />
                <Skeleton className="h-3 w-1/2 max-w-28" />
              </div>
              <Skeleton className="h-7 w-20" />
            </div>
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
                    <Button size="sm" variant="ghost" disabled={blocked} aria-label={t.ai.revokeKey(k.name)}>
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
      </CardContent>
    </Card>
  );
}

// Read only display metadata. No provider descriptions, schemas or commands.
const reportText = z.string().regex(/^[ -~]*$/);
const names = z
  .array(reportText.min(1))
  .nullish()
  .transform((value) => value ?? []);
const changes = ["added", "removed", "changed", "blocked"] as const;
const reportSchema = z.object({
  revision: z.string().regex(/^[a-f0-9]{64}$/),
  services: z.array(
    z.object({
      service: reportText.min(1),
      version: reportText,
      protocol: reportText,
      status: z.enum(["ready", "pending", "unavailable"]),
      added: names,
      removed: names,
      changed: names,
      blocked: names,
    }),
  ),
});

function IntegrationsCard() {
  const t = useT().ai.integrations;
  const [report, setReport] = useState<z.infer<typeof reportSchema> | null>(null);
  const [state, setState] = useState<"idle" | "loading" | "failed">("idle");
  const [filter, setFilter] = useState("");

  async function load(file: File) {
    setState("loading");
    setReport(null);
    setFilter("");
    try {
      if (file.size > 2 * 1024 * 1024) throw new Error();
      setReport(reportSchema.parse(JSON.parse(await file.text())));
      setState("idle");
    } catch {
      setState("failed");
    }
  }

  const services = report?.services ?? [];
  const query = filter.trim().toLowerCase();
  const visible = services.filter(
    (s) =>
      s.service.toLowerCase().includes(query) ||
      changes.some((key) => s[key].some((name) => name.toLowerCase().includes(query))),
  );
  const unavailable = services.some((s) => s.status === "unavailable");
  const pending = services.some((s) => s.status === "pending");
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>{t.title}</h2>
        </CardTitle>
        <CardDescription>{t.intro}</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3 text-sm">
        <pre className="overflow-x-auto rounded-lg bg-muted p-3 font-mono text-xs">
          <code>{"kf mcp diff -profile FILE > report.json"}</code>
        </pre>
        <Label htmlFor="integration-report">{t.file}</Label>
        <Input
          type="file"
          id="integration-report"
          accept=".json,application/json"
          disabled={state === "loading"}
          onChange={(event) => {
            const file = event.currentTarget.files?.[0];
            event.currentTarget.value = "";
            if (file) void load(file);
          }}
        />
        {state === "loading" && <p role="status">{t.loading}</p>}
        {state === "failed" && (
          <p role="alert" className="text-destructive">
            {t.failed}
          </p>
        )}
        {report && (
          <>
            <p role="status">
              {t.revision} <code className="wrap-anywhere text-xs">{report.revision}</code>
            </p>
            {services.length === 0 ? (
              <p>{t.empty}</p>
            ) : (
              <>
                <Label htmlFor="integration-filter">{t.filter}</Label>
                <Input
                  id="integration-filter"
                  type="search"
                  value={filter}
                  onChange={(event) => setFilter(event.target.value)}
                />
                {visible.length === 0 && <p role="status">{t.noMatch}</p>}
                <ul className="grid gap-2">
                  {visible.map((s) => (
                    <li key={s.service} className="grid min-w-0 gap-2 rounded-lg border p-3 wrap-anywhere">
                      <div className="flex flex-wrap justify-between gap-2">
                        <strong>{s.service}</strong>
                        <span>{t[s.status]}</span>
                      </div>
                      <p className="text-muted-foreground">
                        {t.version} {s.version || t.unknown} · {t.protocol} {s.protocol || t.unknown}
                      </p>
                      {changes.map(
                        (key) =>
                          s[key].length > 0 && (
                            <div key={key}>
                              <p className="font-medium">
                                {t[key]} ({s[key].length})
                              </p>
                              <ul className="list-inside list-disc font-mono text-xs">
                                {s[key].map((name) => (
                                  <li key={name}>{name}</li>
                                ))}
                              </ul>
                            </div>
                          ),
                      )}
                    </li>
                  ))}
                </ul>
                {unavailable ? (
                  <p>{t.retry}</p>
                ) : (
                  pending &&
                  !query && (
                    <>
                      <p>{t.review}</p>
                      <pre className="whitespace-pre-wrap rounded-lg bg-muted p-3 font-mono text-xs wrap-anywhere">
                        <code>{`kf mcp sync -profile FILE -approve ${report.revision}`}</code>
                      </pre>
                    </>
                  )
                )}
              </>
            )}
          </>
        )}
      </CardContent>
    </Card>
  );
}
