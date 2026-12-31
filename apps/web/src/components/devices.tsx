import {
  createColumnHelper,
  createSortedRowModel,
  rowSortingFeature,
  sortFn_basic,
  sortFn_text,
  tableFeatures,
  useTable,
} from "@tanstack/react-table";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronDown,
  Globe,
  HelpCircle,
  Laptop,
  LoaderCircle,
  LogOut,
  Puzzle,
  RefreshCw,
  Search,
  Smartphone,
  Tablet,
  Terminal,
} from "lucide-react";
import { type FormEvent, useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router";
import { Badge } from "@/components/reui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PasswordInput } from "@/components/ui/password-input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useLang, useT } from "@/i18n";
import { currentBrowser } from "@/lib/browser-info";
import { decrypt, fromBase64, isUnlocked, LockedError, sessionsAPI, toBase64, verifyMaster } from "@/vault";
import { useVault } from "@/vault-context";

const messages = {
  fr: {
    title: "Appareils et sessions",
    hint: "Les sessions d’un même navigateur sont regroupées tant que son cookie reste actif.",
    device: "Appareil",
    search: "Rechercher un appareil",
    noMatch: "Aucun appareil ne correspond à cette recherche.",
    details: "Détails",
    missing: "Non renseignée",
    signOut: "Déconnecter",
    session: "Session",
    offline: "Reconnectez-vous au serveur pour consulter les sessions.",
    loading: "Chargement des sessions…",
    empty: "Aucune session active.",
    failed: "Impossible de lire les sessions. Vérifiez la connexion et la version du serveur.",
    refresh: "Actualiser",
    current: "Session actuelle",
    web: "Navigateur",
    onPlatform: (client: string, platform: string) => `${client} sur ${platform}`,
    api: "CLI ou API",
    unknown: "Client inconnu",
    extension: "Extension",
    since: "Connexion",
    last: "Dernière activité",
    activity: "Activité",
    end: "Expiration",
    revoke: "Déconnecter cet appareil",
    others: "Déconnecter les autres sessions",
    password: "Mot de passe principal",
    cancel: "Annuler",
    confirm: "Confirmer la déconnexion",
    warning:
      "Votre session restera ouverte. La révocation coupe l’accès au serveur sans effacer les copies chiffrées hors ligne.",
    pending: "Vérification…",
    denied: "Déconnexion non confirmée. Vérifiez le mot de passe et la connexion, puis actualisez la liste.",
    done: "Sessions déconnectées",
    count: "Sessions concernées",
  },
  en: {
    title: "Devices and sessions",
    hint: "Sessions in the same browser are grouped while its cookie stays active.",
    device: "Device",
    search: "Search devices",
    noMatch: "No devices match your search.",
    details: "Details",
    missing: "Unavailable",
    signOut: "Sign out",
    session: "Session",
    offline: "Reconnect to the server to view sessions.",
    loading: "Loading sessions…",
    empty: "No active sessions.",
    failed: "Could not load sessions. Check your connection and server version.",
    refresh: "Refresh",
    current: "Current session",
    web: "Browser",
    onPlatform: (client: string, platform: string) => `${client} on ${platform}`,
    api: "CLI or API",
    unknown: "Unknown client",
    extension: "Extension",
    since: "Signed in",
    last: "Last active",
    activity: "Activity",
    end: "Expires",
    revoke: "Sign out this device",
    others: "Sign out other sessions",
    password: "Master password",
    cancel: "Cancel",
    confirm: "Confirm sign out",
    warning:
      "Your current session stays open. Revocation ends server access but cannot erase encrypted offline copies.",
    pending: "Verifying…",
    denied: "Sign out was not confirmed. Check your password and connection, then refresh the list.",
    done: "Sessions signed out",
    count: "Affected sessions",
  },
};
type Session = {
  id: string;
  device: string;
  client: "web" | "api" | "extension" | "unknown";
  browser?: string;
  platform?: string;
  current: boolean;
  created: string | null;
  active: string;
  expires: string;
};

export function Devices() {
  const [revision, setRevision] = useState(0);
  const [done, setDone] = useState<number | null>(null);
  return <SessionList key={revision} done={done} setDone={setDone} refresh={() => setRevision((n) => n + 1)} />;
}

function SessionList({
  done,
  setDone,
  refresh,
}: {
  done: number | null;
  setDone: (n: number | null) => void;
  refresh: () => void;
}) {
  const { device, loading, checkingConnection } = useVault();
  const { lang } = useLang();
  const m = messages[lang];
  const navigate = useNavigate();
  const [sessions, setSessions] = useState<Session[] | null>(null);

  const [target, setTarget] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<"failed" | "denied" | null>(null);

  const offline = device.offline;
  useEffect(() => {
    let active = true;
    setSessions(null);
    setTarget("");
    setError(null);
    if (offline || loading) return;
    sessionsAPI<Session[]>("")
      .then((rows) => {
        if (active) setSessions(rows);
      })
      .catch((err) => {
        if (!active) return;
        if (err instanceof LockedError) navigate("/personal/unlock", { replace: true });
        else setError("failed");
      });
    return () => {
      active = false;
    };
  }, [offline, loading, navigate]);
  const select = (value: string) => {
    setTarget(value);
    setDone(null);
    setError(null);
  };
  async function revoke(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy || offline || !target) return;
    const form = e.currentTarget;
    const password = String(new FormData(form).get("password") ?? "");
    form.reset();
    setBusy(true);
    setError(null);
    try {
      const identity = await verifyMaster(password);
      const { id, ciphertext } = await sessionsAPI<{ id: string; ciphertext: string }>("/challenge", {
        device: target,
      });
      const answer = toBase64(await decrypt(fromBase64(ciphertext), identity));
      if (!isUnlocked()) return;
      const result = await sessionsAPI<{ revoked: number }>("/revoke", { device: target, id, answer });
      setDone(result.revoked);
      refresh();
    } catch (err) {
      if (err instanceof LockedError) navigate("/personal/unlock", { replace: true });
      else setError("denied");
    } finally {
      setBusy(false);
    }
  }
  if (offline && !checkingConnection) return <p role="status">{m.offline}</p>;
  return (
    <>
      {done !== null && (
        <p role="status">
          {m.done} ({done})
        </p>
      )}
      {error === "failed" && (
        <p role="alert" className="text-destructive">
          {m.failed}
        </p>
      )}
      <DeviceTable
        sessions={sessions}
        loading={!sessions && !error}
        onSelect={select}
        onRefresh={() => {
          setDone(null);
          refresh();
        }}
      />
      <Dialog
        open={Boolean(target)}
        onOpenChange={(open) => {
          if (!open && !busy) select("");
        }}
      >
        <DialogContent showCloseButton={!busy} className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="pr-6 leading-snug">
              {target === "others" ? m.others : `${m.revoke} · ${target.slice(0, 8)}`}
            </DialogTitle>
            <DialogDescription>{m.warning}</DialogDescription>
          </DialogHeader>
          <form className="grid gap-3" onSubmit={revoke} aria-busy={busy}>
            <p className="font-medium">
              {m.count} (
              {sessions?.filter((row) => !row.current && (target === "others" || row.device === target)).length})
            </p>
            <Label htmlFor="device-confirm">{m.password}</Label>
            <PasswordInput
              id="device-confirm"
              name="password"
              autoComplete="current-password"
              label={m.password}
              required
              disabled={busy}
            />
            {error === "denied" && (
              <p role="alert" className="text-destructive">
                {m.denied}
              </p>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" disabled={busy} onClick={() => select("")}>
                {m.cancel}
              </Button>
              <Button type="submit" variant="destructive" disabled={busy}>
                {busy ? m.pending : m.confirm}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  );
}

type DeviceGroup = { label: string; main: Session; others: Session[] };

function withLocalBrowser(session: Session): Session {
  if (!session.current || (session.client !== "web" && session.client !== "unknown")) return session;
  const local = currentBrowser();
  return {
    ...session,
    client: "web",
    browser: local.browser ?? session.browser,
    platform: local.platform ?? session.platform,
  };
}

const features = tableFeatures({
  rowSortingFeature,
  sortedRowModel: createSortedRowModel(),
  sortFns: { basic: sortFn_basic, text: sortFn_text },
});
const column = createColumnHelper<typeof features, DeviceGroup>();
const icons = { web: Globe, api: Terminal, unknown: HelpCircle, extension: Puzzle };
function deviceIcon({ client, platform }: Session) {
  if (client !== "web" || !platform) return icons[client] ?? HelpCircle;
  if (platform === "iPadOS") return Tablet;
  if (platform === "iOS" || platform === "Android") return Smartphone;
  return Laptop;
}

function deviceLabel({ client, browser, platform }: Session, m: (typeof messages)[keyof typeof messages]) {
  let name = m[client] ?? m.unknown;
  if (browser) {
    name = client === "web" || client === "unknown" ? browser : `${name} · ${browser}`;
  }
  return platform ? m.onPlatform(name, platform) : name;
}

const dateColumns = [
  ["created", "since"],
  ["active", "last"],
  ["expires", "end"],
] as const;

export function DeviceTable({
  sessions,
  loading,
  onSelect,
  onRefresh,
}: {
  sessions: Session[] | null;
  loading: boolean;
  onSelect: (device: string) => void;
  onRefresh: () => void;
}) {
  const { lang } = useLang();
  const t = useT();
  const m = messages[lang];
  const [query, setQuery] = useState("");
  const data = useMemo(() => {
    const groups = new Map<string, DeviceGroup>();
    for (const session of sessions ?? []) {
      const row = withLocalBrowser(session);
      const group = groups.get(row.device);
      if (!group) {
        groups.set(row.device, { label: deviceLabel(row, m), main: row, others: [] });
      } else if (row.current || (!group.main.current && Date.parse(row.active) > Date.parse(group.main.active))) {
        group.others.push(group.main);
        group.main = row;
        group.label = deviceLabel(row, m);
      } else {
        group.others.push(row);
      }
    }
    const term = query.trim().toLocaleLowerCase(lang);
    return [...groups.values()].filter(({ label, main }) =>
      `${label} ${main.device.slice(0, 8)}`.toLocaleLowerCase(lang).includes(term),
    );
  }, [sessions, query, m, lang]);
  const columns = useMemo(
    () =>
      column.columns([
        column.accessor("label", { header: m.device, sortFn: "text" }),
        ...dateColumns.map(([key, label]) =>
          column.accessor(({ main }) => (main[key] ? Date.parse(main[key]) : undefined), {
            id: key,
            header: m[label],
            sortFn: "basic",
            sortDescFirst: true,
            sortUndefined: "last",
          }),
        ),
      ]),
    [m],
  );
  const table = useTable({
    features,
    columns,
    data,
    getRowId: ({ main }) => main.device,
    initialState: { sorting: [{ id: "active", desc: true }] },
  });

  return (
    <div className="@container min-w-0">
      <p className="mb-4 text-sm text-muted-foreground">{m.hint}</p>
      <Card className="gap-0 py-0">
        <div className="flex items-center justify-between gap-2 p-3 @md:p-4">
          {(loading || !!sessions?.length) && (
            <div className="relative min-w-0 max-w-xs flex-1">
              <Search
                aria-hidden="true"
                className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground"
              />
              <Input
                type="search"
                disabled={loading}
                className="h-10 pl-9 @md:h-9"
                placeholder={t.shell.search}
                aria-label={m.search}
                value={query}
                onChange={(event) => setQuery(event.target.value)}
              />
            </div>
          )}
          <Button
            type="button"
            variant="outline"
            disabled={loading}
            onClick={onRefresh}
            title={m.refresh}
            className="ml-auto h-10 @md:h-9"
          >
            <RefreshCw aria-hidden="true" />
            <span className="sr-only @md:not-sr-only">{m.refresh}</span>
          </Button>
        </div>
        {(loading || sessions) && (
          <Table aria-label={m.title} className="border-t">
            <TableHeader>
              <TableRow className="bg-muted/40 hover:bg-muted/40">
                {table.getFlatHeaders().map(({ id, column }) => {
                  const sorted = column.getIsSorted();
                  const Icon = sorted === "asc" ? ArrowUp : sorted === "desc" ? ArrowDown : ArrowUpDown;
                  const label = String(column.columnDef.header);
                  return (
                    <TableHead
                      key={id}
                      scope="col"
                      aria-sort={sorted === "asc" ? "ascending" : sorted === "desc" ? "descending" : undefined}
                      className={
                        id === "label"
                          ? "pl-3 @md:pl-4"
                          : id === "active"
                            ? "w-1/3 @2xl:w-1/5"
                            : "hidden w-[17%] @2xl:table-cell"
                      }
                    >
                      <button
                        type="button"
                        disabled={loading}
                        onClick={column.getToggleSortingHandler()}
                        aria-label={t.vault.sortBy(label)}
                        className="flex h-10 cursor-pointer items-center gap-1 rounded text-xs font-medium hover:text-primary focus-visible:ring-2"
                      >
                        {id === "active" ? (
                          <>
                            <span className="@md:hidden">{m.activity}</span>
                            <span className="hidden @md:inline">{label}</span>
                          </>
                        ) : (
                          label
                        )}
                        <Icon aria-hidden="true" className="size-3.5 text-muted-foreground" />
                      </button>
                    </TableHead>
                  );
                })}
                <TableHead scope="col" className="w-12 @md:w-16 @2xl:w-32 @4xl:w-40">
                  <span className="sr-only">{t.vault.actions}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {table.getRowModel().rows.map(({ id, original }) => (
                <DeviceRow key={id} group={original} onSelect={onSelect} />
              ))}
              {data.length === 0 && (
                <TableRow>
                  <TableCell colSpan={5} className="py-8 text-center whitespace-normal text-muted-foreground">
                    {loading ? (
                      <span role="status" className="inline-flex items-center gap-2">
                        <LoaderCircle aria-hidden="true" className="size-4 motion-safe:animate-spin" />
                        {m.loading}
                      </span>
                    ) : sessions?.length ? (
                      m.noMatch
                    ) : (
                      m.empty
                    )}
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
        )}
        {sessions?.some((row) => !row.current) && (
          <div className="flex justify-end border-t p-3 @md:p-4">
            <Button
              type="button"
              variant="destructive"
              className="h-10 w-full @md:h-9 @md:w-auto"
              onClick={() => onSelect("others")}
            >
              {m.others}
            </Button>
          </div>
        )}
      </Card>
    </div>
  );
}

function DeviceRow({
  group: { main, others, label },
  onSelect,
}: {
  group: DeviceGroup;
  onSelect: (device: string) => void;
}) {
  const { lang } = useLang();
  const m = messages[lang];
  const [expanded, setExpanded] = useState(false);
  const Icon = deviceIcon(main);
  const shortId = main.device.slice(0, 8);
  const action = `${m.revoke} · ${shortId}`;
  function timestamp(iso: string | null) {
    if (!iso) return <span className="text-xs text-muted-foreground">{m.missing}</span>;
    const date = new Date(iso);
    return (
      <time dateTime={iso} className="text-xs tabular-nums @md:text-sm">
        {date.toLocaleDateString(lang, { dateStyle: "medium" })}{" "}
        <span className="block text-xs text-muted-foreground">{date.toLocaleTimeString(lang)}</span>
      </time>
    );
  }
  return (
    <>
      <TableRow>
        <TableCell className="py-3 pl-3 @md:pl-4">
          <div className="flex items-start gap-3">
            <span className="hidden size-9 shrink-0 place-items-center rounded-lg bg-muted text-muted-foreground @md:grid">
              <Icon aria-hidden="true" className="size-4" />
            </span>
            <div className="grid justify-items-start gap-1">
              <span className="max-w-56 text-xs font-medium whitespace-normal @md:text-sm">{label}</span>
              <span className="font-mono text-xs text-muted-foreground">{shortId}</span>
              {main.current && (
                <Badge variant="success-light" radius="full" className="@2xl:hidden">
                  {m.current}
                </Badge>
              )}
              <button
                type="button"
                aria-expanded={expanded}
                aria-label={`${m.details} · ${label} · ${shortId}`}
                onClick={() => setExpanded(!expanded)}
                className={`flex min-h-8 cursor-pointer items-center gap-1 rounded text-xs font-medium text-chart-1 hover:underline @2xl:min-h-6 ${others.length ? "" : "@2xl:hidden"}`}
              >
                {others.length ? `${others.length + 1} sessions` : m.details}
                <ChevronDown aria-hidden="true" className={expanded ? "size-3.5 rotate-180" : "size-3.5"} />
              </button>
            </div>
          </div>
        </TableCell>
        {dateColumns.map(([key]) => (
          <TableCell key={key} className={key === "active" ? "" : "hidden @2xl:table-cell"}>
            {timestamp(main[key])}
          </TableCell>
        ))}
        <TableCell className="px-1 text-right @md:pr-4">
          {main.current ? (
            <Badge variant="success-light" radius="full" className="hidden @2xl:inline-flex">
              {m.current}
            </Badge>
          ) : (
            <Button
              variant="ghost"
              type="button"
              className="size-10 text-muted-foreground hover:bg-destructive/10 hover:text-destructive @4xl:h-8 @4xl:w-auto"
              aria-label={action}
              title={action}
              onClick={() => onSelect(main.device)}
            >
              <LogOut aria-hidden="true" />
              <span className="hidden @4xl:inline">{m.signOut}</span>
            </Button>
          )}
        </TableCell>
      </TableRow>
      {expanded &&
        [main, ...others].map((row, i) => (
          <TableRow key={row.id} className={i === 0 ? "bg-muted/20 @2xl:hidden" : "bg-muted/20"}>
            <TableCell className="hidden pl-4 text-xs font-medium @2xl:table-cell">
              {m.session} {i + 1}
            </TableCell>
            <TableCell colSpan={3} className="px-3 py-3 text-xs font-medium @2xl:hidden">
              {row.current ? m.current : `${m.session} ${i + 1}`}
              <dl className="mt-2 grid gap-1 font-normal [&_time>span]:inline">
                {dateColumns.map(([key, label]) => (
                  <div key={key} className="flex flex-wrap justify-between gap-x-1">
                    <dt className="text-muted-foreground">{m[label]}</dt>
                    <dd>{timestamp(row[key])}</dd>
                  </div>
                ))}
              </dl>
            </TableCell>
            {dateColumns.map(([key]) => (
              <TableCell key={key} className="hidden @2xl:table-cell">
                {timestamp(row[key])}
              </TableCell>
            ))}
            <TableCell className="hidden @2xl:table-cell" />
          </TableRow>
        ))}
    </>
  );
}
