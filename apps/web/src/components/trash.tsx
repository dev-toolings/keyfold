import { useState } from "react";
import {
  AlertDialog,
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
import { useLang, useT } from "@/i18n";
import { errorMessage, formatDate } from "@/lib/labels";
import { type TrashRow, trash } from "@/vault";
import { useVault } from "@/vault-context";

const labels = {
  fr: {
    title: "Corbeille",
    detail: "Les éléments supprimés restent disponibles pendant 30 jours.",
    show: "Afficher la corbeille",
    refresh: "Actualiser",
    empty: "La corbeille est vide.",
    restore: "Restaurer",
    purge: "Supprimer définitivement",
    confirm: "Vous ne pourrez plus restaurer cet élément depuis la corbeille.",
    expires: "Expiration",
    unreadable: "Élément illisible",
    pending: "Synchronisez les modifications en attente avant de continuer.",
    restored: "Élément restauré.",
    purged: "Élément supprimé définitivement.",
  },
  en: {
    title: "Trash",
    detail: "Deleted items remain available for 30 days.",
    show: "Show trash",
    refresh: "Refresh",
    empty: "Trash is empty.",
    restore: "Restore",
    purge: "Delete permanently",
    confirm: "You will no longer be able to restore this item from Trash.",
    expires: "Expires",
    unreadable: "Unreadable item",
    pending: "Sync pending changes before continuing.",
    restored: "Item restored.",
    purged: "Item deleted permanently.",
  },
};

export function Trash() {
  const { lang } = useLang();
  const text = labels[lang];
  const { common, offline } = useT();
  const { device, synchronize, loading, checkingConnection } = useVault();
  const [rows, setRows] = useState<TrashRow[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const [confirm, setConfirm] = useState<string | null>(null);
  const waiting = loading || checkingConnection;
  const blocked = waiting || device.offline || device.pending > 0;
  async function run(row?: TrashRow, permanent = false) {
    if (busy || blocked) return;
    setBusy(true);
    setError("");
    setStatus("");
    setConfirm(null);
    try {
      if (row) {
        if (permanent) await trash.purge(row);
        else await trash.restore(row);
        setRows((current) => current?.filter((r) => r.id !== row.id) ?? null);
        setStatus(permanent ? text.purged : text.restored);
        if (!permanent) await synchronize();
      } else setRows(await trash.list());
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle>{text.title}</CardTitle>
        <CardDescription>{text.detail}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3" aria-busy={busy || waiting}>
        <Button type="button" variant="outline" disabled={busy || blocked} onClick={() => void run()}>
          {rows ? text.refresh : text.show}
        </Button>
        {blocked ? (
          <p role="status">{waiting ? common.loading : device.offline ? offline.onlineOnly : text.pending}</p>
        ) : (
          <>
            {error && (
              <p role="alert" className="text-sm text-destructive wrap-anywhere">
                {error}
              </p>
            )}
            <p role="status" className="text-sm">
              {status || (rows?.length === 0 ? text.empty : "")}
            </p>
            {rows?.map((row) => {
              const name = row.name ?? `${text.unreadable} (${row.id})`;
              return (
                <div key={row.version} className="flex flex-wrap items-center gap-2 border-t pt-3">
                  <div className="min-w-0 flex-1 basis-44 wrap-anywhere">
                    <p className="text-sm font-medium">{name}</p>
                    <p className="text-muted-foreground text-xs">
                      {text.expires} · {formatDate(row.expires)}
                    </p>
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={busy || row.name === null}
                    onClick={() => void run(row)}
                  >
                    {text.restore}
                  </Button>
                  <AlertDialog
                    open={confirm === row.version}
                    onOpenChange={(open) => setConfirm(open ? row.version : null)}
                  >
                    <AlertDialogTrigger asChild>
                      <Button type="button" variant="destructive" size="sm" disabled={busy}>
                        {text.purge}
                      </Button>
                    </AlertDialogTrigger>
                    <AlertDialogContent>
                      <AlertDialogHeader>
                        <AlertDialogTitle>{text.purge}</AlertDialogTitle>
                        <AlertDialogDescription className="wrap-anywhere">
                          {name} · {text.confirm}
                        </AlertDialogDescription>
                      </AlertDialogHeader>
                      <AlertDialogFooter>
                        <AlertDialogCancel>{common.cancel}</AlertDialogCancel>
                        <Button type="button" disabled={busy} variant="destructive" onClick={() => void run(row, true)}>
                          {text.purge}
                        </Button>
                      </AlertDialogFooter>
                    </AlertDialogContent>
                  </AlertDialog>
                </div>
              );
            })}
          </>
        )}
      </CardContent>
    </Card>
  );
}
