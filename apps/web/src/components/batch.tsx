import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useT } from "@/i18n";
import { applyBatch, type ClassificationChange } from "@/lib/batch";
import { ENVIRONMENTS, type Entry, type Environment, listItems, offlineState, saveItem } from "@/vault";
import { useVault } from "@/vault-context";

export function Batch({ rows }: { rows: Entry[] }) {
  const t = useT(),
    fr = t.locale === "fr-FR";
  const { device, unreadable, synchronize } = useVault();
  const [chosen, setChosen] = useState<Entry[]>([]);
  const [stage, setStage] = useState<"select" | "confirm" | "saving" | "result">("select");
  const [field, setField] = useState("folder");
  const [value, setValue] = useState("");
  const [summary, setSummary] = useState("");
  const [open, setOpen] = useState(false);
  const labels = {
    folder: t.item.folder,
    project: t.classification.project,
    environment: t.common.environment,
    favorite: t.common.favorite,
  };
  const visible = rows.filter((e) => !e.item.reprompt);
  const busy = stage === "saving";
  const blocked = device.offline || !!unreadable.length || !!device.pending;
  const options = field === "environment" ? ENVIRONMENTS : field === "favorite" ? ["yes", "no"] : null;
  const preview =
    field === "favorite"
      ? value === "yes"
        ? fr
          ? "Oui"
          : "Yes"
        : fr
          ? "Non"
          : "No"
      : value.trim() || (fr ? "Effacer" : "Clear");
  async function apply() {
    if (blocked || busy) return;
    setStage("saving");
    const change: ClassificationChange =
      field === "favorite"
        ? { favorite: value === "yes" || undefined }
        : field === "environment"
          ? { environment: (value || undefined) as Environment | undefined }
          : { [field]: value.trim() || undefined };
    try {
      const fresh = await listItems();
      if (fresh.unreadable.length || offlineState().offline || offlineState().pending) throw new Error();
      const { failed, saved, skipped } = await applyBatch(chosen, fresh.entries, change, saveItem);
      setChosen(failed);
      setSummary(
        fr
          ? `${saved} modifiés, ${skipped} inchangés, ${failed.length} à vérifier. Actualisez la sélection en cas de conflit.`
          : `${saved} updated, ${skipped} unchanged, ${failed.length} to review. Refresh the selection after a conflict.`,
      );
      await synchronize();
    } catch {
      setSummary(
        fr
          ? "Synchronisation impossible. Vérifiez le coffre avant de réessayer."
          : "Sync failed. Check the vault before retrying.",
      );
    } finally {
      setStage("result");
    }
  }
  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!busy) {
          setOpen(v);
          setStage("select");
          setChosen([]);
          setValue("");
        }
      }}
    >
      <DialogTrigger asChild>
        <Button size="sm" variant="outline" disabled={blocked || !visible.length}>
          {fr ? "Modifier en lot" : "Bulk edit"}
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[90dvh] overflow-y-auto" showCloseButton={!busy}>
        <DialogTitle>
          {fr ? "Modifier la sélection" : "Edit selection"} ({chosen.length})
        </DialogTitle>
        <DialogDescription>
          {fr
            ? "Les éléments protégés sont exclus. Un champ vide efface la valeur sélectionnée."
            : "Protected items are excluded. An empty field clears the selected value."}
        </DialogDescription>
        {stage === "select" ? (
          <>
            <Label>
              <Checkbox
                checked={visible.length > 0 && chosen.length === visible.length}
                onCheckedChange={(v) => setChosen(v === true ? visible : [])}
              />
              {fr ? "Tous les résultats visibles" : "All visible results"}
            </Label>
            <div className="grid gap-3 max-h-56 overflow-y-auto p-1">
              {visible.map((e) => (
                <Label key={e.id} className="wrap-anywhere">
                  <Checkbox
                    checked={chosen.some((c) => c.id === e.id)}
                    onCheckedChange={(v) =>
                      setChosen((prev) => (v === true ? [...prev, e] : prev.filter((c) => c.id !== e.id)))
                    }
                  />
                  {e.item.name}
                </Label>
              ))}
            </div>
            <Select
              value={field}
              onValueChange={(f) => {
                setField(f);
                setValue("");
              }}
            >
              <SelectTrigger aria-label={fr ? "Champ" : "Field"}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {Object.entries(labels).map(([k, v]) => (
                  <SelectItem key={k} value={k}>
                    {v}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {options ? (
              <Select value={value || "clear"} onValueChange={(v) => setValue(v === "clear" ? "" : v)}>
                <SelectTrigger aria-label={t.item.value}>
                  <SelectValue placeholder={t.item.value} />
                </SelectTrigger>
                <SelectContent>
                  {field === "environment" && <SelectItem value="clear">{fr ? "Effacer" : "Clear"}</SelectItem>}
                  {options.map((v) => (
                    <SelectItem key={v} value={v}>
                      {v === "yes" ? (fr ? "Oui" : "Yes") : v === "no" ? (fr ? "Non" : "No") : v}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <Input aria-label={t.item.value} value={value} onChange={(e) => setValue(e.target.value)} />
            )}
          </>
        ) : (
          <>
            {stage === "result" && <p role="status">{summary}</p>}
            {chosen.length > 0 && (
              <>
                <strong className="wrap-anywhere">
                  {labels[field as keyof typeof labels]} → {preview}
                </strong>
                <ul className="max-h-56 overflow-y-auto text-sm">
                  {chosen.map((e) => (
                    <li className="wrap-anywhere" key={e.id}>
                      {e.item.name}
                    </li>
                  ))}
                </ul>
              </>
            )}
          </>
        )}
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={() => setOpen(false)}>
            {t.common.close}
          </Button>
          {stage === "select" ? (
            <Button
              disabled={blocked || !chosen.length || (field === "favorite" && !value)}
              onClick={() => setStage("confirm")}
            >
              {fr ? "Aperçu" : "Preview"}
            </Button>
          ) : (
            chosen.length > 0 && (
              <Button disabled={busy || blocked} onClick={apply}>
                {busy
                  ? t.common.loading
                  : stage === "result"
                    ? fr
                      ? "Réessayer les échecs"
                      : "Retry failed"
                    : fr
                      ? "Confirmer"
                      : "Confirm"}
              </Button>
            )
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
