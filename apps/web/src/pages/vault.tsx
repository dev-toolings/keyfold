import {
  createColumnHelper,
  createSortedRowModel,
  type Header,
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
  Check,
  ChevronRight,
  Copy,
  Layers,
  ListFilter,
  Pencil,
  Plus,
  Search,
  SearchX,
  Star,
  Trash2,
  X,
} from "lucide-react";
import { useCallback, useMemo, useRef, useState } from "react";
import { Link, Outlet, useLocation, useNavigate, useOutletContext, useSearchParams } from "react-router";
import type { VaultSearchOutlet } from "@/components/app-shell";
import { Batch } from "@/components/batch";
import { EnvironmentBadge } from "@/components/environment-badge";
import { Badge } from "@/components/reui/badge";
import { Frame, FramePanel } from "@/components/reui/frame";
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { FieldError } from "@/components/ui/field-error";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { useToast } from "@/components/ui/toast";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useT } from "@/i18n";
import {
  CLASSIFICATION_FILTER_FIELDS,
  type ClassificationFilters,
  classificationKey,
  classificationOptions,
  entriesInVaultScope,
  matchesClassification,
  type VaultScope,
  vaultScopeSearch,
} from "@/lib/classification";
import { copySecret } from "@/lib/clipboard";
import { errorMessage, formatDate, formatRelative, KIND_ICONS } from "@/lib/labels";
import {
  forgetProjectRename,
  inspectProjectRename,
  type ProjectRename,
  ProjectRenameUnverified,
  readProjectRename,
} from "@/lib/project-rename";
import { matchesVaultQuery } from "@/lib/vault-search";
import { countByKind, ENVIRONMENTS, type Entry, FILTERS, type Filter, KINDS, type Kind } from "@/vault";
import { useVault } from "@/vault-context";

type Row = Entry & { flags: Filter[] };
export type ItemDialogOutlet = { vaultScope: VaultScope; focusList: () => void };

const features = tableFeatures({
  rowSortingFeature,
  sortedRowModel: createSortedRowModel(),
  sortFns: { basic: sortFn_basic, text: sortFn_text },
});
const column = createColumnHelper<typeof features, Row>();

/** Renames the current project and its items; the form keeps its own draft and error. */
function RenameProjectDialog({ name, onRename }: { name: string; onRename: (newName: string) => Promise<void> }) {
  const t = useT();
  const { entries, projects, unreadable, loading, now } = useVault();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState(name);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [pending, setPending] = useState<ProjectRename | null>(null);
  const [unverifiedAt, setUnverifiedAt] = useState<Date>();
  let conflict = "";
  let progress = "";
  if (open && pending && !busy) {
    if (loading || now === unverifiedAt) {
      progress = t.vault.moveProgress(pending.movedIds.length, pending.itemIds.length);
    } else {
      try {
        const { moved, project, projectAtDestination } = inspectProjectRename(
          { entries, projects, unreadable },
          name,
          pending,
        );
        progress = t.vault.renameProgress(moved.length, pending.itemIds.length);
        if (project && !projectAtDestination) progress += ` ${t.vault.projectRecordOldName}`;
      } catch (error) {
        conflict = errorMessage(error);
      }
    }
  }
  const message = conflict || error;
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (busy) return;
        setOpen(next);
        if (next) {
          const saved = readProjectRename(name);
          setPending(saved);
          setDraft(saved?.destination ?? name);
          setError("");
        }
      }}
    >
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          <Pencil aria-hidden="true" />
          {t.vault.renameProject}
        </Button>
      </DialogTrigger>
      <DialogContent className="w-[calc(100%-2rem)] sm:max-w-md">
        <form
          noValidate
          aria-busy={busy}
          className="flex flex-col gap-4"
          onSubmit={async (event) => {
            event.preventDefault();
            if (busy || conflict) return;
            if (!draft.trim()) {
              setError(t.common.projectNameRequired);
              return;
            }
            setBusy(true);
            setError("");
            try {
              await onRename(draft);
              setOpen(false);
            } catch (e) {
              setPending(readProjectRename(name));
              if (e instanceof ProjectRenameUnverified) setUnverifiedAt(now);
              setError(errorMessage(e));
            } finally {
              setBusy(false);
            }
          }}
        >
          <DialogHeader>
            <DialogTitle>{t.vault.renameTitle(name)}</DialogTitle>
            <DialogDescription>{t.vault.renameText}</DialogDescription>
          </DialogHeader>
          <fieldset disabled={busy} className="flex flex-col gap-2">
            <Label htmlFor="project-rename" isRequired>
              {t.vault.newName}
            </Label>
            <Input
              id="project-rename"
              value={draft}
              readOnly={pending !== null}
              aria-invalid={message ? true : undefined}
              aria-describedby={message ? "project-rename-error" : undefined}
              onChange={(event) => setDraft(event.target.value)}
            />
            <FieldError id="project-rename" error={message} />
          </fieldset>
          {progress && (
            <p className="text-sm text-muted-foreground" role="status">
              {progress}
            </p>
          )}
          {pending && !busy && <p className="text-sm text-muted-foreground">{t.vault.forgetHint}</p>}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={busy} onClick={() => setOpen(false)}>
              {pending ? t.common.close : t.common.cancel}
            </Button>
            {pending && (
              <Button
                type="button"
                variant="ghost"
                disabled={busy}
                onClick={() => {
                  try {
                    forgetProjectRename(name);
                    setPending(null);
                    setDraft(name);
                    setError("");
                  } catch (error) {
                    setError(errorMessage(error));
                  }
                }}
              >
                {t.vault.forget}
              </Button>
            )}
            <Button type="submit" disabled={busy || Boolean(conflict)}>
              {busy ? t.vault.renaming : pending ? t.vault.resume : t.vault.rename}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function VaultPage() {
  const t = useT();
  const { entries, projects, removeProject, renameProject, loading, hasListing, error, flags, now, device } =
    useVault();
  const notify = useToast();
  const [deletingProject, setDeletingProject] = useState(false);
  // After a confirmed deletion the trigger disappears: focus moves to the page title instead.
  const projectDeleteConfirmed = useRef(false);
  const [params, setParams] = useSearchParams();
  const location = useLocation();
  const navigate = useNavigate();
  const titleRef = useRef<HTMLHeadingElement>(null);
  const { vaultScope, vaultSearch, setVaultSearch } = useOutletContext<VaultSearchOutlet>();
  const { filters } = vaultSearch;
  const project =
    vaultScope.kind === "project"
      ? projects.find(({ project }) => project.name_key === classificationKey(vaultScope.name))?.project
      : undefined;
  const newItem = { pathname: "/personal/vault/new", search: location.search };
  const scopeEnvironment = vaultScope.kind === "project" ? vaultScope.environment : undefined;

  const kindParam = params.get("kind");
  const kind = KINDS.includes(kindParam as Kind) ? (kindParam as Kind) : null;
  // On the whole vault the kind is a view picked in the sidebar; inside a project it is a filter.
  const kindIsView = vaultScope.kind === "all";
  const title =
    vaultScope.kind === "project"
      ? vaultScope.name
      : vaultScope.kind === "unassigned"
        ? t.common.noProject
        : kind
          ? t.kindPlurals[kind]
          : t.pages.vault.title;
  const filterParam = params.get("filter");
  const filter = FILTERS.includes(filterParam as Filter) ? (filterParam as Filter) : null;
  const environmentParam = params.get("environment");
  const environmentFilter = scopeEnvironment
    ? undefined
    : environmentParam === "none"
      ? environmentParam
      : ENVIRONMENTS.find((environment) => environment === environmentParam);
  const linkedQuery = params.get("q");
  const query = linkedQuery ?? vaultSearch.query ?? "";

  function setParam(key: string, value: string | null) {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    setParams(next);
  }

  function setClassificationFilter(field: keyof ClassificationFilters, value: string) {
    setVaultSearch((current) => ({ ...current, filters: { ...current.filters, [field]: value } }));
  }

  function clearFilters() {
    setVaultSearch({ query: null, filters: {} });
    const next = new URLSearchParams(params);
    for (const key of kindIsView ? ["filter", "environment", "q"] : ["kind", "filter", "environment", "q"]) {
      next.delete(key);
    }
    setParams(next);
  }

  const archived = params.get("archived") === "1";
  const scopeEntries = useMemo(
    () => entriesInVaultScope(entries, vaultScope).filter((e) => !!e.item.archived === archived),
    [entries, vaultScope, archived],
  );
  const counts = useMemo(() => countByKind(scopeEntries), [scopeEntries]);
  const classification = useMemo(
    () => CLASSIFICATION_FILTER_FIELDS.map((field) => ({ field, options: classificationOptions(scopeEntries, field) })),
    [scopeEntries],
  );
  const rows = useMemo<Row[]>(() => {
    return scopeEntries
      .filter((e) => !kind || e.item.kind === kind)
      .filter((e) => !filter || flags[filter].has(e.id))
      .filter((e) => !environmentFilter || (e.item.environment ?? "none") === environmentFilter)
      .filter(matchesVaultQuery(query, t.kinds))
      .filter(matchesClassification(filters))
      .map((e) => ({ ...e, flags: FILTERS.filter((f) => flags[f].has(e.id)) }));
  }, [scopeEntries, kind, filter, environmentFilter, query, flags, filters, t.kinds]);

  const open = useCallback(
    (id: string) =>
      navigate({ pathname: `/personal/vault/${id}`, search: location.search }, { state: { fromVault: true } }),
    [navigate, location.search],
  );

  const columns = useMemo(
    () =>
      column.columns([
        column.accessor((r) => r.item.name, {
          id: "name",
          header: t.common.name,
          sortFn: "text",
          cell: ({ row }) => (
            <div className="flex min-w-0 flex-col">
              <span className="flex items-center gap-1.5 truncate font-medium">
                {row.original.item.favorite && (
                  <Star className="size-3.5 shrink-0 fill-current text-amber-500" aria-label={t.common.favorite} />
                )}
                <span className="truncate">{row.original.item.name}</span>
                {vaultScope.kind === "all" && row.original.item.project && (
                  <Badge variant="secondary" size="sm" className="max-w-1/2 min-w-0">
                    <span className="truncate">{row.original.item.project}</span>
                  </Badge>
                )}
                {row.original.item.environment && (
                  <EnvironmentBadge environment={row.original.item.environment} size="sm" />
                )}
              </span>
              {(row.original.item.username || row.original.item.note) && (
                <span className="truncate text-xs text-muted-foreground">
                  {row.original.item.username || row.original.item.note}
                </span>
              )}
            </div>
          ),
        }),
        column.accessor((r) => t.kinds[r.item.kind], {
          id: "kind",
          header: t.common.type,
          sortFn: "text",
          cell: ({ row }) => {
            const Icon = KIND_ICONS[row.original.item.kind];
            return (
              <span className="flex items-center gap-2 text-muted-foreground">
                <Icon className="size-4" />
                {t.kinds[row.original.item.kind]}
              </span>
            );
          },
        }),
        column.accessor((r) => new Date(r.item.updated_at).getTime(), {
          id: "updated",
          header: t.vault.modified,
          sortFn: "basic",
          sortDescFirst: true,
          cell: ({ row }) => (
            <time
              dateTime={row.original.item.updated_at}
              title={formatDate(row.original.item.updated_at)}
              className="whitespace-nowrap text-muted-foreground tabular-nums"
            >
              {formatRelative(row.original.item.updated_at, now)}
            </time>
          ),
        }),
        column.accessor((r) => r.flags.length, {
          id: "status",
          header: t.common.status,
          sortFn: "basic",
          sortDescFirst: true,
          cell: ({ row }) => <StatusBadges flags={row.original.flags} />,
        }),
        column.display({
          id: "actions",
          header: () => <span className="sr-only">{t.vault.actions}</span>,
          cell: ({ row }) => <RowActions entry={row.original} onOpen={() => open(row.original.id)} />,
        }),
      ]),
    [now, open, vaultScope.kind, t],
  );

  const table = useTable({
    features,
    columns,
    data: rows,
    getRowId: (r) => r.id,
    initialState: { sorting: [{ id: "name", desc: false }] },
  });

  const hasFilters = Boolean(
    (kind && !kindIsView) || filter || environmentFilter || query || Object.values(filters).some(Boolean),
  );

  return (
    <>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h2 ref={titleRef} tabIndex={-1} className="text-xl font-semibold tracking-tight wrap-anywhere">
              {title}
            </h2>
            {scopeEnvironment && <EnvironmentBadge environment={scopeEnvironment} />}
          </div>
          <p className="flex min-h-5 items-center text-sm text-muted-foreground">
            {loading ? (
              <Skeleton className="h-3 w-32" />
            ) : (
              hasListing && t.vault.encryptedItems(kind && kindIsView ? counts[kind] : scopeEntries.length)
            )}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {hasListing && !device.offline && <Batch rows={rows} />}
          <Button
            size="sm"
            variant={archived ? "secondary" : "outline"}
            aria-pressed={archived}
            onClick={() => setParam("archived", archived ? null : "1")}
          >
            {t.vault.archived}
          </Button>
          {!device.offline && vaultScope.kind === "project" && (
            <RenameProjectDialog
              name={vaultScope.name}
              onRename={async (newName) => {
                const entryId = projects.find(
                  ({ project }) => project.name_key === classificationKey(vaultScope.name),
                )?.id;
                await renameProject(vaultScope.name, newName, entryId);
                navigate(
                  { pathname: "/personal/vault", search: vaultScopeSearch({ ...vaultScope, name: newName.trim() }) },
                  { replace: true },
                );
                notify("success", t.vault.projectRenamed);
              }}
            />
          )}
          {!device.offline && vaultScope.kind === "project" && (
            <AlertDialog>
              <AlertDialogTrigger asChild>
                <Button variant="destructive" size="sm" disabled={deletingProject}>
                  <Trash2 aria-hidden="true" />
                  {t.vault.deleteProject}
                </Button>
              </AlertDialogTrigger>
              <AlertDialogContent
                onCloseAutoFocus={(event) => {
                  if (!projectDeleteConfirmed.current) return;
                  projectDeleteConfirmed.current = false;
                  event.preventDefault();
                  titleRef.current?.focus({ preventScroll: true });
                }}
              >
                <AlertDialogHeader>
                  <AlertDialogTitle>{t.vault.deleteProjectTitle(vaultScope.name)}</AlertDialogTitle>
                  <AlertDialogDescription>{t.vault.deleteProjectText}</AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>{t.common.cancel}</AlertDialogCancel>
                  <AlertDialogAction
                    variant="destructive"
                    disabled={deletingProject}
                    onClick={async () => {
                      projectDeleteConfirmed.current = true;
                      setDeletingProject(true);
                      try {
                        const entryId = projects.find(
                          ({ project }) => project.name_key === classificationKey(vaultScope.name),
                        )?.id;
                        await removeProject(vaultScope.name, entryId);
                        setVaultSearch({ query: null, filters: {} });
                        navigate({ pathname: "/personal/vault", search: "" }, { replace: true });
                        notify("success", t.vault.projectDeleted);
                      } catch (error) {
                        notify("error", errorMessage(error));
                      } finally {
                        setDeletingProject(false);
                      }
                    }}
                  >
                    {t.common.delete}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          )}
          {!device.offline && (
            <Button size="sm" asChild>
              <Link to={newItem} state={{ fromVault: true }}>
                <Plus />
                {t.common.newItem}
              </Link>
            </Button>
          )}
        </div>
      </div>

      {vaultScope.kind === "all" && (!kind || kind === "login") && (
        <details className="min-w-0 rounded-lg border px-3 text-sm">
          <summary className="cursor-pointer rounded-sm py-3 font-medium focus-visible:outline-2">
            {t.vault.googleImport.summary}
          </summary>
          <ol className="mb-4 list-decimal space-y-3 pl-5">
            <li>
              {t.vault.googleImport.openProfile}{" "}
              <code className="wrap-anywhere">chrome://password-manager/settings</code>{" "}
              {t.vault.googleImport.addressBar} <strong>{t.vault.googleImport.exportPasswords}</strong>
              {t.vault.googleImport.click} <strong>{t.vault.googleImport.downloadFile}</strong>
              {t.vault.googleImport.chooseFolder}
            </li>
            <li>
              {t.vault.googleImport.useCommand}
              <code>kf</code>
              {t.vault.googleImport.replacePath}
              <pre className="mt-2 rounded-md bg-muted p-2 whitespace-pre-wrap wrap-anywhere">
                <code>{t.vault.googleImport.command}</code>
              </pre>
            </li>
            <li>
              {t.vault.googleImport.imported} <strong>{t.vault.googleImport.importedField}</strong>
              {t.vault.googleImport.importedEnd}
            </li>
            <li>{t.vault.googleImport.cleanUp}</li>
          </ol>
        </details>
      )}

      {project && (project.specialty || project.languages?.length || project.tags?.length) ? (
        <dl className="flex flex-wrap gap-x-6 gap-y-2 rounded-lg border px-3 py-2 text-sm">
          {CLASSIFICATION_FILTER_FIELDS.map((field) => {
            const value = project[field];
            const labels = typeof value === "string" ? [value] : value;
            return labels?.length ? (
              <div key={field} className="min-w-0 max-w-full">
                <dt className="text-xs text-muted-foreground">{t.classification[field]}</dt>
                <dd className="mt-1 flex flex-wrap gap-1">
                  {labels.map((label) => (
                    <Badge
                      key={label}
                      variant="secondary"
                      size="sm"
                      className="max-w-full whitespace-normal wrap-anywhere"
                    >
                      {label}
                    </Badge>
                  ))}
                </dd>
              </div>
            ) : null;
          })}
        </dl>
      ) : null}

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-72">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            aria-describedby="search-operators"
            type="search"
            aria-label={t.vault.searchItems}
            placeholder={t.vault.searchPlaceholder}
            value={query}
            onChange={(e) => {
              const value = e.target.value;
              setVaultSearch((current) => ({ ...current, query: value }));
              if (linkedQuery !== null) {
                const next = new URLSearchParams(params);
                next.delete("q");
                setParams(next, { replace: true });
              }
            }}
            className="h-8 pl-8"
          />
        </div>
        <details className="text-xs text-muted-foreground">
          <summary className="cursor-pointer">{t.locale === "fr-FR" ? "Recherche avancée" : "Advanced search"}</summary>
          <p id="search-operators" className="max-w-sm wrap-anywhere py-2">
            {t.locale === "fr-FR" ? "Contient (:) ou correspond exactement (=)" : "Contains (:) or exact (=)"}
          </p>
          <code className="block max-w-sm whitespace-normal">
            domain=example.org username:demo folder="My folder" kind:login project:demo tag:work environment:prod
          </code>
        </details>
        {!kindIsView && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="outline" size="sm" disabled={!hasListing} className="pointer-coarse:min-h-11">
                {t.common.type}
                {kind && (
                  <Badge variant="secondary" size="sm">
                    {t.kindPlurals[kind]}
                  </Badge>
                )}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-56 max-w-[calc(100vw-2rem)]">
              <DropdownMenuLabel>{t.vault.filterByKind}</DropdownMenuLabel>
              <DropdownMenuSeparator />
              <DropdownMenuRadioGroup value={kind ?? ""} onValueChange={(value) => setParam("kind", value || null)}>
                <DropdownMenuRadioItem value="" className="pointer-coarse:min-h-11">
                  {t.vault.allKinds}
                  <span className="ml-auto text-xs text-muted-foreground tabular-nums">{scopeEntries.length}</span>
                </DropdownMenuRadioItem>
                {KINDS.filter((k) => counts[k] > 0 || k === kind).map((k) => (
                  <DropdownMenuRadioItem key={k} value={k} className="pointer-coarse:min-h-11">
                    {t.kindPlurals[k]}
                    <span className="ml-auto text-xs text-muted-foreground tabular-nums">{counts[k]}</span>
                  </DropdownMenuRadioItem>
                ))}
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="sm" disabled={!hasListing}>
              <ListFilter />
              {t.common.status}
              {filter && (
                <Badge variant="secondary" size="sm">
                  {t.filters[filter]}
                </Badge>
              )}
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-56">
            <DropdownMenuLabel>{t.vault.filterByStatus}</DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuRadioGroup value={filter ?? ""} onValueChange={(v) => setParam("filter", v || null)}>
              <DropdownMenuRadioItem value="">{t.vault.allStatuses}</DropdownMenuRadioItem>
              {FILTERS.map((f) => (
                <DropdownMenuRadioItem key={f} value={f}>
                  {t.filters[f]}
                  <span className="ml-auto text-xs text-muted-foreground tabular-nums">
                    {scopeEntries.filter(({ id }) => flags[f].has(id)).length}
                  </span>
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuContent>
        </DropdownMenu>
        {!scopeEnvironment && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="outline" size="sm" className="pointer-coarse:min-h-11">
                {t.common.environment}
                {environmentFilter === "none" ? (
                  <Badge variant="secondary" size="sm">
                    {t.common.noEnvironment}
                  </Badge>
                ) : (
                  environmentFilter && <EnvironmentBadge environment={environmentFilter} size="sm" />
                )}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-56 max-w-[calc(100vw-2rem)]">
              <DropdownMenuLabel>{t.common.environment}</DropdownMenuLabel>
              <DropdownMenuSeparator />
              <DropdownMenuRadioGroup
                value={environmentFilter ?? ""}
                onValueChange={(value) => setParam("environment", value || null)}
              >
                <DropdownMenuRadioItem value="" className="pointer-coarse:min-h-11">
                  {t.vault.allEnvironments}
                </DropdownMenuRadioItem>
                <DropdownMenuRadioItem value="none" className="pointer-coarse:min-h-11">
                  {t.common.noEnvironment}
                </DropdownMenuRadioItem>
                {ENVIRONMENTS.map((environment) => (
                  <DropdownMenuRadioItem key={environment} value={environment} className="pointer-coarse:min-h-11">
                    {t.environments[environment]}
                  </DropdownMenuRadioItem>
                ))}
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        {classification.map(({ field, options }) => {
          const label = t.classification[field];
          const active = filters[field] ?? "";
          if (!active && options.length === 0) return null;
          return (
            <DropdownMenu key={field}>
              <DropdownMenuTrigger asChild>
                <Button variant="outline" size="sm" className="max-w-full min-w-0 pointer-coarse:min-h-11">
                  {label}
                  {active && (
                    <Badge variant="secondary" size="sm" className="min-w-0">
                      <span className="truncate">{active}</span>
                    </Badge>
                  )}
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" className="w-56 max-w-[calc(100vw-2rem)]">
                <DropdownMenuLabel>{label}</DropdownMenuLabel>
                <DropdownMenuSeparator />
                <DropdownMenuRadioGroup value={active} onValueChange={(value) => setClassificationFilter(field, value)}>
                  <DropdownMenuRadioItem value="" className="pointer-coarse:min-h-11">
                    {t.vault.allValues}
                  </DropdownMenuRadioItem>
                  {options.map((option) => (
                    <DropdownMenuRadioItem
                      key={option}
                      value={option}
                      className="wrap-anywhere pointer-coarse:min-h-11"
                    >
                      {option}
                    </DropdownMenuRadioItem>
                  ))}
                </DropdownMenuRadioGroup>
              </DropdownMenuContent>
            </DropdownMenu>
          );
        })}
        {hasFilters && (
          <Button variant="ghost" size="sm" onClick={clearFilters}>
            <X />
            {t.vault.clearFilters}
          </Button>
        )}
        <span className="ml-auto text-xs text-muted-foreground">
          {loading ? <Skeleton className="h-3 w-16" /> : hasListing && t.vault.results(rows.length)}
        </span>
      </div>

      {error && <p className="text-sm text-destructive">{error}</p>}

      <Frame>
        <FramePanel className="p-0">
          {!loading && !hasListing ? (
            <p className="p-4 text-sm text-muted-foreground">{t.search.unavailable}</p>
          ) : hasListing && scopeEntries.length === 0 ? (
            <EmptyState
              icon={<Layers />}
              title={vaultScope.kind === "all" ? t.common.emptyVault : t.vault.emptyView}
              text={vaultScope.kind === "all" ? t.vault.emptyVaultText : t.vault.emptyViewText}
              action={
                !device.offline && (
                  <Button size="sm" asChild>
                    <Link to={newItem} state={{ fromVault: true }}>
                      <Plus />
                      {t.common.addItem}
                    </Link>
                  </Button>
                )
              }
            />
          ) : hasListing && rows.length === 0 ? (
            <EmptyState
              icon={<SearchX />}
              title={t.vault.noResult}
              text={hasFilters || !kind ? t.vault.noMatch : t.vault.noItemOfKind}
              action={
                hasFilters || !kind ? (
                  <Button variant="outline" size="sm" onClick={clearFilters}>
                    {t.vault.clearFilters}
                  </Button>
                ) : (
                  <Button variant="outline" size="sm" asChild>
                    <Link to="/personal/vault">{t.vault.seeWholeVault}</Link>
                  </Button>
                )
              }
            />
          ) : (
            // min-w keeps the name column readable: narrow screens scroll the table sideways.
            <Table className="min-w-[52rem] table-fixed" aria-busy={loading}>
              {loading && (
                <caption role="status" className="sr-only">
                  {t.unlock.loadingVault}
                </caption>
              )}
              <colgroup>
                <col />
                <col className="w-48" />
                <col className="w-36" />
                <col className="w-56" />
                <col className="w-24" />
              </colgroup>
              <TableHeader>
                {table.getHeaderGroups().map((group) => (
                  <TableRow key={group.id} className="hover:bg-transparent">
                    {group.headers.map((header) => (
                      <TableHead key={header.id} className="h-10 bg-muted/40 first:pl-4 last:pr-4">
                        <SortableHeader header={header}>
                          <table.FlexRender header={header} />
                        </SortableHeader>
                      </TableHead>
                    ))}
                  </TableRow>
                ))}
              </TableHeader>
              <TableBody>
                {loading &&
                  [0, 1, 2, 3, 4].map((i) => (
                    <TableRow key={i} aria-hidden="true" className="h-14 hover:bg-transparent">
                      <TableCell className="pl-4">
                        <Skeleton className={i % 2 ? "h-3.5 w-1/2" : "h-3.5 w-3/4"} />
                        <Skeleton className="mt-2 h-3 w-1/3" />
                      </TableCell>
                      <TableCell>
                        <Skeleton className="h-4 w-24" />
                      </TableCell>
                      <TableCell>
                        <Skeleton className="h-3 w-16" />
                      </TableCell>
                      <TableCell>
                        <Skeleton className="h-5 w-20 rounded-full" />
                      </TableCell>
                      <TableCell>
                        <Skeleton className="ml-auto mr-2 h-6 w-14" />
                      </TableCell>
                    </TableRow>
                  ))}
                {table.getRowModel().rows.map((row) => (
                  <TableRow
                    key={row.id}
                    className="cursor-pointer"
                    data-state={location.pathname === `/personal/vault/${row.id}` ? "selected" : undefined}
                    onClick={(event) => {
                      event.currentTarget
                        .querySelector<HTMLButtonElement>("[data-open-item]")
                        ?.focus({ preventScroll: true });
                      open(row.id);
                    }}
                  >
                    {row.getAllCells().map((cell) => (
                      <TableCell key={cell.id} className="py-2.5 first:pl-4 last:pr-4">
                        <table.FlexRender cell={cell} />
                      </TableCell>
                    ))}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </FramePanel>
      </Frame>
      <Outlet
        context={
          { vaultScope, focusList: () => titleRef.current?.focus({ preventScroll: true }) } satisfies ItemDialogOutlet
        }
      />
    </>
  );
}

function SortableHeader({
  header,
  children,
}: {
  header: Header<typeof features, Row, unknown>;
  children: React.ReactNode;
}) {
  const t = useT();
  if (!header.column.getCanSort()) return children;
  const sorted = header.column.getIsSorted();
  const Icon = sorted === "asc" ? ArrowUp : sorted === "desc" ? ArrowDown : ArrowUpDown;
  return (
    <button
      type="button"
      onClick={header.column.getToggleSortingHandler()}
      className="-ml-2 inline-flex h-7 items-center gap-1.5 rounded-md px-2 text-xs font-medium hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      aria-label={t.vault.sortBy(String(header.column.columnDef.header))}
    >
      {children}
      <Icon className={sorted ? "size-3.5" : "size-3.5 text-muted-foreground/60"} />
    </button>
  );
}

function StatusBadges({ flags }: { flags: Filter[] }) {
  const t = useT();
  if (flags.length === 0) {
    return (
      <Badge variant="success-light" radius="full" className="gap-1.5 px-2">
        <span aria-hidden="true" className="size-1.5 rounded-full bg-success" />
        OK
      </Badge>
    );
  }
  return (
    <div className="flex flex-wrap gap-1">
      {flags.map((f) => (
        <Badge
          key={f}
          variant={f === "reused" ? "destructive-light" : "warning-light"}
          radius="full"
          className="gap-1.5 px-2"
        >
          <span
            aria-hidden="true"
            className={`size-1.5 rounded-full ${f === "reused" ? "bg-destructive" : "bg-warning"}`}
          />
          {t.filters[f]}
        </Badge>
      ))}
    </div>
  );
}

function RowActions({ entry, onOpen }: { entry: Entry; onOpen: () => void }) {
  const t = useT();
  const [copied, setCopied] = useState(false);

  async function copy() {
    if (entry.item.reprompt) return onOpen();
    await copySecret(entry.item.value);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: stops row clicks from the buttons inside
    // biome-ignore lint/a11y/useKeyWithClickEvents: the buttons inside handle the keyboard
    <div className="flex justify-end gap-1" onClick={(e) => e.stopPropagation()}>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button variant="ghost" size="icon-sm" onClick={copy} aria-label={t.vault.copyValue}>
            {copied ? <Check /> : <Copy />}
          </Button>
        </TooltipTrigger>
        <TooltipContent>{copied ? t.vault.copiedCleared : t.vault.copyValue}</TooltipContent>
      </Tooltip>
      <Tooltip>
        <TooltipTrigger asChild>
          <Button variant="ghost" size="icon-sm" onClick={onOpen} aria-label={t.common.open} data-open-item>
            <ChevronRight />
          </Button>
        </TooltipTrigger>
        <TooltipContent>{t.common.open}</TooltipContent>
      </Tooltip>
    </div>
  );
}

function EmptyState({
  icon,
  title,
  text,
  action,
}: {
  icon: React.ReactNode;
  title: string;
  text: string;
  action: React.ReactNode;
}) {
  return (
    <div className="flex flex-col items-center gap-3 px-4 py-16 text-center">
      <div className="flex size-10 items-center justify-center rounded-full bg-muted text-muted-foreground [&_svg]:size-5">
        {icon}
      </div>
      <div>
        <p className="font-medium">{title}</p>
        <p className="text-sm text-muted-foreground">{text}</p>
      </div>
      {action}
    </div>
  );
}
