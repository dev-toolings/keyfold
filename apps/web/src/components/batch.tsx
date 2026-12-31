import { Search } from "lucide-react";
import { useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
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
  const [query, setQuery] = useState("");
  const [clear, setClear] = useState(false);
  const fieldTrigger = useRef<HTMLButtonElement>(null);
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
  const eligible = rows.filter((e) => !e.item.reprompt);
  const filter = query.trim().toLowerCase();
  const visible = filter ? eligible.filter((e) => e.item.name.toLowerCase().includes(filter)) : eligible;
  const selected = new Set(chosen.map((e) => e.id));
  const matching = visible.filter((e) => selected.has(e.id)).length;
  function toggleVisible(checked: boolean) {
    const ids = new Set(visible.map((e) => e.id));
    setChosen(
      checked ? [...chosen, ...visible.filter((e) => !selected.has(e.id))] : chosen.filter((e) => !ids.has(e.id)),
    );
  }
  const busy = stage === "saving";
  const blocked = device.offline || !!unreadable.length || !!device.pending;
  const options = field === "environment" ? ENVIRONMENTS : field === "favorite" ? (["yes", "no"] as const) : null;
  function optionLabel(option: Environment | "yes" | "no") {
    if (option === "yes") return fr ? "Oui" : "Yes";
    if (option === "no") return fr ? "Non" : "No";
    return t.environments[option];
  }
  const clearLabel = fr ? "Effacer" : "Clear";
  const selectedOption = options?.find((option) => option === value);
  const preview = clear ? clearLabel : selectedOption ? optionLabel(selectedOption) : value.trim();
  const placeholder =
    field === "folder" ? (fr ? "Nom du dossier" : "Folder name") : fr ? "Nom du projet" : "Project name";
  const count = fr ? `${chosen.length} sélectionné${chosen.length > 1 ? "s" : ""}` : `${chosen.length} selected`;
  const ready = !blocked && chosen.length > 0 && (clear || !!value.trim());
  const title = fr ? "Modifier en lot" : "Bulk edit";
  const previewTitle = fr ? "Aperçu" : "Preview";
  const search = fr ? "Rechercher par nom" : "Search by name";
  async function apply() {
    if (!ready || busy) return;
    setStage("saving");
    const change: ClassificationChange =
      field === "favorite"
        ? { favorite: value === "yes" || undefined }
        : field === "environment"
          ? { environment: clear ? undefined : (value as Environment) }
          : { [field]: clear ? undefined : value.trim() };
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
          setQuery("");
          setClear(false);
          setField("folder");
          setValue("");
        }
      }}
    >
      <DialogTrigger asChild>
        <Button size="sm" variant="outline" disabled={blocked || !eligible.length}>
          {title}
        </Button>
      </DialogTrigger>
      <DialogContent
        className="flex max-h-[calc(100dvh-2rem)] flex-col gap-3 sm:max-w-xl sm:gap-4"
        showCloseButton={!busy}
      >
        <DialogHeader className="shrink-0 gap-1 pr-8">
          <DialogTitle className="text-lg font-semibold">
            {stage === "select" ? title : stage === "result" ? (fr ? "Résultat" : "Result") : previewTitle}
          </DialogTitle>
          <DialogDescription
            className={
              stage === "select" ? "text-foreground/75 [@media(max-height:450px)]:sr-only" : "text-foreground/75"
            }
          >
            {stage === "select" ? (
              fr ? (
                "Les éléments protégés sont exclus."
              ) : (
                "Protected items are excluded."
              )
            ) : stage === "result" ? (
              <span role="status">{summary}</span>
            ) : (
              count
            )}
          </DialogDescription>
        </DialogHeader>
        <div className="-m-1 flex min-h-0 flex-col gap-4 overflow-y-auto overscroll-contain p-1">
          {stage === "select" ? (
            <>
              <div className="relative flex min-h-44 flex-col rounded-lg border border-input [@media(max-height:450px)]:min-h-64">
                <div className="relative">
                  <Search
                    aria-hidden="true"
                    className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-foreground/60"
                  />
                  <Input
                    type="search"
                    aria-label={search}
                    placeholder={search}
                    autoComplete="off"
                    className="h-10 border-0 pl-9 placeholder:text-foreground/60 pointer-coarse:h-11"
                    value={query}
                    onChange={(event) => setQuery(event.target.value)}
                  />
                </div>
                <div className="flex shrink-0 flex-wrap items-center justify-between gap-x-2 border-y border-input bg-muted/50 px-3">
                  <Label className="min-h-10 cursor-pointer leading-5 pointer-coarse:min-h-11">
                    <Checkbox
                      disabled={!visible.length}
                      checked={matching === 0 ? false : matching === visible.length ? true : "indeterminate"}
                      onCheckedChange={(v) => toggleVisible(v === true)}
                    />
                    {fr ? "Tout sélectionner" : "Select all"}
                    <span className="text-xs text-foreground/70 max-sm:sr-only">({visible.length})</span>
                  </Label>
                  <span role="status" className="text-xs font-medium text-foreground/80 tabular-nums">
                    {filter ? (
                      fr ? (
                        `${chosen.length} au total`
                      ) : (
                        `${chosen.length} total`
                      )
                    ) : (
                      <>
                        <span className="max-sm:sr-only">{count}</span>
                        <span aria-hidden="true" className="sm:hidden">
                          {chosen.length} / {eligible.length}
                        </span>
                      </>
                    )}
                  </span>
                </div>
                <Button
                  variant="outline"
                  className="sr-only focus:not-sr-only focus:absolute focus:inset-x-2 focus:top-12 focus:z-10 focus:h-8 focus:bg-popover"
                  onClick={() => fieldTrigger.current?.focus()}
                >
                  {fr ? "Passer au champ à modifier" : "Skip to field"}
                </Button>
                <div className="h-56 space-y-0.5 overflow-y-auto p-1">
                  {!visible.length && (
                    <p role="status" className="p-3 text-center">
                      {t.search.noItem}
                    </p>
                  )}
                  {visible.map((e) => (
                    <Label
                      key={e.id}
                      className="min-h-9 cursor-pointer rounded-md px-2 py-1.5 leading-5 font-normal hover:bg-accent has-aria-checked:bg-ring/15 pointer-coarse:min-h-11"
                    >
                      <Checkbox
                        checked={selected.has(e.id)}
                        onCheckedChange={(v) =>
                          setChosen((prev) => (v === true ? [...prev, e] : prev.filter((c) => c.id !== e.id)))
                        }
                      />
                      <span className="min-w-0 wrap-anywhere">{e.item.name}</span>
                    </Label>
                  ))}
                </div>
              </div>
              <div className="grid shrink-0 gap-3 sm:grid-cols-[2fr_3fr]">
                <div className="grid min-w-0 gap-1.5">
                  <Label htmlFor="batch-field" className="min-h-5">
                    {fr ? "Champ à modifier" : "Field to edit"}
                  </Label>
                  <Select
                    value={field}
                    onValueChange={(f) => {
                      setField(f);
                      setValue("");
                      setClear(false);
                    }}
                  >
                    <SelectTrigger
                      ref={fieldTrigger}
                      id="batch-field"
                      className="w-full data-[size=default]:h-9 pointer-coarse:data-[size=default]:h-11"
                    >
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
                </div>
                <div className="grid min-w-0 gap-1.5">
                  <div className="flex min-h-5 flex-wrap items-center justify-between gap-2">
                    <Label htmlFor="batch-value">{fr ? "Nouvelle valeur" : "New value"}</Label>
                    {field !== "favorite" && (
                      <Label className="-my-2 flex min-h-9 cursor-pointer text-xs">
                        <Checkbox checked={clear} onCheckedChange={(v) => setClear(v === true)} />
                        {clearLabel}
                      </Label>
                    )}
                  </div>
                  {options ? (
                    <Select disabled={clear} value={clear ? "" : value} onValueChange={setValue}>
                      <SelectTrigger
                        id="batch-value"
                        className="w-full data-[size=default]:h-9 pointer-coarse:data-[size=default]:h-11"
                      >
                        <SelectValue placeholder={clear ? clearLabel : fr ? "Choisir…" : "Choose…"} />
                      </SelectTrigger>
                      <SelectContent>
                        {options.map((v) => (
                          <SelectItem key={v} value={v}>
                            {optionLabel(v)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  ) : (
                    <Input
                      id="batch-value"
                      className="h-9 placeholder:text-foreground/60 pointer-coarse:h-11"
                      autoComplete="off"
                      disabled={clear}
                      value={clear ? "" : value}
                      placeholder={clear ? clearLabel : placeholder}
                      onChange={(e) => setValue(e.target.value)}
                    />
                  )}
                </div>
              </div>
            </>
          ) : (
            chosen.length > 0 && (
              <>
                <p className="rounded-lg bg-muted px-3 py-2 wrap-anywhere">
                  <span className="text-foreground/75">{labels[field as keyof typeof labels]} → </span>
                  <strong className={clear ? "text-destructive" : undefined}>{preview}</strong>
                </p>
                <ul className="divide-y divide-input rounded-lg border border-input text-sm">
                  {chosen.map((e) => (
                    <li className="px-3 py-2 wrap-anywhere" key={e.id}>
                      {e.item.name}
                    </li>
                  ))}
                </ul>
              </>
            )
          )}
        </div>
        <DialogFooter className="shrink-0 flex-row flex-wrap justify-end border-input py-3 pointer-coarse:*:min-h-11">
          <Button
            variant="outline"
            disabled={busy}
            onClick={() => (stage === "confirm" ? setStage("select") : setOpen(false))}
          >
            {stage === "confirm" ? (fr ? "Retour" : "Back") : stage === "select" ? t.common.cancel : t.common.close}
          </Button>
          {stage === "select" ? (
            <Button disabled={!ready} onClick={() => setStage("confirm")}>
              {previewTitle}
            </Button>
          ) : (
            chosen.length > 0 && (
              <Button variant={clear ? "destructive" : "default"} disabled={busy || !ready} onClick={apply}>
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
