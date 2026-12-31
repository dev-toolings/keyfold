import {
  ChevronRight,
  CircleCheck,
  Clock,
  Gauge,
  Layers,
  LoaderCircle,
  Plus,
  Repeat2,
  Ruler,
  ShieldAlert,
  ShieldQuestion,
  TriangleExclamationPoint,
} from "lucide-react";
import { type ReactNode, useMemo, useState } from "react";
import { Link, useLocation } from "react-router";
import { DailyChecks } from "@/components/exposure";
import { Badge } from "@/components/reui/badge";
import { Frame, FrameDescription, FrameHeader, FramePanel, FrameTitle } from "@/components/reui/frame";
import { SiteChecks } from "@/components/site-checks";
import { Button } from "@/components/ui/button";
import { MetricSkeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useT } from "@/i18n";
import { scanExposures } from "@/lib/exposure";
import { errorMessage, formatNumber } from "@/lib/labels";
import { hibpEnabled } from "@/lib/preferences";
import { GrowthChart, KindBars, UpdatesChart } from "@/pages/dashboard-charts";
import {
  ageDays,
  countByKind,
  type Entry,
  growthByMonth,
  isUnlocked,
  noTotpEntries,
  offlineState,
  passwordEntries,
  RECENT_DAYS,
  recentEntries,
  reusedGroups,
  SHORT_LENGTH,
  STALE_DAYS,
  shortEntries,
  staleEntries,
  updatesByMonth,
  WEAK_BITS,
  weakEntries,
} from "@/vault";
import { useVault } from "@/vault-context";

export function DashboardPage() {
  const t = useT();
  const { entries, loading, hasListing, error } = useVault();
  const security = new URLSearchParams(useLocation().search).get("tab") === "security";

  return (
    <>
      <PageHeader />
      {error && <p className="text-sm text-destructive">{error}</p>}
      {!loading && !hasListing ? null : hasListing && entries.length === 0 ? (
        <EmptyVault />
      ) : (
        <Tabs key={String(security)} defaultValue={security ? "security" : "health"} className="gap-4">
          <TabsList>
            <TabsTrigger value="health" disabled={loading}>
              {t.dashboard.tabs.health}
            </TabsTrigger>
            <TabsTrigger value="security" disabled={loading}>
              {t.dashboard.tabs.security}
            </TabsTrigger>
            <TabsTrigger value="content" disabled={loading}>
              {t.dashboard.tabs.content}
            </TabsTrigger>
          </TabsList>
          <TabsContent value="health">
            {loading ? (
              <DashboardSkeleton labels={[t.filters.stale, t.dashboard.reused, t.dashboard.short]} />
            ) : (
              <HealthTab />
            )}
          </TabsContent>
          <TabsContent value="security">
            {loading ? <DashboardSkeleton labels={[t.dashboard.weak, t.dashboard.no2fa]} /> : <SecurityTab />}
          </TabsContent>
          <TabsContent value="content">
            <ContentTab />
          </TabsContent>
        </Tabs>
      )}
    </>
  );
}

function DashboardSkeleton({ labels }: { labels: string[] }) {
  const t = useT();
  return (
    <Frame className="md:flex-row" role="status" aria-label={t.unlock.loadingVault}>
      {labels.map((label) => (
        <FramePanel key={label} className="md:basis-0">
          <MetricSkeleton label={label} action />
        </FramePanel>
      ))}
    </Frame>
  );
}

function PageHeader() {
  const t = useT();
  const { device } = useVault();
  return (
    <div className="flex flex-wrap items-end justify-between gap-3">
      <div>
        <h2 className="text-xl font-semibold tracking-tight">{t.pages.dashboard.title}</h2>
        <p className="text-sm text-muted-foreground">{t.dashboard.subtitle}</p>
      </div>
      {!device.offline && (
        <Button size="sm" asChild>
          <Link to="/personal/vault/new">
            <Plus />
            {t.common.newItem}
          </Link>
        </Button>
      )}
    </div>
  );
}

function EmptyVault() {
  const t = useT();
  const { device } = useVault();
  return (
    <Frame>
      <FramePanel className="flex flex-col items-center gap-3 py-16 text-center">
        <div className="flex size-10 items-center justify-center rounded-full bg-muted">
          <Layers className="size-5 text-muted-foreground" />
        </div>
        <div>
          <p className="font-medium">{t.common.emptyVault}</p>
          <p className="text-sm text-muted-foreground">{t.dashboard.emptyText}</p>
        </div>
        {!device.offline && (
          <Button size="sm" asChild>
            <Link to="/personal/vault/new">
              <Plus />
              {t.common.addItem}
            </Link>
          </Button>
        )}
      </FramePanel>
    </Frame>
  );
}

function HealthTab() {
  const t = useT();
  const { entries, now } = useVault();
  const stale = useMemo(() => staleEntries(entries, now), [entries, now]);
  const groups = useMemo(() => reusedGroups(entries), [entries]);
  const short = useMemo(() => shortEntries(entries), [entries]);
  const passwords = useMemo(() => passwordEntries(entries), [entries]);
  const oldest = stale[0];

  return (
    <Frame className="md:flex-row">
      <KpiPanel
        to="/personal/vault?filter=stale"
        icon={<Clock />}
        label={t.filters.stale}
        value={stale.length}
        alert={stale.length > 0}
        helper={
          oldest
            ? t.dashboard.oldest(oldest.item.name, ageDays(oldest.item.updated_at, now))
            : t.dashboard.nothingStale(STALE_DAYS)
        }
      />
      <KpiPanel
        to="/personal/vault?filter=reused"
        icon={<Repeat2 />}
        label={t.dashboard.reused}
        value={groups.reduce((n, g) => n + g.length, 0)}
        alert={groups.length > 0}
        helper={groups.length > 0 ? t.dashboard.reusedGroups(groups.length) : t.dashboard.allUnique}
      />
      <KpiPanel
        to="/personal/vault?filter=short"
        icon={<Ruler />}
        label={t.dashboard.short}
        value={short.length}
        alert={short.length > 0}
        helper={t.dashboard.shortHelper(SHORT_LENGTH, passwords.length)}
      />
    </Frame>
  );
}

function SecurityTab() {
  const t = useT();
  const { entries } = useVault();
  const weak = useMemo(() => weakEntries(entries), [entries]);
  const noTotp = useMemo(() => noTotpEntries(entries), [entries]);
  const passwords = useMemo(() => passwordEntries(entries), [entries]);
  const sites = entries.filter(
    (e) => !e.item.archived && e.item.kind === "login" && (e.item.urls?.length ?? 0) > 0,
  ).length;

  return (
    <div className="flex flex-col gap-4">
      <Frame className="md:flex-row">
        <KpiPanel
          to="/personal/vault?filter=weak"
          icon={<Gauge />}
          label={t.dashboard.weak}
          value={weak.length}
          alert={weak.length > 0}
          helper={t.dashboard.weakHelper(WEAK_BITS, passwords.length)}
        />
        <KpiPanel
          to="/personal/vault?filter=no2fa"
          icon={<ShieldQuestion />}
          label={t.dashboard.no2fa}
          value={noTotp.length}
          alert={noTotp.length > 0}
          helper={t.dashboard.no2faHelper(sites)}
        />
      </Frame>
      <BreachPanel passwords={passwords} />
      <SiteChecks />
    </div>
  );
}

/** Known breaches via Have I Been Pwned: only when turned on in the settings, and on request. */
function BreachPanel({ passwords }: { passwords: Entry[] }) {
  const t = useT();
  const { device } = useVault();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<{ checked: number; found: { entry: Entry; count: number }[] } | null>(null);

  async function check() {
    setBusy(true);
    setError("");
    try {
      const found = await scanExposures(passwords, () => isUnlocked() && !offlineState().offline && hibpEnabled());
      if (found)
        setResult({
          checked: passwords.length,
          found: passwords.filter((e) => found.has(e.id)).map((entry) => ({ entry, count: found.get(entry.id) ?? 0 })),
        });
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Frame>
      <FrameHeader>
        <FrameTitle className="flex items-center gap-2">
          <ShieldAlert className="size-4 text-muted-foreground" />
          {t.dashboard.breaches}
        </FrameTitle>
        <FrameDescription>{t.dashboard.breachesText}</FrameDescription>
      </FrameHeader>
      <FramePanel className="flex flex-col gap-3">
        {!hibpEnabled() ? (
          <p className="text-sm text-muted-foreground">
            {t.dashboard.breachesOff}{" "}
            <Link to="/personal/settings?section=breaches" className="underline">
              {t.dashboard.breachesEnable}
            </Link>{" "}
            {t.dashboard.breachesToCheck}
          </p>
        ) : (
          <>
            <DailyChecks />
            <Button
              size="sm"
              variant="outline"
              className="self-start"
              onClick={check}
              disabled={busy || device.offline}
            >
              {busy && <LoaderCircle className="animate-spin" />}
              {result ? t.dashboard.checkAgain : t.dashboard.checkNow}
            </Button>
            {error && <p className="text-sm text-destructive">{error}</p>}
            {result &&
              (result.found.length === 0 ? (
                <p className="text-sm text-muted-foreground">{t.dashboard.noneFound(result.checked)}</p>
              ) : (
                <ul className="flex flex-col gap-1 text-sm">
                  {result.found.map(({ entry, count }) => (
                    <li key={entry.id} className="flex items-center gap-2">
                      <Link
                        to={`/personal/vault/${entry.id}`}
                        state={{ fromVault: true, exposure: true }}
                        className="flex-1 truncate underline"
                      >
                        {entry.item.name}
                      </Link>
                      <Badge variant="destructive-light" size="sm">
                        {t.dashboard.seen(count)}
                      </Badge>
                    </li>
                  ))}
                </ul>
              ))}
          </>
        )}
      </FramePanel>
    </Frame>
  );
}

function ContentTab() {
  const t = useT();
  const { entries, now } = useVault();
  const [showGrowth, setShowGrowth] = useState(false);
  const recent = useMemo(() => recentEntries(entries, now), [entries, now]);
  const counts = useMemo(() => countByKind(entries), [entries]);
  const growth = useMemo(() => growthByMonth(entries, now), [entries, now]);
  const updates = useMemo(() => updatesByMonth(entries, now), [entries, now]);

  return (
    <div className="flex flex-col gap-4">
      <Frame className="lg:flex-row">
        <FramePanel className="p-0 lg:max-w-xs">
          <button
            type="button"
            aria-expanded={showGrowth}
            onClick={() => setShowGrowth(!showGrowth)}
            className="flex h-full w-full flex-col gap-1 px-(--frame-panel-px) py-(--frame-panel-py) text-left outline-none transition-colors hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring"
          >
            <KpiBody
              icon={<Layers />}
              label={t.common.items}
              value={entries.length}
              helper={t.dashboard.recentlyModified(recent.length, RECENT_DAYS)}
              action={showGrowth ? t.dashboard.hideGrowth : t.dashboard.showGrowth}
            />
          </button>
        </FramePanel>
        <FramePanel>
          <FrameTitle>{t.dashboard.byKind}</FrameTitle>
          <FrameDescription>{t.dashboard.byKindText}</FrameDescription>
          <KindBars counts={counts} />
        </FramePanel>
      </Frame>
      {showGrowth && (
        <Frame>
          <FrameHeader>
            <FrameTitle>{t.dashboard.growth}</FrameTitle>
            <FrameDescription>{t.dashboard.growthText}</FrameDescription>
          </FrameHeader>
          <FramePanel>
            <GrowthChart series={growth} />
          </FramePanel>
        </Frame>
      )}
      <Frame>
        <FrameHeader>
          <FrameTitle>{t.dashboard.updates}</FrameTitle>
          <FrameDescription>{t.dashboard.updatesText}</FrameDescription>
        </FrameHeader>
        <FramePanel>
          <UpdatesChart series={updates} />
        </FramePanel>
      </Frame>
    </div>
  );
}

function KpiPanel({
  to,
  alert,
  ...body
}: { to: string; alert: boolean } & Omit<Parameters<typeof KpiBody>[0], "status" | "action">) {
  const t = useT();
  return (
    <FramePanel className="p-0 md:basis-0">
      <Link
        to={to}
        className="flex h-full flex-col gap-1 px-(--frame-panel-px) py-(--frame-panel-py) outline-none transition-colors hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring"
      >
        <KpiBody
          {...body}
          action={t.dashboard.seeItems}
          status={
            alert ? (
              <Badge variant="warning-light" size="sm">
                <TriangleExclamationPoint />
                {t.dashboard.toHandle}
              </Badge>
            ) : (
              <Badge variant="success-light" size="sm">
                <CircleCheck />
                {t.dashboard.nothingToReport}
              </Badge>
            )
          }
        />
      </Link>
    </FramePanel>
  );
}

function KpiBody({
  icon,
  label,
  value,
  helper,
  status,
  action,
}: {
  icon: ReactNode;
  label: string;
  value: number;
  helper: string;
  status?: ReactNode;
  action: string;
}) {
  return (
    <>
      <div className="flex items-center gap-2 text-sm text-muted-foreground [&_svg]:size-4">
        {icon}
        <span className="font-medium text-foreground">{label}</span>
        <span className="ml-auto">{status}</span>
      </div>
      <div className="mt-2 text-3xl font-semibold tracking-tight">{formatNumber(value)}</div>
      <p className="text-xs text-muted-foreground">{helper}</p>
      <span className="mt-auto flex items-center gap-0.5 pt-3 text-xs font-medium text-muted-foreground">
        {action}
        <ChevronRight className="size-3.5" />
      </span>
    </>
  );
}
