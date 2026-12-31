import {
  Activity,
  ArrowLeft,
  Bot,
  ChevronRight,
  Folder,
  FolderOpen,
  Inbox,
  LayoutDashboard,
  LockKeyhole,
  LogOut,
  Plus,
  Search,
  Server,
  Settings,
  Vault,
} from "lucide-react";
import { Collapsible } from "radix-ui";
import { type Dispatch, type MouseEvent, type SetStateAction, useEffect, useMemo, useState } from "react";
import { Link, Outlet, useLocation, useNavigate } from "react-router";
import { AppUpdate } from "@/components/app-update";
import { ExposureNotice } from "@/components/exposure";
import { OfflineNotice } from "@/components/offline";
import { ProjectDialog } from "@/components/project-dialog";
import { SiteBreadcrumb } from "@/components/site-breadcrumb";
import { ThemeToggle } from "@/components/theme-toggle";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupAction,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
  useSidebar,
} from "@/components/ui/sidebar";
import { Skeleton } from "@/components/ui/skeleton";
import { VaultSearch } from "@/components/vault-search";
import { useT } from "@/i18n";
import {
  ALL_VAULT_ITEMS,
  classificationKey,
  groupVaultProjects,
  type VaultScope,
  vaultScopeFromSearch,
  vaultScopeSearch,
} from "@/lib/classification";
import { KIND_ICONS } from "@/lib/labels";
import {
  expandedProjects as storedExpandedProjects,
  setExpandedProjects as storeExpandedProjects,
} from "@/lib/preferences";
import type { VaultSearchState } from "@/lib/vault-search";
import { countByKind, ENVIRONMENTS, KINDS, type Kind } from "@/vault";
import { useVault } from "@/vault-context";

const sidebarLinkClass =
  "h-9 cursor-pointer rounded-xl pl-8 in-data-[mobile=true]:h-11 data-active:bg-chart-1/10 data-active:font-semibold data-active:[&>svg]:text-chart-1";

/** The footer's two links share one row; collapsed, they stack like the other icons. */
const sidebarFooterLinkClass =
  "h-9 cursor-pointer justify-center rounded-xl group-data-[collapsible=icon]:justify-start in-data-[mobile=true]:h-11 data-active:bg-chart-1/10 data-active:font-semibold data-active:[&>svg]:text-chart-1";

/** Tree rows (BoardUI tree view): icons at half opacity, full color once the row is current. */
const treeRowClass = `${sidebarLinkClass} relative [&>svg]:opacity-50 data-active:[&>svg]:opacity-100`;

const environmentIconClass = {
  prod: "text-destructive",
  preprod: "text-warning",
  local: "text-muted-foreground",
} as const;

export type VaultSearchOutlet = {
  vaultScope: VaultScope;
  vaultSearch: VaultSearchState;
  setVaultSearch: Dispatch<SetStateAction<VaultSearchState>>;
};

export type SettingsOutlet = {
  sidebar: HTMLDivElement | null;
  breadcrumb: HTMLDivElement | null;
};

export function AppShell() {
  const t = useT();
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  const {
    entries,
    projects: projectEntries,
    createProject,
    loading,
    hasListing,
    oldFormat,
    unreadable,
    lock,
    device,
  } = useVault();
  const { projects, unassigned } = useMemo(
    () => groupVaultProjects(entries, projectEntries),
    [entries, projectEntries],
  );
  const onVault = pathname.startsWith("/personal/vault");
  const vaultScope = useMemo(() => (onVault ? vaultScopeFromSearch(search) : ALL_VAULT_ITEMS), [onVault, search]);
  const [searchOpen, setSearchOpen] = useState(false);
  const [vaultSearch, setVaultSearch] = useState<VaultSearchState>({ query: null, filters: {} });
  const [wasOnVault, setWasOnVault] = useState(onVault);
  if (wasOnVault !== onVault) {
    setWasOnVault(onVault);
    if (!onVault) {
      setVaultSearch({ query: null, filters: {} });
    }
  }
  // Projects start collapsed and keep their state through a reload; opening a project,
  // or one of its environments, expands it.
  const [expandedProjects, setExpandedProjects] = useState(storedExpandedProjects);
  useEffect(() => storeExpandedProjects(expandedProjects), [expandedProjects]);
  function setProjectExpanded(key: string, open: boolean) {
    if (expandedProjects.has(key) === open) return;
    const next = new Set(expandedProjects);
    if (open) next.add(key);
    else next.delete(key);
    setExpandedProjects(next);
  }
  // The whole vault lists every kind as a branch (empty ones greyed), the view a kind link opens.
  const [vaultExpanded, setVaultExpanded] = useState(true);
  const kindCounts = useMemo(() => countByKind(entries), [entries]);
  const kindParam = onVault && vaultScope.kind === "all" ? new URLSearchParams(search).get("kind") : null;
  const vaultKind = KINDS.find((kind) => kind === kindParam);
  const scopeSearch =
    vaultScope.kind === "project" ? vaultScopeSearch(vaultScope) : vaultKind ? `?kind=${vaultKind}` : null;
  const [revealedScope, setRevealedScope] = useState<string | null>(null);
  if (scopeSearch !== revealedScope) {
    setRevealedScope(scopeSearch);
    if (vaultScope.kind === "project") setProjectExpanded(classificationKey(vaultScope.name), true);
    else if (vaultKind) setVaultExpanded(true);
  }
  // Without a project there is no tree to line up with: these rows drop the chevron's space.
  const flatLinkClass = !loading && projects.length === 0 ? `${sidebarLinkClass} pl-2` : sidebarLinkClass;
  const onDashboard = pathname === "/personal/dashboard";
  const onHealth = pathname === "/personal/health";
  const onAi = pathname === "/personal/ai";
  const onSettings = pathname === "/personal/settings";
  const footerLinkClass = onSettings ? `${sidebarLinkClass} pl-2` : sidebarFooterLinkClass;
  const [settingsSidebar, setSettingsSidebar] = useState<HTMLDivElement | null>(null);
  const [settingsBreadcrumb, setSettingsBreadcrumb] = useState<HTMLDivElement | null>(null);

  const page = onSettings
    ? t.pages.settings
    : onHealth
      ? t.pages.health
      : onAi
        ? t.pages.ai
        : onVault
          ? t.pages.vault
          : t.pages.dashboard;
  // Item routes (/personal/vault/new, /personal/vault/:id): the tab never shows a decrypted name.
  const vaultItem = onVault ? pathname.split("/")[3] : undefined;
  const tabTitle = vaultItem === "new" ? t.common.newItem : vaultItem ? t.shell.itemTab : page.title;
  const parents = [];
  let current = tabTitle;
  if (onVault && (vaultItem || vaultKind || vaultScope.kind !== "all")) {
    parents.push({ label: t.pages.vault.title, to: "/personal/vault" });
    if (!vaultItem) {
      if (vaultKind) current = t.kindPlurals[vaultKind];
      if (vaultScope.kind === "unassigned") current = t.common.noProject;
      if (vaultScope.kind === "project") {
        const { name, environment } = vaultScope;
        if (environment) {
          parents.push({ label: name, to: `/personal/vault${vaultScopeSearch({ kind: "project", name })}` });
        }
        current = environment ? t.environments[environment] : name;
      }
    }
  }

  /** A vault view opens on a clean search, unless the link opens in another tab or window. */
  function resetVaultSearch(event?: MouseEvent) {
    if (event && !opensInPlace(event)) return;
    setVaultSearch({ query: null, filters: {} });
  }

  function openVaultScope(scope: VaultScope) {
    const to = vaultLocation(scope);
    resetVaultSearch();
    navigate(to, { replace: pathname === to.pathname && search === to.search });
  }

  return (
    <SidebarProvider>
      <title>{`${tabTitle} · Keyfold`}</title>
      <meta name="description" content={page.description} />
      <CloseDrawerOnNavigate />
      <Sidebar variant="inset" collapsible="icon">
        <SidebarHeader className="pb-1">
          <SidebarMenu className="gap-2">
            <SidebarMenuItem>
              <SidebarMenuButton size="lg" asChild tooltip="Keyfold" className="gap-3 rounded-xl">
                <Link to="/personal/dashboard">
                  <img
                    src="/brand/logo-tile.png"
                    alt=""
                    className="size-8 shrink-0 rounded-lg ring-1 ring-foreground/15"
                  />
                  <div className="grid min-w-0 flex-1 text-left leading-tight group-data-[collapsible=icon]:sr-only">
                    <span className="truncate font-semibold">Keyfold</span>
                    <span className="truncate text-xs text-muted-foreground">{t.shell.personalVault}</span>
                  </div>
                </Link>
              </SidebarMenuButton>
            </SidebarMenuItem>
            <SidebarMenuItem>
              <SidebarMenuButton
                type="button"
                variant="outline"
                tooltip={t.shell.searchVault}
                aria-label={t.shell.searchVault}
                aria-haspopup="dialog"
                aria-expanded={searchOpen}
                aria-keyshortcuts="Control+K Meta+K"
                className="h-9 cursor-pointer rounded-xl px-3 text-muted-foreground in-data-[mobile=true]:h-11"
                onClick={() => setSearchOpen(true)}
              >
                <Search aria-hidden="true" />
                <span className="truncate group-data-[collapsible=icon]:hidden">{t.shell.search}</span>
                <kbd className="ml-auto hidden shrink-0 font-sans text-xs md:pointer-fine:inline group-data-[collapsible=icon]:hidden">
                  {/Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ K" : "Ctrl K"}
                </kbd>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarHeader>
        <SidebarContent
          key={onSettings ? "settings" : "vault"}
          className={onSettings ? "group-data-[collapsible=icon]:overflow-y-auto" : undefined}
        >
          {onSettings && <div ref={setSettingsSidebar} />}
          <nav hidden={onSettings} aria-label={t.shell.mainNavigation} className="p-2">
            <SidebarMenu className="gap-1">
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  isActive={onDashboard}
                  tooltip={t.pages.dashboard.title}
                  className={sidebarLinkClass}
                >
                  <Link to="/personal/dashboard" aria-current={onDashboard ? "page" : undefined}>
                    <LayoutDashboard aria-hidden="true" />
                    <span>{t.pages.dashboard.title}</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              <Collapsible.Root asChild open={vaultExpanded} onOpenChange={setVaultExpanded}>
                <SidebarMenuItem>
                  <SidebarMenuButton
                    asChild
                    isActive={onVault && vaultScope.kind === "all" && !vaultKind}
                    tooltip={t.shell.allItems}
                    data-vault-current={onVault}
                    className={`${sidebarLinkClass} relative group-data-[collapsible=icon]:data-[vault-current=true]:bg-chart-1/10 group-data-[collapsible=icon]:data-[vault-current=true]:[&>svg]:text-chart-1`}
                  >
                    <Link
                      to={vaultLocation(ALL_VAULT_ITEMS)}
                      aria-current={onVault && vaultScope.kind === "all" && !vaultKind ? "page" : undefined}
                      onClick={(event) => {
                        setVaultExpanded(true);
                        resetVaultSearch(event);
                      }}
                    >
                      {vaultExpanded && <TreeBridge />}
                      <Vault aria-hidden="true" />
                      <span className="truncate">{t.pages.vault.title}</span>
                      <span className="ml-auto shrink-0 text-xs text-muted-foreground tabular-nums group-data-[collapsible=icon]:hidden">
                        {loading ? <Skeleton className="h-3 w-5" /> : hasListing && entries.length}
                      </span>
                    </Link>
                  </SidebarMenuButton>
                  <TreeToggle label={t.shell.vaultKinds} />
                  <Collapsible.Content asChild>
                    <ul
                      aria-label={t.shell.vaultKinds}
                      inert={!vaultExpanded}
                      className="tree-branch flex min-w-0 flex-col group-data-[collapsible=icon]:hidden"
                    >
                      {KINDS.map((kind, index) => {
                        const Icon = KIND_ICONS[kind];
                        const active = vaultKind === kind;
                        return (
                          <li key={kind} className="relative py-px">
                            <TreeGuide last={index === KINDS.length - 1} />
                            <SidebarMenuButton
                              asChild
                              isActive={active}
                              className={`${treeRowClass} pl-10 ${hasListing && kindCounts[kind] === 0 && !active ? "text-muted-foreground" : ""}`}
                            >
                              <Link
                                to={vaultLocation(ALL_VAULT_ITEMS, kind)}
                                aria-current={active ? "page" : undefined}
                                onClick={resetVaultSearch}
                              >
                                <Icon aria-hidden="true" />
                                <span className="min-w-0 flex-1 truncate">{t.kindPlurals[kind]}</span>
                                <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                                  {loading ? <Skeleton className="h-3 w-5" /> : hasListing && kindCounts[kind]}
                                </span>
                              </Link>
                            </SidebarMenuButton>
                          </li>
                        );
                      })}
                    </ul>
                  </Collapsible.Content>
                </SidebarMenuItem>
              </Collapsible.Root>
            </SidebarMenu>
            <SidebarGroup className="mt-2 px-0 group-data-[collapsible=icon]:hidden">
              <SidebarGroupLabel asChild>
                <h2>{t.shell.projects}</h2>
              </SidebarGroupLabel>
              <ProjectDialog
                trigger={
                  <SidebarGroupAction
                    disabled={device.offline}
                    aria-label={t.common.createProject}
                    title={t.common.createProject}
                    className="right-2 cursor-pointer after:-inset-3"
                  >
                    <Plus aria-hidden="true" />
                  </SidebarGroupAction>
                }
                onCreate={async (draft) => {
                  await createProject(draft);
                  openVaultScope({ kind: "project", name: draft.name });
                }}
              />
              <SidebarMenu className="gap-0.5">
                {projects.map(({ name, count, environments }) => {
                  const key = classificationKey(name);
                  const projectScope =
                    onVault && vaultScope.kind === "project" && classificationKey(vaultScope.name) === key
                      ? vaultScope
                      : undefined;
                  const active = projectScope !== undefined && !projectScope.environment;
                  const availableEnvironments = ENVIRONMENTS.filter((environment) => environments[environment]);
                  const expanded = availableEnvironments.length > 0 && expandedProjects.has(key);
                  return (
                    <Collapsible.Root
                      key={key}
                      asChild
                      open={expanded}
                      onOpenChange={(open) => setProjectExpanded(key, open)}
                    >
                      <SidebarMenuItem>
                        <SidebarMenuButton asChild isActive={active} tooltip={name} className={treeRowClass}>
                          <Link
                            to={vaultLocation({ kind: "project", name })}
                            aria-current={active ? "page" : undefined}
                            onClick={(event) => {
                              // On the open page, a click toggles the branch. From elsewhere, the scope
                              // reveal above opens it once the page changes, never before.
                              if (active && opensInPlace(event)) setProjectExpanded(key, !expanded);
                              resetVaultSearch(event);
                            }}
                          >
                            {expanded && <TreeBridge />}
                            {expanded ? <FolderOpen aria-hidden="true" /> : <Folder aria-hidden="true" />}
                            <span className="min-w-0 flex-1 truncate">{name}</span>
                            <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{count}</span>
                          </Link>
                        </SidebarMenuButton>
                        {availableEnvironments.length > 0 && <TreeToggle label={t.shell.environmentsOf(name)} />}
                        {availableEnvironments.length > 0 && (
                          <Collapsible.Content asChild>
                            <ul
                              aria-label={t.shell.environmentsOf(name)}
                              inert={!expanded}
                              className="tree-branch flex min-w-0 flex-col"
                            >
                              {availableEnvironments.map((environment, index) => {
                                const active = projectScope?.environment === environment;
                                return (
                                  <li key={environment} className="relative py-px">
                                    <TreeGuide last={index === availableEnvironments.length - 1} />
                                    <SidebarMenuButton asChild isActive={active} className={`${treeRowClass} pl-10`}>
                                      <Link
                                        to={vaultLocation({ kind: "project", name, environment })}
                                        aria-current={active ? "page" : undefined}
                                        onClick={resetVaultSearch}
                                      >
                                        <Server aria-hidden="true" className={environmentIconClass[environment]} />
                                        <span className="min-w-0 flex-1 truncate">{t.environments[environment]}</span>
                                        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                                          {environments[environment]}
                                        </span>
                                      </Link>
                                    </SidebarMenuButton>
                                  </li>
                                );
                              })}
                            </ul>
                          </Collapsible.Content>
                        )}
                      </SidebarMenuItem>
                    </Collapsible.Root>
                  );
                })}
                {unassigned > 0 && (
                  <SidebarMenuItem>
                    <SidebarMenuButton
                      asChild
                      isActive={onVault && vaultScope.kind === "unassigned"}
                      tooltip={t.common.noProject}
                      className={flatLinkClass}
                    >
                      <Link
                        to={vaultLocation({ kind: "unassigned" })}
                        aria-current={onVault && vaultScope.kind === "unassigned" ? "page" : undefined}
                        onClick={resetVaultSearch}
                      >
                        <Inbox aria-hidden="true" />
                        <span className="min-w-0 flex-1 truncate">{t.common.noProject}</span>
                        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{unassigned}</span>
                      </Link>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                )}
              </SidebarMenu>
              {loading && <Skeleton className="mx-2 my-1.5 h-3 w-2/3" />}
              {hasListing && projects.length === 0 && (
                <p className="px-2 py-1 text-xs text-muted-foreground">{t.shell.noProjectYet}</p>
              )}
            </SidebarGroup>
            <SidebarMenu className="gap-1">
              <SidebarMenuItem>
                <SidebarMenuButton asChild isActive={onAi} tooltip={t.pages.ai.title} className={flatLinkClass}>
                  <Link to="/personal/ai" aria-current={onAi ? "page" : undefined}>
                    <Bot aria-hidden="true" />
                    <span>{t.pages.ai.title}</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          </nav>
        </SidebarContent>
        <SidebarFooter className="gap-3 border-t border-sidebar-border pt-3">
          <SidebarMenu className={onSettings ? "gap-1" : "flex-row gap-1 group-data-[collapsible=icon]:flex-col"}>
            <SidebarMenuItem className="flex-1">
              <SidebarMenuButton
                asChild
                tooltip={onSettings ? t.settings.menu.back : t.pages.settings.title}
                className={footerLinkClass}
              >
                <Link to={onSettings ? "/personal/vault" : "/personal/settings"}>
                  {onSettings ? <ArrowLeft aria-hidden="true" /> : <Settings aria-hidden="true" />}
                  <span>{onSettings ? t.settings.menu.back : t.pages.settings.title}</span>
                </Link>
              </SidebarMenuButton>
            </SidebarMenuItem>
            <SidebarMenuItem className="flex-1">
              <SidebarMenuButton asChild isActive={onHealth} tooltip={t.pages.health.title} className={footerLinkClass}>
                <Link
                  to="/personal/health"
                  aria-label={t.pages.health.title}
                  title={t.pages.health.title}
                  aria-current={onHealth ? "page" : undefined}
                >
                  <Activity aria-hidden="true" />
                  <span>{t.shell.healthShort}</span>
                </Link>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
          <AppUpdate />
          <p className="flex items-center justify-center gap-1.5 text-xs text-muted-foreground group-data-[collapsible=icon]:hidden">
            <LockKeyhole aria-hidden="true" className="size-3 shrink-0" />
            {t.shell.encryptedNote}
          </p>
        </SidebarFooter>
        <SidebarRail />
      </Sidebar>
      <VaultSearch
        open={searchOpen}
        onOpenChange={setSearchOpen}
        onOpenEntry={() => onVault}
        onShowResults={(query) => {
          setVaultSearch({ query, filters: {} });
        }}
      />
      {/* Fixed-height inset: the header stays put and only the page content scrolls. */}
      <SidebarInset className="h-svh overflow-hidden md:h-[calc(100svh-1rem)]">
        <header className="flex h-14 shrink-0 items-center gap-1 border-b px-2 sm:gap-2 sm:px-4">
          <SidebarTrigger className="-ml-1" />
          <Separator orientation="vertical" className="data-vertical:h-4 data-vertical:self-center sm:mr-2" />
          <div className="min-w-0 flex-1" ref={onSettings ? setSettingsBreadcrumb : undefined}>
            {!onSettings && <SiteBreadcrumb dashboard={onDashboard} parents={parents} current={current} />}
          </div>
          <ThemeToggle />
          <Button variant="outline" size="sm" onClick={lock}>
            {device.hours === undefined ? <LogOut aria-hidden="true" /> : <LockKeyhole aria-hidden="true" />}
            <span className="sr-only sm:not-sr-only">
              {device.hours === undefined ? t.shell.signOut : t.offline.lock}
            </span>
          </Button>
        </header>
        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-4 [scrollbar-gutter:stable] md:p-6">
          <OfflineNotice />
          <ExposureNotice />
          {unreadable.length > 0 && (
            <p role="status" className="rounded-md border px-3 py-2 text-sm text-muted-foreground">
              {t.shell.unreadable(unreadable.length)}{" "}
              <Link to="/personal/health" className="underline">
                {t.shell.seeHealth}
              </Link>
            </p>
          )}
          {oldFormat > 0 && (
            <p role="status" className="rounded-md border px-3 py-2 text-sm text-muted-foreground">
              {t.shell.oldFormat(oldFormat)} <code className="font-mono">kf migrate -apply</code>.
            </p>
          )}
          <Outlet
            context={
              onSettings
                ? ({ sidebar: settingsSidebar, breadcrumb: settingsBreadcrumb } satisfies SettingsOutlet)
                : ({ vaultScope, vaultSearch, setVaultSearch } satisfies VaultSearchOutlet)
            }
          />
        </div>
      </SidebarInset>
    </SidebarProvider>
  );
}

/** URL of a vault view: a scope (project, environment, no project) and, on the whole vault, a kind. */
function vaultLocation(scope: VaultScope, kind?: Kind) {
  const params = new URLSearchParams(vaultScopeSearch(scope));
  if (kind) params.set("kind", kind);
  const query = params.toString();
  return { pathname: "/personal/vault", search: query ? `?${query}` : "" };
}

/** Tree view chevron (BoardUI): opens or closes the branch of the row it sits on. */
/** A plain left click: the link opens in this tab, not in another tab or window. */
function opensInPlace(event: MouseEvent) {
  return event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}

function TreeToggle({ label }: { label: string }) {
  return (
    <Collapsible.Trigger
      aria-label={label}
      className="absolute top-2 left-2 flex size-5 cursor-pointer items-center in-data-[mobile=true]:after:absolute in-data-[mobile=true]:after:-inset-3 justify-center rounded-md text-muted-foreground ring-sidebar-ring outline-hidden transition-colors group-data-[collapsible=icon]:hidden hover:text-sidebar-foreground focus-visible:ring-2 in-data-[mobile=true]:top-3"
    >
      <ChevronRight
        aria-hidden="true"
        className="size-4 opacity-50 transition-transform duration-150 motion-reduce:transition-none [[data-state=open]>&]:rotate-90"
      />
    </Collapsible.Trigger>
  );
}

/** Line from an open branch's icon down to its first child. */
function TreeBridge() {
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute top-[calc(50%+8px)] bottom-0 left-[18px] w-px bg-sidebar-foreground/15 group-data-[collapsible=icon]:hidden"
    />
  );
}

/** Child row guide: trunk, curved elbow, and a tail down to the next sibling. */
function TreeGuide({ last }: { last: boolean }) {
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute inset-y-0 left-[18px] z-10 w-4 text-sidebar-foreground/15"
    >
      <span className="absolute top-0 bottom-[calc(50%+6px)] left-0 w-px bg-current" />
      <svg
        aria-hidden="true"
        width="16"
        height="7"
        viewBox="0 0 16 7"
        fill="none"
        className="absolute top-[calc(50%-6px)] left-0"
      >
        <path d="M0.5 0 Q0.5 6 6.5 6 H15.5" stroke="currentColor" strokeWidth="1" />
      </svg>
      {!last && <span className="absolute top-[calc(50%-6px)] bottom-0 left-0 w-px bg-current" />}
    </span>
  );
}

/** On a phone the sidebar is a drawer: close it once a link was followed. */
function CloseDrawerOnNavigate() {
  const { key } = useLocation();
  const { setOpenMobile } = useSidebar();
  // biome-ignore lint/correctness/useExhaustiveDependencies: navigation triggers the drawer close.
  useEffect(() => setOpenMobile(false), [key, setOpenMobile]);
  return null;
}
