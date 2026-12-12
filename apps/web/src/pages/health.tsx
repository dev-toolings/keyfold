import { CircleCheck, LoaderCircle, RefreshCw, TriangleExclamationPoint } from "lucide-react";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { Badge } from "@/components/reui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { errorMessage, FILTER_LABELS, formatNumber, formatRelative, formatSize, plural } from "@/lib/labels";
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
  WEAK_BITS,
} from "@/vault";
import { useVault } from "@/vault-context";

/** What each indicator checks, as kf.vaultHealth (MCP) documents it. */
const RULES: Record<Filter, string> = {
  stale: `Non modifiés depuis plus de ${STALE_DAYS} jours`,
  reused: "Même secret qu'un autre élément",
  short: `Mots de passe de moins de ${SHORT_LENGTH} caractères`,
  weak: `Force estimée sous ${WEAK_BITS} bits`,
  no2fa: "Sites sans secret de double authentification",
};

export function HealthPage() {
  const { unreadable, flags } = useVault();
  const [server, setServer] = useState<ServerHealth | null>(null);
  const [inventory, setInventory] = useState<{ listing: Listing | null; files: string[] | null } | null>(null);
  const [checkedAt, setCheckedAt] = useState<Date | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const checkId = useRef(0);

  const check = useCallback(async () => {
    const id = ++checkId.current;
    setBusy(true);
    setError("");
    setInventory(null);
    const [status, items, files] = await Promise.allSettled([health(), listItems(), listAttachmentIds()]);
    if (id !== checkId.current) return;
    setServer(status.status === "fulfilled" ? status.value : null);
    setCheckedAt(status.status === "fulfilled" ? new Date() : null);
    if (status.status === "rejected") setError(errorMessage(status.reason));
    setInventory({
      listing: items.status === "fulfilled" ? items.value : null,
      files: files.status === "fulfilled" ? files.value : null,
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
  const stored = new Set(inventory?.files);
  const complete =
    listing &&
    inventory?.files &&
    unreadableItems.length === 0 &&
    server?.items === decryptedCount &&
    server?.blobs === stored.size;
  const missing = [...referenced].filter((id) => !stored.has(id)).length;
  const unreferenced = [...stored].filter((id) => !referenced.has(id)).length;

  return (
    <>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold tracking-tight">État du système</h2>
          <p className="text-sm text-muted-foreground">
            Serveur, données chiffrées et indicateurs du coffre.
            {checkedAt && ` Dernière réponse du serveur ${formatRelative(checkedAt.toISOString(), new Date())}.`}
          </p>
        </div>
        <Button size="sm" variant="outline" onClick={check} disabled={busy}>
          {busy ? <LoaderCircle className="animate-spin" /> : <RefreshCw />}
          Revérifier
        </Button>
      </div>

      {error && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-destructive">
              <TriangleExclamationPoint className="size-4" />
              Serveur injoignable ou en erreur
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
              {plural(unreadableItems.length, "élément illisible", "éléments illisibles")}
            </CardTitle>
            <CardDescription>
              <code className="font-mono break-all">{unreadableItems.map((id) => `items/${id}.age`).join(", ")}</code>.
              Fichier abîmé, ou format plus récent que cette application. Mettez d'abord Keyfold à jour : un format plus
              récent redevient lisible. Sinon, restaurez une sauvegarde. Supprimer le fichier sur le serveur efface
              l'élément pour de bon. En attendant, le coffre est en lecture seule.
            </CardDescription>
          </CardHeader>
        </Card>
      )}

      <section className="flex flex-col gap-3">
        <h3 className="text-sm font-medium">Serveur</h3>
        {!server && !error ? (
          <div className="grid gap-3 md:grid-cols-3">
            {[0, 1, 2, 3, 4, 5].map((i) => (
              <Skeleton key={i} className="h-28" />
            ))}
          </div>
        ) : (
          server && (
            <div className="grid gap-3 md:grid-cols-3">
              <Kpi
                label="Serveur"
                value={`API ${server.api}`}
                ok
                helper={`En ligne, démarré ${formatRelative(new Date(Date.now() - server.uptime_seconds * 1000).toISOString(), new Date())}`}
              />
              <Kpi
                label="Fichiers chiffrés du coffre"
                value={formatNumber(server.items)}
                ok={Boolean(listing && server.items === decryptedCount)}
                helper={
                  listing
                    ? unreadableItems.length > 0
                      ? `${formatNumber(decryptedCount)} déchiffrés ici, ${plural(unreadableItems.length, "illisible", "illisibles")}. Le détail est en haut de cette page.`
                      : server.items === decryptedCount
                        ? `${plural(listing.entries.length, "élément", "éléments")} et ${plural(listing.projects.length, "fiche projet", "fiches projet")} déchiffrés dans ce navigateur`
                        : "Le total du serveur diffère de l'inventaire. Revérifiez."
                    : busy
                      ? "Lecture de l'inventaire en cours…"
                      : "Impossible de lire l'inventaire des éléments. Revérifiez."
                }
              />
              <Kpi
                label="Pièces jointes"
                value={formatNumber(server.blobs)}
                ok={Boolean(complete && missing === 0 && unreferenced === 0)}
                helper={
                  <>
                    {formatSize(server.blob_bytes)} au total, {formatSize(server.max_blob)} au plus par fichier.{" "}
                    {busy
                      ? "Vérification en cours…"
                      : !complete
                        ? "Vérification incomplète. Les inventaires doivent être lisibles et correspondre aux totaux du serveur."
                        : missing || unreferenced
                          ? `${plural(missing, "pièce jointe manquante", "pièces jointes manquantes")}, ${plural(unreferenced, "fichier sans référence", "fichiers sans référence")}.`
                          : "Toutes les pièces jointes référencées sont présentes. Le contenu est vérifié au téléchargement."}
                  </>
                }
              />
              <Kpi
                label="Espace disque libre"
                value={formatSize(server.free_bytes)}
                ok={server.free_bytes > server.max_blob}
                helper={
                  server.free_bytes > server.max_blob
                    ? "Sur le disque du répertoire de données"
                    : "Moins que la taille maximale d'une pièce jointe"
                }
              />
              <Kpi
                label="Double authentification"
                value={server.totp ? "Active" : "Inactive"}
                ok={server.totp}
                helper={
                  server.totp ? (
                    "Un code est demandé pour télécharger l'identité"
                  ) : (
                    <>
                      L'identité chiffrée se télécharge sans code.{" "}
                      <Link to="/personal/settings" className="underline">
                        L'activer
                      </Link>
                    </>
                  )
                }
              />
              <Kpi
                label="Sessions ouvertes"
                value={formatNumber(server.sessions)}
                ok
                helper="Navigateurs et CLI déverrouillés, celle-ci comprise"
              />
            </div>
          )
        )}
      </section>

      <section className="flex flex-col gap-3">
        <h3 className="text-sm font-medium">Indicateurs du coffre</h3>
        {unreadable.length > 0 && (
          <p className="text-sm text-muted-foreground">
            Calculés sur les éléments lisibles seulement :{" "}
            {plural(unreadable.length, "élément illisible n'est pas compté", "éléments illisibles ne sont pas comptés")}
            .
          </p>
        )}
        <div className="grid gap-3 md:grid-cols-3 lg:grid-cols-5">
          {FILTERS.map((f) => (
            <Link key={f} to={`/personal/vault?filter=${f}`} className="rounded-xl outline-none focus-visible:ring-2">
              <Kpi
                label={FILTER_LABELS[f]}
                value={formatNumber(flags[f].size)}
                ok={flags[f].size === 0}
                helper={RULES[f]}
              />
            </Link>
          ))}
        </div>
      </section>
    </>
  );
}

function Kpi({ label, value, helper, ok }: { label: string; value: string; helper: ReactNode; ok: boolean }) {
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
                <TriangleExclamationPoint />À voir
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
