import { CircleCheck, LoaderCircle, RefreshCw, TriangleExclamationPoint } from "lucide-react";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { Badge } from "@/components/reui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { MetricSkeleton } from "@/components/ui/skeleton";
import { useT } from "@/i18n";
import { errorMessage, formatNumber, formatRelative, formatSize } from "@/lib/labels";
import {
  FILTERS,
  type Filter,
  health,
  type Listing,
  listAttachmentIds,
  listItems,
  type ServerHealth,
  SHORT_LENGTH,
  STALE_DAYS,
  trash,
  WEAK_BITS,
} from "@/vault";
import { useVault } from "@/vault-context";

export function HealthPage() {
  const t = useT();
  const { unreadable, flags, loading, hasListing, error: vaultError } = useVault();
  const rules: Record<Filter, string> = {
    stale: t.health.rules.stale(STALE_DAYS),
    reused: t.health.rules.reused,
    short: t.health.rules.short(SHORT_LENGTH),
    weak: t.health.rules.weak(WEAK_BITS),
    no2fa: t.health.rules.no2fa,
  };
  const [server, setServer] = useState<ServerHealth | null>(null);
  const [inventory, setInventory] = useState<{
    listing: Listing | null;
    files: string[] | null;
    retained: string[] | null;
  } | null>(null);
  const [checkedAt, setCheckedAt] = useState<Date | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const checkId = useRef(0);

  const check = useCallback(async () => {
    const id = ++checkId.current;
    setBusy(true);
    setError("");
    setInventory(null);
    const [status, items, files, retained] = await Promise.allSettled([
      health(),
      listItems(),
      listAttachmentIds(),
      trash.attachmentIds(),
    ]);
    if (id !== checkId.current) return;
    setServer(status.status === "fulfilled" ? status.value : null);
    setCheckedAt(status.status === "fulfilled" ? new Date() : null);
    if (status.status === "rejected") setError(errorMessage(status.reason));
    setInventory({
      listing: items.status === "fulfilled" ? items.value : null,
      files: files.status === "fulfilled" ? files.value : null,
      retained: retained.status === "fulfilled" ? retained.value : null,
    });
    setBusy(false);
  }, []);
  useEffect(() => {
    void check();
    return () => {
      checkId.current++;
    };
  }, [check]);

  const listing = inventory?.listing;
  const unreadableItems = listing?.unreadable ?? [];
  const decryptedCount = listing ? listing.entries.length + listing.projects.length : 0;
  const referenced = new Set(listing?.entries.flatMap(({ item }) => item.attachments?.map(({ id }) => id) ?? []));
  for (const id of inventory?.retained ?? []) referenced.add(id);
  const stored = new Set(inventory?.files);
  const complete =
    listing &&
    inventory?.files &&
    inventory.retained &&
    unreadableItems.length === 0 &&
    server?.items === decryptedCount &&
    server?.blobs === stored.size;
  const missing = [...referenced].filter((id) => !stored.has(id)).length;
  const unreferenced = [...stored].filter((id) => !referenced.has(id)).length;

  return (
    <>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold tracking-tight">{t.pages.health.title}</h2>
          <p className="text-sm text-muted-foreground">
            {t.health.subtitle}
            {checkedAt && ` ${t.health.lastAnswer(formatRelative(checkedAt.toISOString(), new Date()))}`}
          </p>
        </div>
        <Button size="sm" variant="outline" onClick={check} disabled={busy}>
          {busy ? <LoaderCircle className="animate-spin" /> : <RefreshCw />}
          {t.health.recheck}
        </Button>
      </div>

      {error && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-destructive">
              <TriangleExclamationPoint className="size-4" />
              {t.health.serverError}
            </CardTitle>
            <CardDescription>{error}</CardDescription>
          </CardHeader>
        </Card>
      )}

      {unreadableItems.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <TriangleExclamationPoint className="size-4" aria-hidden="true" />
              {t.health.unreadableItems(unreadableItems.length)}
            </CardTitle>
            <CardDescription>
              <code className="font-mono break-all">{unreadableItems.map((id) => `items/${id}.age`).join(", ")}</code>.{" "}
              {t.health.unreadableText}
            </CardDescription>
          </CardHeader>
        </Card>
      )}

      <section className="flex flex-col gap-3">
        <h3 className="text-sm font-medium">{t.health.server}</h3>
        {!inventory && !error ? (
          <div className="grid gap-3 md:grid-cols-3" role="status" aria-label={t.health.checking}>
            {[
              t.health.server,
              t.health.encryptedFiles,
              t.common.attachments,
              t.health.freeSpace,
              t.common.twoFactor,
              t.health.sessions,
            ].map((label) => (
              <Card key={label}>
                <CardContent>
                  <MetricSkeleton label={label} />
                </CardContent>
              </Card>
            ))}
          </div>
        ) : (
          server && (
            <div className="grid gap-3 md:grid-cols-3">
              <Kpi
                label={t.health.server}
                value={`API ${server.api}`}
                ok
                helper={t.health.online(
                  formatRelative(new Date(Date.now() - server.uptime_seconds * 1000).toISOString(), new Date()),
                )}
              />
              <Kpi
                label={t.health.encryptedFiles}
                value={formatNumber(server.items)}
                ok={Boolean(listing && server.items === decryptedCount)}
                helper={
                  listing
                    ? unreadableItems.length > 0
                      ? t.health.decryptedWithUnreadable(decryptedCount, unreadableItems.length)
                      : server.items === decryptedCount
                        ? t.health.decryptedHere(listing.entries.length, listing.projects.length)
                        : t.health.totalDiffers
                    : busy
                      ? t.health.readingInventory
                      : t.health.inventoryUnreadable
                }
              />
              <Kpi
                label={t.common.attachments}
                value={formatNumber(server.blobs)}
                ok={Boolean(complete && missing === 0 && unreferenced === 0)}
                helper={
                  <>
                    {t.health.attachmentSizes(formatSize(server.blob_bytes), formatSize(server.max_blob))}{" "}
                    {busy
                      ? t.health.checking
                      : !complete
                        ? t.health.checkIncomplete
                        : missing || unreferenced
                          ? t.health.attachmentGaps(missing, unreferenced)
                          : t.health.attachmentsOk}
                  </>
                }
              />
              <Kpi
                label={t.health.freeSpace}
                value={formatSize(server.free_bytes)}
                ok={server.free_bytes > server.max_blob}
                helper={server.free_bytes > server.max_blob ? t.health.onDataDisk : t.health.lessThanMaxBlob}
              />
              <Kpi
                label={t.common.twoFactor}
                value={server.totp ? t.common.on : t.common.off}
                ok={server.totp}
                helper={
                  server.totp ? (
                    t.health.codeRequired
                  ) : (
                    <>
                      {t.health.noCode}{" "}
                      <Link to="/personal/settings?section=authentication" className="underline">
                        {t.health.enableIt}
                      </Link>
                    </>
                  )
                }
              />
              <Kpi
                label={t.health.sessions}
                value={formatNumber(server.sessions)}
                ok
                helper={t.health.sessionsHelper}
              />
            </div>
          )
        )}
      </section>

      <section className="flex flex-col gap-3">
        <h3 className="text-sm font-medium">{t.health.indicators}</h3>
        {unreadable.length > 0 && (
          <p className="text-sm text-muted-foreground">{t.health.readableOnly(unreadable.length)}</p>
        )}
        {!hasListing && !loading && (
          <p role="alert" className="text-sm text-destructive">
            {vaultError || t.health.inventoryUnreadable}
          </p>
        )}
        <div className="grid gap-3 md:grid-cols-3 lg:grid-cols-5" aria-busy={loading}>
          {loading && (
            <span role="status" className="sr-only">
              {t.unlock.loadingVault}
            </span>
          )}
          {loading &&
            FILTERS.map((f) => (
              <Card key={f}>
                <CardContent>
                  <MetricSkeleton label={t.filters[f]} />
                </CardContent>
              </Card>
            ))}
          {hasListing &&
            FILTERS.map((f) => (
              <Link key={f} to={`/personal/vault?filter=${f}`} className="rounded-xl outline-none focus-visible:ring-2">
                <Kpi
                  label={t.filters[f]}
                  value={formatNumber(flags[f].size)}
                  ok={flags[f].size === 0}
                  helper={rules[f]}
                />
              </Link>
            ))}
        </div>
      </section>
    </>
  );
}

function Kpi({ label, value, helper, ok }: { label: string; value: string; helper: ReactNode; ok: boolean }) {
  const t = useT();
  return (
    <Card className="h-full gap-2 py-4">
      <CardHeader className="px-4">
        <CardDescription className="flex items-center gap-2">
          <span className="font-medium text-foreground">{label}</span>
          <span className="ml-auto">
            {ok ? (
              <Badge variant="success-light" size="sm">
                <CircleCheck />
                OK
              </Badge>
            ) : (
              <Badge variant="warning-light" size="sm">
                <TriangleExclamationPoint />
                {t.health.toCheck}
              </Badge>
            )}
          </span>
        </CardDescription>
        <CardTitle className="text-2xl font-semibold tracking-tight">{value}</CardTitle>
      </CardHeader>
      <CardContent className="px-4 text-xs text-muted-foreground">{helper}</CardContent>
    </Card>
  );
}
