import {
  Check,
  Copy,
  Download,
  ExternalLink,
  Eye,
  EyeOff,
  LoaderCircle,
  Paperclip,
  Pencil,
  Plus,
  RotateCcw,
  Star,
  Trash,
  WandSparkles,
  X,
} from "lucide-react";
import { type FormEvent, useEffect, useMemo, useRef, useState } from "react";
import { useBlocker, useLocation, useNavigate, useOutletContext, useParams } from "react-router";
import { z } from "zod";
import { AliasGenerator } from "@/components/alias-generator";
import { EnvironmentBadge } from "@/components/environment-badge";
import { ProjectDialog } from "@/components/project-dialog";
import { Reprompt, RepromptSetting } from "@/components/reprompt";
import { Badge } from "@/components/reui/badge";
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
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { FieldError, focusFirstInvalidField } from "@/components/ui/field-error";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Textarea } from "@/components/ui/textarea";
import { UsernameGenerator } from "@/components/username-generator";
import { useT } from "@/i18n";
import {
  CLASSIFICATION_FIELDS,
  classificationKey,
  classificationValues,
  groupVaultProjects,
} from "@/lib/classification";
import { copySecret, copyText } from "@/lib/clipboard";
import { itemFormSchema, OPTIONAL_VALUE_KINDS } from "@/lib/form-validation";
import { formatDate, formatSize, KIND_ICONS } from "@/lib/labels";
import {
  changeField,
  invalidCardField,
  removeAddress,
  sensitiveField,
  structuredLabels,
} from "@/lib/structured-fields";
import type { ItemDialogOutlet } from "@/pages/vault";
import {
  ageDays,
  type BlobRef,
  createdAt,
  deleteAttachment,
  ENVIRONMENTS,
  type Entry,
  type Environment,
  FILTERS,
  type Filter,
  generatePassphrase,
  generatePassword,
  type Item,
  KINDS,
  type Kind,
  reusedGroups,
  SHORT_LENGTH,
  STALE_DAYS,
  strengthBits,
  totpCode,
  WEAK_BITS,
} from "@/vault";
import { type Draft, type ItemSaveState, toDraft, useVault } from "@/vault-context";

export function ItemDialog() {
  const t = useT();
  const { id } = useParams();
  const { entries, loading, checkingConnection, hasListing } = useVault();
  const pending = loading || checkingConnection;
  const navigate = useNavigate();
  const { search, state } = useLocation();
  const { vaultScope, focusList } = useOutletContext<ItemDialogOutlet>();
  const previousFocus = useRef<HTMLElement | null>(null);
  const entry = id ? entries.find((e) => e.id === id) : undefined;
  // Keep the original entry and ETag while the form is open, including during refresh.
  const [editing, setEditing] = useState<Entry | null>(null);

  function close() {
    if (state?.fromVault === true) navigate(-1);
    else navigate({ pathname: "/personal/vault", search }, { replace: true });
  }

  const content = !id ? (
    <ItemForm
      initialProject={vaultScope.kind === "project" ? vaultScope.name : undefined}
      initialEnvironment={vaultScope.kind === "project" ? vaultScope.environment : undefined}
      onDone={close}
      onCancel={close}
    />
  ) : editing?.id === id ? (
    <ItemForm
      key={editing.id}
      entry={editing}
      onDone={(saved) => {
        setEditing(null);
        // Renamed onto another item's name: that item now holds the value.
        if (saved !== editing.id) {
          navigate({ pathname: `/personal/vault/${saved}`, search }, { replace: true, state });
        }
      }}
      onCancel={() => setEditing(null)}
    />
  ) : entry ? (
    <ItemView key={entry.id} entry={entry} onEdit={() => setEditing(entry)} onDeleted={close} />
  ) : (
    <DialogHeader className="shrink-0 pr-10">
      <DialogTitle>{pending ? t.common.loading : hasListing ? t.item.notFound : t.unlock.unavailable}</DialogTitle>
      <DialogDescription>
        {pending ? t.item.readingVault : hasListing ? t.item.maybeDeleted : t.health.inventoryUnreadable}
      </DialogDescription>
    </DialogHeader>
  );
  return (
    <Dialog open onOpenChange={(open) => !open && close()}>
      <DialogContent
        className="flex h-dvh max-w-none flex-col rounded-none pt-[calc(1rem+env(safe-area-inset-top))] pb-[calc(1rem+env(safe-area-inset-bottom))] max-sm:pr-[calc(1rem+env(safe-area-inset-right))] max-sm:pl-[calc(1rem+env(safe-area-inset-left))] sm:top-[7.5dvh] sm:h-auto sm:max-h-[85dvh] sm:translate-y-0 sm:w-[calc(100%-2rem)] sm:max-w-4xl sm:rounded-xl sm:py-4"
        showCloseButton={false}
        onOpenAutoFocus={() => {
          const active = document.activeElement;
          previousFocus.current =
            active instanceof HTMLElement && active !== document.body && !active.closest('[role="dialog"]')
              ? active
              : null;
        }}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (previousFocus.current?.isConnected) previousFocus.current.focus({ preventScroll: true });
          else focusList();
        }}
      >
        {entry?.item.reprompt || editing?.item.reprompt ? (
          <Reprompt key={`${entry?.id}:${entry?.etag}`} onCancel={close}>
            {content}
          </Reprompt>
        ) : (
          content
        )}
        <DialogClose asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={t.common.close}
            className="absolute top-[calc(0.5rem+env(safe-area-inset-top))] right-[calc(0.5rem+env(safe-area-inset-right))] pointer-coarse:size-11 sm:top-2 sm:right-2"
          >
            <X aria-hidden="true" />
          </Button>
        </DialogClose>
      </DialogContent>
    </Dialog>
  );
}

/** Kinds whose value can be generated. */
const GENERATED_KINDS: Kind[] = ["login", "token", "ssh-passphrase"];

/** Only web links are clickable: a javascript: or data: URL stays plain text. */
function isWebURL(u: string): boolean {
  return /^https?:\/\//i.test(u);
}

function ItemHeader({
  title,
  description,
  item,
}: {
  title: string;
  description: string;
  item: Pick<Item, "kind" | "environment" | "project" | "folder" | "favorite">;
}) {
  const t = useT();
  const Icon = KIND_ICONS[item.kind];
  return (
    <DialogHeader className="shrink-0 pr-10">
      <DialogTitle className="line-clamp-2 text-lg wrap-anywhere" title={title}>
        {title}
      </DialogTitle>
      <DialogDescription>{description}</DialogDescription>
      <div className="flex min-w-0 flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span className="flex items-center gap-2">
          <Icon className="size-4" aria-hidden="true" />
          {t.kinds[item.kind]}
        </span>
        {item.environment && <EnvironmentBadge environment={item.environment} size="sm" />}
        {item.project && (
          <span className="max-w-full truncate" title={item.project}>
            {item.project}
          </span>
        )}
        {item.folder && (
          <span className="max-w-full truncate" title={item.folder}>
            {item.folder}
          </span>
        )}
        {item.favorite && <Star className="size-3.5 fill-current text-amber-500" aria-label={t.common.favorite} />}
      </div>
    </DialogHeader>
  );
}

function ItemView({ entry, onEdit, onDeleted }: { entry: Entry; onEdit: () => void; onDeleted: () => void }) {
  const t = useT();
  const { entries, flags, now, remove, save, download, error, device } = useVault();
  const { item } = entry;
  const exposure = useLocation().state?.exposure === true;
  const labels = structuredLabels(item.kind, t.locale === "fr-FR");
  const classification = CLASSIFICATION_FIELDS.flatMap((field) => {
    const values = classificationValues(item, field);
    return values.length ? [{ field, values }] : [];
  });
  const active = FILTERS.filter((f) => flags[f].has(entry.id));
  const sharedWith =
    reusedGroups(entries)
      .find((g) => g.some((e) => e.id === entry.id))
      ?.filter((e) => e.id !== entry.id)
      .map((e) => e.item.name) ?? [];

  const reasons: Record<Filter, string> = {
    stale: t.item.reasons.stale(ageDays(item.updated_at, now), STALE_DAYS),
    reused: t.item.reasons.reused(sharedWith.join(", ")),
    short: t.item.reasons.short([...item.value].length, SHORT_LENGTH),
    weak: t.item.reasons.weak(Math.round(strengthBits(item.value)), WEAK_BITS),
    no2fa: t.item.reasons.no2fa,
  };

  return (
    <>
      <ItemHeader title={item.name} description={t.item.modifiedOn(formatDate(item.updated_at))} item={item} />

      <div className="-m-1 flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto overscroll-contain p-1">
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
        {item.username && <CopyRow label={t.common.username} value={item.username} />}
        {(item.value || !OPTIONAL_VALUE_KINDS.includes(item.kind)) && (
          <CopyRow label={t.valueLabels[item.kind]} value={item.value} secret />
        )}
        {item.totp && <TotpRow spec={item.totp} />}

        {(classification.length > 0 || item.environment) && (
          <section className="flex flex-col gap-2">
            <h3 className="text-sm font-medium">{t.item.classification}</h3>
            <dl className="grid gap-2 sm:grid-cols-2">
              {classification.map(({ field, values }) => (
                <div key={field} className="min-w-0">
                  <dt className="text-xs text-muted-foreground">{t.classification[field]}</dt>
                  <dd className="flex flex-wrap gap-1 pt-1">
                    {values.map((value) => (
                      <Badge key={value} variant="secondary" className="max-w-full">
                        <span className="min-w-0 wrap-anywhere whitespace-normal">{value}</span>
                      </Badge>
                    ))}
                  </dd>
                </div>
              ))}
              {item.environment && (
                <div>
                  <dt className="text-xs text-muted-foreground">{t.common.environment}</dt>
                  <dd className="pt-1">
                    <EnvironmentBadge environment={item.environment} />
                  </dd>
                </div>
              )}
            </dl>
          </section>
        )}

        {item.urls && item.urls.length > 0 && (
          <section className="flex flex-col gap-2">
            <Label>{item.urls.length > 1 ? t.item.addresses : t.item.address}</Label>
            <ul className="flex flex-col gap-1 text-sm">
              {item.urls.map((u) => (
                <li key={u} className="break-all">
                  {isWebURL(u) ? (
                    <a
                      href={u}
                      target="_blank"
                      rel="noreferrer noopener"
                      className="inline-flex max-w-full items-center gap-1 underline"
                    >
                      <span className="min-w-0 wrap-anywhere">{u}</span>
                      <ExternalLink className="size-3.5 shrink-0" />
                    </a>
                  ) : (
                    u
                  )}
                </li>
              ))}
            </ul>
          </section>
        )}

        {item.fields?.map((f) => (
          <CopyRow
            key={f.name}
            label={labels.get(f.name) ?? f.name}
            value={f.value}
            secret={f.hidden || sensitiveField(item.kind, f.name)}
          />
        ))}

        {item.ssh_key && (
          <>
            <CopyRow label={t.item.sshPublicKey} value={item.ssh_key.public} />
            {item.ssh_key.fingerprint && <CopyRow label={t.item.fingerprint} value={item.ssh_key.fingerprint} />}
            <CopyRow label={t.item.sshPrivateKey} value={item.ssh_key.private} secret />
          </>
        )}

        {(active.length > 0 || exposure) && (
          <section className="flex flex-col gap-2">
            <Label>{t.common.status}</Label>
            {exposure && <p>{t.dashboard.breaches}</p>}
            <p className="text-sm text-muted-foreground">
              {t.locale === "fr-FR"
                ? "Modifiez d’abord le mot de passe sur le site. Enregistrer ici met à jour uniquement votre coffre."
                : "Change the password on the site first. Saving here only updates your vault."}
            </p>
            <Button className="self-start" variant="outline" size="sm" disabled={device.offline} onClick={onEdit}>
              {t.item.edit}
            </Button>
            <ul className="flex flex-col gap-2">
              {active.map((f) => (
                <li key={f} className="flex items-start gap-2 text-sm">
                  <Badge variant={f === "reused" ? "destructive-light" : "warning-light"} size="sm" className="mt-0.5">
                    {t.filters[f]}
                  </Badge>
                  <span className="min-w-0 wrap-anywhere text-muted-foreground">{reasons[f]}</span>
                </li>
              ))}
            </ul>
          </section>
        )}

        {item.note && (
          <section className="flex flex-col gap-2">
            <Label>{t.common.note}</Label>
            <p className="text-sm wrap-anywhere whitespace-pre-wrap">{item.note}</p>
          </section>
        )}

        {item.attachments && item.attachments.length > 0 && (
          <section className="flex flex-col gap-2">
            <Label>{t.common.attachments}</Label>
            <ul className="flex flex-col gap-1">
              {item.attachments.map((a) => (
                <li key={a.id} className="flex items-center gap-2 text-sm">
                  <Paperclip className="size-4 shrink-0 text-muted-foreground" />
                  <span className="min-w-0 flex-1 truncate">{a.name}</span>
                  <span className="text-xs text-muted-foreground tabular-nums">{formatSize(a.size)}</span>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    disabled={device.offline}
                    onClick={() => download(a)}
                    aria-label={t.item.download(a.name)}
                  >
                    <Download />
                  </Button>
                </li>
              ))}
            </ul>
          </section>
        )}

        {item.history && item.history.length > 0 && (
          <section className="flex flex-col gap-2">
            <Label>{t.item.previousValues}</Label>
            <ul className="flex flex-col gap-1">
              {item.history.map((h) => (
                <li key={`${h.changed_at}-${h.value}`} className="flex items-center gap-2 text-sm">
                  <span className="flex-1 text-muted-foreground">{t.item.replacedOn(formatDate(h.changed_at))}</span>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={() => copySecret(h.value)}
                    aria-label={t.item.copyThisValue}
                  >
                    <Copy />
                  </Button>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={device.offline}
                    onClick={() => save(entry.id, { ...toDraft(item), value: h.value })}
                  >
                    <RotateCcw />
                    {t.item.restore}
                  </Button>
                </li>
              ))}
            </ul>
          </section>
        )}

        <Separator />
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
          <dt className="text-muted-foreground">{t.common.type}</dt>
          <dd>{t.kinds[item.kind]}</dd>
          <dt className="text-muted-foreground">{t.item.created}</dt>
          <dd>{formatDate(createdAt(item))}</dd>
          <dt className="text-muted-foreground">{t.item.modified}</dt>
          <dd>{formatDate(item.updated_at)}</dd>
        </dl>
      </div>

      <DialogFooter className="shrink-0 flex-row justify-between rounded-none sm:justify-between sm:rounded-b-xl">
        <AlertDialog>
          <AlertDialogTrigger asChild>
            <Button variant="destructive" size="sm" disabled={device.offline}>
              <Trash />
              {t.common.delete}
            </Button>
          </AlertDialogTrigger>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle className="wrap-anywhere">{t.item.deleteTitle(item.name)}</AlertDialogTitle>
              <AlertDialogDescription>{t.item.deleteText}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{t.common.cancel}</AlertDialogCancel>
              <AlertDialogAction
                variant="destructive"
                onClick={async () => {
                  if (await remove(entry.id)) onDeleted();
                }}
              >
                {t.common.delete}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
        <Button size="sm" disabled={device.offline} onClick={onEdit}>
          <Pencil />
          {t.item.edit}
        </Button>
      </DialogFooter>
    </>
  );
}

/** A labelled value with a copy button. A secret is masked until shown, and cleared from the clipboard later. */
function CopyRow({ label, value, secret = false }: { label: string; value: string; secret?: boolean }) {
  const t = useT();
  const [shown, setShown] = useState(!secret);
  const [copied, setCopied] = useState(false);

  async function copy() {
    if (secret) await copySecret(value);
    else await copyText(value);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  return (
    <section className="flex flex-col gap-2">
      <Label className="wrap-anywhere">{label}</Label>
      <div className="flex items-start gap-1 rounded-lg border bg-muted/40 p-1 pl-3">
        <code className="min-h-7 min-w-0 flex-1 py-1 font-mono text-sm wrap-anywhere whitespace-pre-wrap">
          {shown ? value : "••••••••••••••••"}
        </code>
        {secret && (
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={() => setShown(!shown)}
            aria-label={shown ? t.item.hide(label) : t.item.show(label)}
          >
            {shown ? <EyeOff /> : <Eye />}
          </Button>
        )}
        <Button variant="ghost" size="icon-sm" onClick={copy} aria-label={t.item.copy(label)}>
          {copied ? <Check /> : <Copy />}
        </Button>
      </div>
      {copied && <p className="text-xs text-muted-foreground">{t.item.copied}</p>}
    </section>
  );
}

/** The current TOTP code and the seconds it has left, refreshed every second. */
function TotpRow({ spec }: { spec: string }) {
  const t = useT();
  const [state, setState] = useState<{ code: string; remaining: number } | null>(null);
  const [invalid, setInvalid] = useState(false);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    let live = true;
    const tick = () =>
      totpCode(spec)
        .then((c) => live && setState(c))
        .catch(() => live && setInvalid(true));
    tick();
    const timer = setInterval(tick, 1000);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [spec]);

  if (invalid) {
    return (
      <section className="flex flex-col gap-2">
        <Label>{t.common.twoFactor}</Label>
        <p className="text-sm text-destructive">{t.item.totpInvalid}</p>
      </section>
    );
  }
  return (
    <section className="flex flex-col gap-2">
      <Label>{t.common.twoFactorCode}</Label>
      <div className="flex items-center gap-2 rounded-lg border bg-muted/40 p-1 pl-3">
        <code className="flex-1 font-mono text-lg tracking-[0.3em]">{state?.code ?? "······"}</code>
        <span className="text-xs text-muted-foreground tabular-nums">{state ? `${state.remaining} s` : ""}</span>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t.item.copyCode}
          onClick={async () => {
            if (!state) return;
            await copySecret(state.code);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
          }}
        >
          {copied ? <Check /> : <Copy />}
        </Button>
      </div>
    </section>
  );
}

function ItemForm({
  entry,
  initialProject = "",
  initialEnvironment,
  onDone,
  onCancel,
}: {
  entry?: Entry;
  initialProject?: string;
  initialEnvironment?: Environment;
  onDone: (id: string) => void;
  onCancel: () => void;
}) {
  const t = useT();
  const {
    entries,
    projects: projectEntries,
    save,
    createProject,
    attach,
    error,
    device,
    checkingConnection,
  } = useVault();
  const [initialDraft] = useState<Draft>(() => ({
    ...toDraft(entry?.item),
    project: entry?.item.project ?? initialProject,
    environment: entry ? entry.item.environment : initialEnvironment,
  }));
  const [draft, setDraft] = useState(initialDraft);
  const saveState = useRef<ItemSaveState | null>(null);
  const [shown, setShown] = useState(false);
  const [busy, setBusy] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [saveUnconfirmed, setSaveUnconfirmed] = useState(false);
  const [showFieldErrors, setShowFieldErrors] = useState(false);
  const [confirmCancel, setConfirmCancel] = useState(false);
  const confirmationFocus = useRef<HTMLElement | null>(null);
  const uploaded = useRef(new Set<string>());
  const operation = useRef<"save" | "upload" | null>(null);
  const mounted = useRef(true);
  const saved = useRef(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const dirty =
    uploading || saveUnconfirmed || (draft !== initialDraft && JSON.stringify(draft) !== JSON.stringify(initialDraft));
  const blocker = useBlocker(
    ({ nextLocation, historyAction }) =>
      !saved.current &&
      (dirty || operation.current !== null) &&
      !(historyAction === "REPLACE" && nextLocation.pathname === "/personal/unlock"),
  );
  const name = draft.name.trim();
  const clash = entries.find((e) => e.item.name === name && e.id !== entry?.id);
  const crossProjectClash = Boolean(
    clash && classificationKey(clash.item.project ?? "") !== classificationKey(draft.project),
  );
  const folders = [...new Set(entries.map((e) => e.item.folder).filter(Boolean))] as string[];
  const projectOptions = useMemo(
    () =>
      new Map(
        groupVaultProjects(entries, projectEntries).projects.map(({ name }) => [
          `project:${classificationKey(name)}`,
          name,
        ]),
      ),
    [entries, projectEntries],
  );
  const projectKey = classificationKey(draft.project);
  const selectedProject = projectKey ? `project:${projectKey}` : "none";
  const set = (patch: Partial<Draft>) => {
    if (operation.current !== "save" && !saveState.current?.pending) setDraft((d) => ({ ...d, ...patch }));
  };
  const fields = {
    name: draft.name,
    kind: draft.kind,
    value: draft.value,
    urls: ["login", "card", "identity"].includes(draft.kind) ? draft.urls : [],
  };
  const structured = structuredLabels(draft.kind, t.locale === "fr-FR");
  const invalidCard = draft.kind === "card" ? invalidCardField(draft.fields) : undefined;
  const validation = showFieldErrors ? itemFormSchema.safeParse(fields) : undefined;
  const fieldErrors = validation && !validation.success ? z.treeifyError(validation.error).properties : undefined;
  const nameError =
    fieldErrors?.name?.errors[0] ?? (crossProjectClash || clash?.item.reprompt ? t.item.nameTaken : undefined);
  const valueError = fieldErrors?.value?.errors[0];
  const valueRequired = !OPTIONAL_VALUE_KINDS.includes(draft.kind);

  useEffect(() => {
    if (!dirty && !busy) return;
    // Full-page history entries are handled by the browser, outside the router.
    function confirmUnload(event: BeforeUnloadEvent) {
      if (saved.current) return;
      event.preventDefault();
      event.returnValue = true;
    }
    window.addEventListener("beforeunload", confirmUnload);
    return () => window.removeEventListener("beforeunload", confirmUnload);
  }, [dirty, busy]);

  useEffect(() => {
    mounted.current = true;
    const files = uploaded.current;
    return () => {
      mounted.current = false;
      // The write may have reached the server even after the form has closed.
      if (operation.current !== "save" && !saved.current && !saveState.current?.pending) {
        for (const id of files) deleteAttachment(id).catch(() => {});
      }
    };
  }, []);

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (operation.current || saved.current) return;
    let submitted = draft;
    if (!saveState.current?.pending) {
      const result = validation ?? itemFormSchema.safeParse(fields);
      if (!result.success || crossProjectClash || invalidCard || clash?.item.reprompt) {
        setShowFieldErrors(true);
        focusFirstInvalidField(e.currentTarget);
        return;
      }
      submitted = { ...draft, name: result.data.name };
    }
    saveState.current ??= {
      entries: entry ? [entry, ...entries.filter((e) => e.id !== entry.id)] : entries,
    };
    const state = saveState.current;
    setShowFieldErrors(false);
    operation.current = "save";
    setBusy(true);
    const id = await save(entry?.id ?? null, submitted, state);
    operation.current = null;
    saved.current = id !== null;
    if (!mounted.current) {
      if (!saved.current && !state.pending) {
        for (const id of uploaded.current) deleteAttachment(id).catch(() => {});
      }
      return;
    }
    setBusy(false);
    setSaveUnconfirmed(Boolean(state.pending));
    if (id) onDone(id);
  }

  async function addFiles(files: FileList | null) {
    if (operation.current || saveState.current?.pending) return;
    operation.current = "upload";
    setUploading(true);
    for (const file of files ?? []) {
      const ref = await attach(file);
      if (!ref) break;
      if (!fileInput.current) {
        deleteAttachment(ref.id).catch(() => {});
        break;
      }
      uploaded.current.add(ref.id);
      setDraft((d) => ({ ...d, attachments: [...d.attachments, ref] }));
    }
    operation.current = null;
    if (!mounted.current) return;
    setUploading(false);
    if (fileInput.current) fileInput.current.value = "";
  }

  function removeAttachment(ref: BlobRef) {
    if (operation.current === "save" || saveState.current?.pending) return;
    set({ attachments: draft.attachments.filter((a) => a.id !== ref.id) });
    if (uploaded.current.delete(ref.id)) deleteAttachment(ref.id).catch(() => {});
  }

  return (
    <form noValidate onSubmit={submit} className="flex min-h-0 min-w-0 flex-1 flex-col gap-4">
      <ItemHeader title={entry ? t.item.editTitle : t.common.newItem} description={t.item.formText} item={draft} />
      {device.offline && (
        <p role="status" className={checkingConnection ? "sr-only" : "text-sm"}>
          {checkingConnection ? t.common.loading : t.offline.disconnected}
        </p>
      )}
      <fieldset
        className="-m-1 min-h-0 min-w-0 flex-1 overflow-y-auto overscroll-contain scroll-py-1 p-1"
        disabled={device.offline || busy || saveUnconfirmed}
      >
        <div className="grid gap-5 sm:grid-cols-2 sm:gap-6">
          <section className="flex min-w-0 flex-col gap-4" aria-label={t.item.content}>
            <h3 className="text-sm font-semibold">{t.item.content}</h3>
            <div className="flex flex-col gap-2">
              <Label htmlFor="item-name" isRequired>
                {t.common.name}
              </Label>
              <Input
                id="item-name"
                aria-required="true"
                aria-invalid={!!nameError}
                aria-describedby={nameError ? "item-name-error" : undefined}
                value={draft.name}
                onChange={(e) => set({ name: e.target.value })}
              />
              <FieldError id="item-name" error={nameError} />
              {clash && !crossProjectClash && (
                <p className="text-xs wrap-anywhere text-muted-foreground">{t.item.willReplace(name)}</p>
              )}
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="item-kind">{t.common.type}</Label>
              <Select value={draft.kind} onValueChange={(v) => set({ kind: v as Kind })}>
                <SelectTrigger id="item-kind" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {KINDS.map((k) => (
                    <SelectItem key={k} value={k}>
                      {t.kinds[k]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            {structured.size > 0 && (
              <div className="grid gap-3 sm:grid-cols-2">
                {[...structured].map(([key, label]) => {
                  const field = draft.fields.find((f) => f.name === key);
                  const invalid = showFieldErrors && invalidCard === key;
                  return (
                    <div key={key} className="grid gap-1">
                      <Label htmlFor={`structured-${key}`} isRequired={key === "number"}>
                        {label}
                      </Label>
                      <Input
                        id={`structured-${key}`}
                        type={field?.hidden || sensitiveField(draft.kind, key) ? "password" : "text"}
                        autoComplete="off"
                        spellCheck={false}
                        aria-invalid={invalid}
                        value={field?.value ?? ""}
                        onChange={(e) => set({ fields: changeField(draft.fields, draft.kind, key, e.target.value) })}
                      />
                      {invalid && (
                        <p role="alert" className="text-sm text-destructive">
                          {t.locale === "fr-FR"
                            ? "Vérifiez ce champ. Indiquez le mois et l’année ensemble."
                            : "Check this field. Enter month and year together."}
                        </p>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
            {draft.kind === "login" && (
              <div className="flex flex-col gap-2">
                <Label htmlFor="item-username">{t.common.username}</Label>
                <Input
                  id="item-username"
                  autoComplete="off"
                  spellCheck={false}
                  value={draft.username}
                  onChange={(e) => set({ username: e.target.value })}
                />
                <UsernameGenerator onAccept={(username) => set({ username })} />
                <AliasGenerator onAccept={(username) => set({ username })} />
                <Label>
                  <Checkbox
                    checked={draft.fields.some((f) => f.name === "keyfold:alternate-factor" && f.value === "yes")}
                    onCheckedChange={(checked) =>
                      set({
                        fields: changeField(
                          draft.fields,
                          draft.kind,
                          "keyfold:alternate-factor",
                          checked === true ? "yes" : "",
                        ),
                      })
                    }
                  />
                  {t.locale === "fr-FR"
                    ? "Un autre second facteur est configuré sur ce site"
                    : "I use another second factor on this site"}
                </Label>
              </div>
            )}

            <div className="flex flex-col gap-2">
              <Label htmlFor="item-value" isRequired={valueRequired}>
                {t.valueLabels[draft.kind]}
              </Label>
              {draft.kind === "note" ? (
                <Textarea
                  id="item-value"
                  aria-required={valueRequired}
                  aria-invalid={!!valueError}
                  aria-describedby={valueError ? "item-value-error" : undefined}
                  value={draft.value}
                  onChange={(e) => set({ value: e.target.value })}
                  rows={5}
                />
              ) : (
                <div className="flex gap-1">
                  <div className="relative min-w-0 flex-1">
                    <Input
                      id="item-value"
                      type={shown ? "text" : "password"}
                      autoComplete="off"
                      spellCheck={false}
                      aria-required={valueRequired}
                      aria-invalid={!!valueError}
                      aria-describedby={valueError ? "item-value-error" : undefined}
                      value={draft.value}
                      onChange={(e) => set({ value: e.target.value })}
                      className="pr-9 font-mono"
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-xs"
                      onClick={() => setShown(!shown)}
                      aria-label={shown ? t.item.hideValue : t.item.showValue}
                      className="absolute top-1/2 right-1.5 -translate-y-1/2"
                    >
                      {shown ? <EyeOff /> : <Eye />}
                    </Button>
                  </div>
                  {GENERATED_KINDS.includes(draft.kind) && (
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button type="button" variant="outline" size="icon" aria-label={t.item.generate}>
                          <WandSparkles />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent
                        align="end"
                        collisionPadding={8}
                        className="w-max max-w-(--radix-dropdown-menu-content-available-width)"
                      >
                        <DropdownMenuItem
                          onSelect={() => {
                            set({ value: generatePassword(24) });
                            setShown(true);
                          }}
                        >
                          {t.item.generatePassword}
                        </DropdownMenuItem>
                        <DropdownMenuItem
                          onSelect={() => {
                            set({ value: generatePassphrase(6) });
                            setShown(true);
                          }}
                        >
                          {t.item.generatePassphrase}
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  )}
                </div>
              )}
              <FieldError id="item-value" error={valueError} />
              {(draft.kind === "login" || draft.kind === "ssh-passphrase") && draft.value && (
                <p className="text-xs text-muted-foreground">
                  {t.item.strength(
                    [...draft.value].length,
                    Math.round(strengthBits(draft.value)),
                    strengthBits(draft.value) < WEAK_BITS ? WEAK_BITS : null,
                  )}
                </p>
              )}
            </div>

            {["login", "card", "identity"].includes(draft.kind) && (
              <div className="flex flex-col gap-2">
                <Label>{t.item.addresses}</Label>
                {draft.urls.map((u, i) => {
                  const id = `item-url-${i}`;
                  const urlError = fieldErrors?.urls?.items?.[i]?.errors[0];
                  return (
                    // biome-ignore lint/suspicious/noArrayIndexKey: rows have no identity but their position
                    <div key={i} className="flex flex-col gap-1">
                      <div className="flex gap-1">
                        <Input
                          id={id}
                          type="url"
                          aria-label={t.item.addressNumber(i + 1)}
                          aria-invalid={!!urlError}
                          aria-describedby={urlError ? `${id}-error` : undefined}
                          placeholder="https://"
                          value={u}
                          onChange={(e) => set({ urls: draft.urls.map((x, j) => (j === i ? e.target.value : x)) })}
                        />
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          aria-label={t.item.removeAddress(i + 1)}
                          onClick={() => set(removeAddress(draft.urls, draft.fields, i))}
                        >
                          <X />
                        </Button>
                      </div>
                      <FieldError id={id} error={urlError} />
                    </div>
                  );
                })}
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="self-start"
                  onClick={() => set({ urls: [...draft.urls, ""] })}
                >
                  <Plus />
                  {t.item.addAddress}
                </Button>
              </div>
            )}
            {draft.kind === "login" && (
              <div className="flex flex-col gap-2">
                <Label htmlFor="item-totp">{t.item.totpField}</Label>
                <Input
                  id="item-totp"
                  autoComplete="off"
                  spellCheck={false}
                  placeholder={t.item.totpPlaceholder}
                  value={draft.totp}
                  onChange={(e) => set({ totp: e.target.value })}
                  className="font-mono"
                />
              </div>
            )}
          </section>
          <section className="flex min-w-0 flex-col gap-4 sm:border-l sm:pl-6" aria-label={t.item.organization}>
            <h3 className="text-sm font-semibold">{t.item.organization}</h3>
            <div className="grid gap-4 lg:grid-cols-2">
              <div className="flex min-w-0 flex-col gap-2">
                <Label htmlFor="item-project">{t.classification.project}</Label>
                <div className="flex min-w-0 items-center gap-2">
                  <Select
                    value={selectedProject}
                    onValueChange={(value) => set({ project: projectOptions.get(value) ?? "" })}
                  >
                    <SelectTrigger
                      id="item-project"
                      className="min-w-0 flex-1 pointer-coarse:min-h-11 *:data-[slot=select-value]:min-w-0"
                    >
                      <SelectValue>
                        <span className="truncate">
                          {projectOptions.get(selectedProject) ?? (draft.project.trim() || t.common.noProject)}
                        </span>
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent position="popper" align="start" className="w-(--radix-select-trigger-width)">
                      <SelectItem value="none" className="pointer-coarse:min-h-11">
                        {t.common.noProject}
                      </SelectItem>
                      {[...projectOptions].map(([value, name]) => (
                        <SelectItem key={value} value={value} className="wrap-anywhere pointer-coarse:min-h-11">
                          {name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <ProjectDialog
                    trigger={
                      <Button
                        type="button"
                        variant="outline"
                        size="icon"
                        aria-label={t.common.createProject}
                        title={t.common.createProject}
                        className="shrink-0 pointer-coarse:size-11"
                      >
                        <Plus aria-hidden="true" />
                      </Button>
                    }
                    onCreate={async (project) => {
                      await createProject(project);
                      set({ project: project.name });
                    }}
                  />
                </div>
              </div>
              <div className="flex min-w-0 flex-col gap-2">
                <Label htmlFor="item-environment">{t.common.environment}</Label>
                <Select
                  value={draft.environment ?? "none"}
                  onValueChange={(value) =>
                    set({ environment: ENVIRONMENTS.find((environment) => environment === value) })
                  }
                >
                  <SelectTrigger id="item-environment" className="w-full min-w-0 pointer-coarse:min-h-11">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent position="popper" align="start">
                    <SelectItem value="none" className="pointer-coarse:min-h-11">
                      {t.common.noEnvironment}
                    </SelectItem>
                    {ENVIRONMENTS.map((environment) => (
                      <SelectItem key={environment} value={environment} className="pointer-coarse:min-h-11">
                        {t.environments[environment]}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            {draft.kind !== "note" && (
              <div className="flex flex-col gap-2">
                <Label htmlFor="item-note">{t.common.note}</Label>
                <Textarea id="item-note" value={draft.note} onChange={(e) => set({ note: e.target.value })} rows={3} />
              </div>
            )}

            <Label>
              <Checkbox checked={!!draft.archived} onCheckedChange={(v) => set({ archived: v === true })} />
              {t.vault.archived}
            </Label>
            <RepromptSetting checked={!!draft.reprompt} onChange={(reprompt) => set({ reprompt })} />
            <div className="flex flex-col gap-2">
              <Label>{t.item.customFields}</Label>
              {draft.fields.map((f, i) =>
                (structured.has(f.name) && draft.fields.findIndex((v) => v.name === f.name) === i) ||
                (draft.kind === "login" && f.name === "keyfold:alternate-factor") ? null : (
                  // biome-ignore lint/suspicious/noArrayIndexKey: rows have no identity but their position
                  <div key={i} className="flex items-center gap-1">
                    <Input
                      aria-label={t.item.fieldName(i + 1)}
                      placeholder={t.common.name}
                      value={f.name}
                      onChange={(e) =>
                        set({ fields: draft.fields.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)) })
                      }
                      className="w-1/3"
                    />
                    <Input
                      aria-label={t.item.fieldValue(i + 1)}
                      placeholder={t.item.value}
                      type={f.hidden ? "password" : "text"}
                      autoComplete="off"
                      value={f.value}
                      onChange={(e) =>
                        set({ fields: draft.fields.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)) })
                      }
                      className="flex-1 font-mono"
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      aria-pressed={Boolean(f.hidden)}
                      aria-label={f.hidden ? t.item.fieldHidden(i + 1) : t.item.hideField(i + 1)}
                      onClick={() =>
                        set({
                          fields: draft.fields.map((x, j) => (j === i ? { ...x, hidden: !x.hidden || undefined } : x)),
                        })
                      }
                    >
                      {f.hidden ? <EyeOff /> : <Eye />}
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      aria-label={t.item.removeField(i + 1)}
                      onClick={() => set({ fields: draft.fields.filter((_, j) => j !== i) })}
                    >
                      <X />
                    </Button>
                  </div>
                ),
              )}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="self-start"
                onClick={() => set({ fields: [...draft.fields, { name: "", value: "" }] })}
              >
                <Plus />
                {t.item.addField}
              </Button>
            </div>

            <div className="flex flex-col gap-2">
              <Label htmlFor="item-folder">{t.item.folder}</Label>
              <Input
                id="item-folder"
                list="item-folders"
                value={draft.folder}
                onChange={(e) => set({ folder: e.target.value })}
              />
              <datalist id="item-folders">
                {folders.map((f) => (
                  <option key={f} value={f} />
                ))}
              </datalist>
            </div>

            <div className="flex flex-col gap-2">
              <Label>{t.common.attachments}</Label>
              {draft.attachments.map((a) => (
                <div key={a.id} className="flex items-center gap-2 text-sm">
                  <Paperclip className="size-4 shrink-0 text-muted-foreground" />
                  <span className="min-w-0 flex-1 truncate">{a.name}</span>
                  <span className="text-xs text-muted-foreground tabular-nums">{formatSize(a.size)}</span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t.item.remove(a.name)}
                    onClick={() => removeAttachment(a)}
                  >
                    <X />
                  </Button>
                </div>
              ))}
              <input
                ref={fileInput}
                type="file"
                multiple
                className="hidden"
                onChange={(e) => addFiles(e.target.files)}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="self-start"
                disabled={uploading}
                onClick={() => fileInput.current?.click()}
              >
                {uploading ? <LoaderCircle className="animate-spin" /> : <Paperclip />}
                {uploading ? t.item.uploading : t.item.attach}
              </Button>
            </div>
          </section>
        </div>
      </fieldset>
      {error && (
        <p role="alert" className="shrink-0 text-sm wrap-anywhere text-destructive">
          {error}
        </p>
      )}
      {saveUnconfirmed && (
        <p role="status" className="shrink-0 text-sm text-muted-foreground">
          {t.item.unconfirmed}
        </p>
      )}
      <DialogFooter className="shrink-0 flex-row flex-wrap items-center rounded-none sm:rounded-b-xl">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-pressed={draft.favorite}
          disabled={device.offline || busy || saveUnconfirmed}
          className="pointer-coarse:min-h-11 aria-pressed:[&_svg]:fill-current aria-pressed:[&_svg]:text-amber-500"
          onClick={() => set({ favorite: !draft.favorite })}
        >
          <Star aria-hidden="true" />
          {t.common.favorite}
        </Button>
        <div className="ml-auto flex flex-wrap justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="pointer-coarse:min-h-11"
            disabled={busy || uploading}
            onClick={() => {
              if (entry && dirty) setConfirmCancel(true);
              else onCancel();
            }}
          >
            {t.common.cancel}
          </Button>
          <Button
            type="submit"
            size="sm"
            className="pointer-coarse:min-h-11"
            disabled={device.offline || busy || uploading || (!saveUnconfirmed && crossProjectClash)}
          >
            {busy && <LoaderCircle className="animate-spin" />}
            {saveUnconfirmed ? t.item.checkAndRetry : t.item.save}
          </Button>
        </div>
      </DialogFooter>
      <AlertDialog
        open={confirmCancel || blocker.state === "blocked"}
        onOpenChange={(open) => {
          if (open) return;
          setConfirmCancel(false);
          if (blocker.state === "blocked") blocker.reset();
        }}
      >
        <AlertDialogContent
          onOpenAutoFocus={() => {
            const active = document.activeElement;
            confirmationFocus.current = active instanceof HTMLElement ? active : null;
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            if (confirmationFocus.current?.isConnected) confirmationFocus.current.focus({ preventScroll: true });
          }}
        >
          <AlertDialogHeader>
            <AlertDialogTitle>{t.item.discardTitle}</AlertDialogTitle>
            <AlertDialogDescription>{t.item.discardText}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t.item.keepEditing}</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={busy || uploading}
              onClick={(event) => {
                event.preventDefault();
                if (operation.current) return;
                if (blocker.state === "blocked") blocker.proceed();
                else onCancel();
              }}
            >
              {t.item.discard}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </form>
  );
}
