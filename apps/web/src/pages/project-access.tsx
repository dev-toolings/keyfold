import { Copy, Plus, Trash } from "lucide-react";
import { useMemo, useRef, useState } from "react";
import { Link, useLocation } from "react-router";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useToast } from "@/components/ui/toast";
import { useT } from "@/i18n";
import { copyText } from "@/lib/clipboard";
import { useVault } from "@/vault-context";

const prefix = "#kf-project=";
const variableName = z.string().regex(/^[A-Z][A-Z0-9_]{0,95}$/);
const projectSchema = z.strictObject({
  name: z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$/),
  revision: z.string().regex(/^[a-f0-9]{64}$/),
  variables: z
    .array(
      z.strictObject({
        key: variableName,
        file: z
          .string()
          .regex(/^(?:@docker\/local\/)?\.env(?:\.[a-zA-Z0-9_-]+)*$/)
          .refine((file) => !/\.(?:example|sample|template|dist|bak)(?:\.|$)/i.test(file)),
        runtime: z.array(variableName).max(128).optional(),
      }),
    )
    .min(1)
    .max(128),
});

type Project = z.infer<typeof projectSchema>;
type Variable = Project["variables"][number];
type Choice = { id: string; name: string; project: string };

function parseProject(hash: string): Project | null {
  const encoded = hash.slice(prefix.length);
  if (!/^[a-zA-Z0-9_-]{1,65536}$/.test(encoded)) return null;
  try {
    const data = atob(encoded.replaceAll("-", "+").replaceAll("_", "/"));
    const project = projectSchema.parse(JSON.parse(data));
    if (new Set(project.variables.map((v) => v.key)).size !== project.variables.length) return null;
    return project;
  } catch {
    return null;
  }
}

// Suggestions are display hints. Only an explicit selection adds a binding.
function matches(item: Choice, variable: Variable, project: string) {
  if (item.project && item.project.toLowerCase() !== project.toLowerCase()) return false;
  const name = item.name
    .toUpperCase()
    .replace(/[^A-Z0-9]+/g, "_")
    .replace(/_(LOCAL|DEV)$/, "");
  return [variable.key, ...(variable.runtime ?? [])].some((key) => {
    const service = key.replace(/_(API|SECRET)_KEY$/, "");
    return name === key || name === service;
  });
}

function OwnerCommand({ command }: { command: string }) {
  const t = useT().ai;
  const notify = useToast();
  const [busy, setBusy] = useState(false);
  async function copy() {
    setBusy(true);
    try {
      await copyText(command);
      notify("success", t.commandCopied);
    } catch {
      notify("error", t.localProject.copyFailed);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="grid min-w-0 gap-2">
      <pre className="select-all overflow-x-auto rounded-lg bg-muted p-3 font-mono text-xs">
        <code>{command}</code>
      </pre>
      <Button className="justify-self-start" variant="outline" type="button" disabled={busy} onClick={copy} size="sm">
        <Copy aria-hidden="true" />
        {t.copyCommand}
      </Button>
    </div>
  );
}

export function ProjectAccessCard() {
  const t = useT().ai.localProject;
  const { hash } = useLocation();
  const project = useMemo(() => (hash.startsWith(prefix) ? parseProject(hash) : null), [hash]);
  const server = `'${window.location.origin.replaceAll("'", "'\\''")}'`;
  const cli = `kf -server ${server}`;
  return (
    <Card className="min-w-0">
      <CardHeader>
        <CardTitle>
          <h2 className="wrap-anywhere">{project ? t.detected(project.name, project.variables.length) : t.title}</h2>
        </CardTitle>
        <CardDescription>{project ? t.review : t.intro}</CardDescription>
      </CardHeader>
      <CardContent className="grid min-w-0 gap-4">
        {project ? (
          <ProjectBindings key={hash} project={project} cli={cli} />
        ) : (
          <>
            {hash.startsWith(prefix) && (
              <p role="alert" className="text-destructive">
                {t.invalid}
              </p>
            )}
            <OwnerCommand command="kf init" />
            <p className="text-sm wrap-anywhere">{t.folder}</p>
            <p className="text-sm text-muted-foreground">{t.isolation}</p>
            <details className="min-w-0 text-sm">
              <summary className="cursor-pointer rounded-sm font-medium focus-visible:ring-2 focus-visible:ring-ring">
                {t.options}
              </summary>
              <div className="mt-3 grid min-w-0 gap-3">
                <p>{t.server}</p>
                <OwnerCommand command={`export KEYFOLD_SERVER=${server}`} />
                <p>{t.browser}</p>
                <OwnerCommand command={`${cli} project init`} />
                <p className="text-muted-foreground">{t.privacy}</p>
              </div>
            </details>
          </>
        )}
        {hash.startsWith(prefix) && (
          <Button asChild size="sm" variant="ghost" className="justify-self-start">
            <Link to="/personal/ai" replace>
              {t.reset}
            </Link>
          </Button>
        )}
      </CardContent>
    </Card>
  );
}

function ProjectBindings({ project, cli }: { project: Project; cli: string }) {
  const text = useT();
  const t = text.ai.localProject;
  const { entries, loading, error, unreadable } = useVault();
  const [bindings, setBindings] = useState<Map<string, string>>(new Map());
  const [key, setKey] = useState("");
  const [itemId, setItemId] = useState("");
  const variablePicker = useRef<HTMLButtonElement>(null);
  const items = useMemo(
    () =>
      entries
        .flatMap(({ id, item }): Choice[] => {
          if (
            !/^[a-f0-9]{32}$/.test(id) ||
            (item.environment && item.environment !== "local") ||
            !["login", "token", "ssh-passphrase"].includes(item.kind)
          )
            return [];
          return [{ id, name: item.name, project: item.project ?? "" }];
        })
        .sort((a, b) => a.name.localeCompare(b.name)),
    [entries],
  );

  if (loading) return <p role="status">{text.common.loading}</p>;
  if (error || unreadable.length > 0)
    return (
      <p role="alert" className="text-destructive">
        {t.unavailable}
      </p>
    );
  if (items.length === 0) return <p role="status">{t.missing}</p>;

  const available = project.variables.filter((v) => !bindings.has(v.key));
  const variable = available.find((v) => v.key === key);
  const suggestions = variable ? items.filter((entry) => matches(entry, variable, project.name)) : [];
  const suggested = suggestions.length === 1 ? suggestions[0] : null;
  const selected = items.find((entry) => entry.id === itemId);
  const pairs = [...bindings].map(([key, id]) => ({
    variable: project.variables.find((v) => v.key === key),
    item: items.find((entry) => entry.id === id),
  }));
  const valid = pairs.every(({ variable, item }) => variable && item);
  const command = `${cli} project link -scan ${project.revision} ${[...bindings].map(([key, id]) => `${id} ${key}`).join(" ")}`;

  function focusPicker() {
    requestAnimationFrame(() => variablePicker.current?.focus());
  }

  return (
    <>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="grid min-w-0 gap-2">
          <Label htmlFor="project-variable">{t.variable}</Label>
          <Select
            value={key}
            onValueChange={(v) => {
              setKey(v);
              setItemId("");
            }}
            disabled={!available.length}
          >
            <SelectTrigger ref={variablePicker} className="w-full" id="project-variable">
              <SelectValue placeholder={t.chooseVariable} />
            </SelectTrigger>
            <SelectContent position="popper">
              {available.map((v) => (
                <SelectItem key={v.key} value={v.key} className="wrap-anywhere">
                  {v.key}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="grid min-w-0 gap-2">
          <Label htmlFor="project-vault-item">{t.item}</Label>
          <Select value={itemId} onValueChange={setItemId} disabled={!variable}>
            <SelectTrigger className="w-full" id="project-vault-item">
              <SelectValue placeholder={t.chooseItem} />
            </SelectTrigger>
            <SelectContent position="popper">
              {items.map((entry) => (
                <SelectItem key={entry.id} value={entry.id} className="wrap-anywhere">
                  {entry.name}
                  {entry.project && ` (${entry.project})`}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      {variable && (
        <div className="grid gap-2 rounded-lg border p-3 text-sm wrap-anywhere">
          <div>
            {t.destination} <code>{variable.file}</code>
          </div>
          {variable.runtime?.length ? (
            <div>
              {t.usedBy} <code>{variable.runtime.join(", ")}</code>
            </div>
          ) : null}
          {suggested && !selected && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-auto max-w-full justify-self-start py-1 text-left whitespace-normal wrap-anywhere"
              onClick={() => setItemId(suggested.id)}
            >
              {t.suggested} · {suggested.name}
            </Button>
          )}
          <Button
            type="button"
            disabled={!selected}
            className="justify-self-start"
            onClick={() => {
              if (!selected) return;
              setBindings(new Map(bindings).set(variable.key, selected.id));
              setKey("");
              setItemId("");
              focusPicker();
            }}
          >
            <Plus aria-hidden="true" />
            {t.add}
          </Button>
        </div>
      )}
      {bindings.size > 0 && (
        <>
          <div className="grid gap-2">
            <h3 aria-live="polite" className="text-sm font-medium">
              {t.selected(bindings.size)}
            </h3>
            <ul className="divide-y rounded-lg border">
              {pairs.map(
                ({ variable, item }) =>
                  variable && (
                    <li key={variable.key} className="flex items-center justify-between gap-2 p-3">
                      <div className="min-w-0 wrap-anywhere">
                        <p>{item?.name ?? t.missing}</p>
                        <p className="text-xs text-muted-foreground">
                          <code>
                            {variable.file} · {variable.key}
                          </code>
                        </p>
                        <code className="text-xs">kf agent deliver env.{variable.key}</code>
                      </div>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t.remove(variable.key)}
                        onClick={() => {
                          const next = new Map(bindings);
                          next.delete(variable.key);
                          setBindings(next);
                          focusPicker();
                        }}
                      >
                        <Trash aria-hidden="true" />
                      </Button>
                    </li>
                  ),
              )}
            </ul>
          </div>
          {valid && (
            <>
              <p className="text-sm text-muted-foreground">{t.isolation}</p>
              <p>{t.apply}</p>
              <code className="text-xs wrap-anywhere">{cli} unlock</code>
              <OwnerCommand command={command} />
              <p>{t.session}</p>
              <OwnerCommand command={`${cli} project serve`} />
            </>
          )}
        </>
      )}
    </>
  );
}
