import {
  applyImport,
  type ImportResult,
  type ImportRow,
  parseBitwardenJSON,
  parseChromeCSV,
} from "@keyfold/vault-core";
import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useLang, useT } from "@/i18n";
import * as vault from "@/vault";
import { useVault } from "@/vault-context";

const copy = {
  fr: {
    title: "Importer dans le coffre",
    intro:
      "CSV Chrome ou export JSON individuel non chiffré de Bitwarden. Le fichier reste sur cet appareil. Seules les fiches sélectionnées sont chiffrées puis envoyées. Les noms existants sont ignorés.",
    file: "Fichier local",
    invalidFile: "Fichier illisible ou format non pris en charge. Vérifiez le format et les en-têtes.",
    empty: "Aucune fiche dans ce fichier.",
    ready: "Prêt",
    partial: "Import partiel",
    partialHint:
      "Les lignes partielles peuvent perdre des champs, les pièces jointes, les clés d’accès ou les règles de connexion. Vérifiez le fichier avant de les sélectionner.",
    duplicate: "Doublon",
    unsupported: "Non pris en charge",
    invalid: "Invalide",
    apply: "Confirmer l’import",
    busy: "Traitement en cours…",
    failed: "Envoi non confirmé",
    pending: "En attente",
    skipped: "Ignoré",
    imported: "Importé",
    retry: "Import interrompu. Synchronisez le coffre puis sélectionnez à nouveau le fichier pour reprendre.",
    again: "Nouvel import",
    row: "Ligne",
    open: "Ouvrir",
    all: "Tout sélectionner sauf les imports partiels",
    none: "Tout désélectionner",
  },
  en: {
    title: "Import into the vault",
    intro:
      "Chrome CSV or an unencrypted individual Bitwarden JSON export. The file stays on this device. Only selected items are encrypted and sent. Existing names are skipped.",
    file: "Local file",
    invalidFile: "Unreadable file or unsupported format. Check the format and column headers.",
    empty: "No items in this file.",
    ready: "Ready",
    partial: "Partial import",
    partialHint:
      "Partial rows may lose fields, attachments, passkeys or login rules. Check the file before selecting them.",
    duplicate: "Duplicate",
    unsupported: "Unsupported",
    invalid: "Invalid",
    apply: "Confirm import",
    busy: "Working…",
    failed: "Unconfirmed",
    pending: "Pending",
    skipped: "Skipped",
    imported: "Imported",
    retry: "Import interrupted. Sync the vault and select the file again to resume.",
    again: "New import",
    row: "Row",
    open: "Open",
    all: "Select all except partial imports",
    none: "Deselect all",
  },
};

export function ImportCard() {
  const { lang } = useLang(),
    t = copy[lang],
    { common, offline, vaultErrors } = useT();
  const { entries, device, loading, checkingConnection, unreadable, synchronize } = useVault();
  const [rows, setRows] = useState<ImportRow[]>([]);
  const [selected, setSelected] = useState(new Set<number>());
  const [results, setResults] = useState<ImportResult[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<"empty" | "invalidFile" | null>(null);
  const active = useRef(false);
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
    };
  }, []);
  const blocked = checkingConnection
    ? common.loading
    : device.offline
      ? offline.onlineOnly
      : unreadable.length
        ? vaultErrors.readOnly
        : "";
  const names = new Set(entries.map((e) => e.item.name));
  const preview = rows.map((row) =>
    row.item && names.has(row.item.name)
      ? { position: row.position, status: "duplicate" as const, item: undefined }
      : row,
  );
  const chosen = new Set(preview.filter((r) => r.item && selected.has(r.position)).map((r) => r.position));

  async function previewFile(file: File) {
    setBusy(true);
    setError(null);
    setResults([]);
    try {
      const ext = file.name.split(".").pop()?.toLowerCase();
      if (ext !== "csv" && ext !== "json") throw Error();
      const text = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
      const items = ext === "csv" ? parseChromeCSV(text) : parseBitwardenJSON(text);
      if (!items.length) setError("empty");
      setRows(items);
      setSelected(
        new Set(items.filter((r) => r.status === "ready" && r.item && !names.has(r.item.name)).map((r) => r.position)),
      );
    } catch {
      setError("invalidFile");
    } finally {
      setBusy(false);
    }
  }

  async function confirm() {
    if (!chosen.size || busy || blocked || loading) return;
    setBusy(true);
    function check() {
      if (!active.current || !vault.isUnlocked() || vault.offlineState().offline) throw Error();
    }
    try {
      const report = await applyImport(preview, chosen, {
        async existing() {
          check();
          const listing = await vault.listItems();
          check();
          if (listing.unreadable.length) throw Error();
          return listing.entries.map((e) => e.item.name);
        },
        async create(item) {
          const write = await vault.prepareItemSave(null, item);
          check();
          return write.write();
        },
      });
      if (active.current) {
        setResults(report);
        setRows([]);
        setSelected(new Set());
        await synchronize();
      }
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card aria-busy={busy}>
      <CardHeader>
        <CardTitle>{t.title}</CardTitle>
        <CardDescription>{t.intro}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {!rows.length && !results.length && (
          <div className="space-y-2">
            <Label htmlFor="import-file">{t.file}</Label>
            <Input
              id="import-file"
              type="file"
              accept=".csv,.json"
              disabled={busy || !!blocked || loading}
              onChange={(event) => {
                const file = event.target.files?.[0];
                event.target.value = "";
                if (file) void previewFile(file);
              }}
            />
          </div>
        )}
        {blocked && <p role="status">{blocked}</p>}
        {error && (
          <p role="alert" className="text-destructive">
            {t[error]}
          </p>
        )}
        {busy && <p role="status">{t.busy}</p>}
        {rows.length > 0 && (
          <>
            {rows.some((r) => r.status === "partial") && <p>{t.partialHint}</p>}
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={() =>
                setSelected(
                  chosen.size ? new Set() : new Set(preview.filter((r) => r.status === "ready").map((r) => r.position)),
                )
              }
            >
              {chosen.size ? t.none : t.all}
            </Button>
            <ul className="max-h-72 space-y-2 overflow-auto p-1">
              {preview.map(({ position, status, item }) => (
                <li key={position} className="flex items-center gap-2">
                  <Checkbox
                    id={`import-${position}`}
                    checked={chosen.has(position)}
                    disabled={busy || !item}
                    onCheckedChange={(value) => {
                      const next = new Set(chosen);
                      if (value === true) next.add(position);
                      else next.delete(position);
                      setSelected(next);
                    }}
                  />
                  <Label htmlFor={`import-${position}`} className="min-w-0 flex-1 break-all">
                    {t.row} {position} {item?.name}
                  </Label>
                  <span className="text-muted-foreground">{t[status]}</span>
                </li>
              ))}
            </ul>
            <div className="flex flex-wrap gap-2">
              <Button type="button" disabled={busy || !!blocked || loading || !chosen.size} onClick={confirm}>
                {t.apply} ({chosen.size}/{rows.length})
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setRows([]);
                  setSelected(new Set());
                }}
              >
                {common.cancel}
              </Button>
            </div>
          </>
        )}
        {results.length > 0 && (
          <>
            <p role="status">
              {Array.from(new Set(results.map((r) => r.status)))
                .map((status) => [t[status], results.filter((r) => r.status === status).length].join(" "))
                .join(" · ")}
            </p>
            {results.some((r) => r.status === "failed") && <p role="alert">{t.retry}</p>}
            <ul className="max-h-72 space-y-2 overflow-auto p-1">
              {results.map((r) => (
                <li key={r.position}>
                  {t.row} {r.position} · {t[r.status]}{" "}
                  {r.id && (
                    <Link className="underline" to={`/personal/vault/${r.id}`}>
                      {t.open}
                    </Link>
                  )}
                </li>
              ))}
            </ul>
            <Button type="button" variant="outline" disabled={busy} onClick={() => setResults([])}>
              {t.again}
            </Button>
          </>
        )}
      </CardContent>
    </Card>
  );
}
