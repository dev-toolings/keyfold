import { Download, Plus, Trash } from "lucide-react";
import { type ComponentProps, type FormEvent, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { useToast } from "@/components/ui/toast";
import { useT } from "@/i18n";

function Field({ label, name, ...props }: ComponentProps<"input"> & { label: string; name: string }) {
  return (
    <div className="grid min-w-0 gap-2">
      <Label htmlFor={name}>{label}</Label>
      <Input id={name} name={name} required {...props} />
    </div>
  );
}

function RuleTarget({ id }: { id: number }) {
  const t = useT().ai.agentProfile;
  const [kind, setKind] = useState("api");
  return (
    <>
      <div className="grid gap-2 sm:col-span-2">
        <Label htmlFor={`kind-${id}`}>{t.kind}</Label>
        <Select value={kind} onValueChange={setKind}>
          <SelectTrigger id={`kind-${id}`}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="api">GET</SelectItem>
            <SelectItem value="mcp">MCP</SelectItem>
          </SelectContent>
        </Select>
      </div>
      {kind === "api" ? (
        <>
          <Field label={t.origin} name={`origin-${id}`} type="url" placeholder="https://api.example.org" />
          <Field label={t.path} name={`path-${id}`} placeholder="/issues/42" />
        </>
      ) : (
        <>
          <Field
            key="endpoint"
            label={t.endpoint}
            name={`endpoint-${id}`}
            type="url"
            placeholder="https://api.example.org/mcp"
          />
          <Field key="tool" label={t.tool} name={`tool-${id}`} placeholder="get_issue" />
          <div className="grid gap-2 sm:col-span-2">
            <Label htmlFor={`arguments-${id}`}>{t.arguments}</Label>
            <Textarea
              id={`arguments-${id}`}
              name={`arguments-${id}`}
              required
              defaultValue="{}"
              spellCheck={false}
              className="font-mono"
            />
            <p className="text-sm text-muted-foreground">{t.public}</p>
          </div>
        </>
      )}
    </>
  );
}

function parseArguments(raw: string): Record<string, unknown> | null {
  try {
    const value = JSON.parse(raw, (_, v) => {
      if (typeof v === "number" && (!Number.isFinite(v) || (Number.isInteger(v) && !Number.isSafeInteger(v))))
        throw new Error();
      // Keep duplicate detection independent of the order of object keys.
      return v && typeof v === "object" && !Array.isArray(v)
        ? Object.fromEntries(
            Object.keys(v)
              .sort()
              .map((key) => [key, v[key]]),
          )
        : v;
    });
    return value && typeof value === "object" && !Array.isArray(value) ? value : null;
  } catch {
    return null;
  }
}

export function AgentProfileCard() {
  const t = useT().ai.agentProfile;
  const notify = useToast();
  const [ids, setIds] = useState([1]);
  const next = useRef(2);
  const add = useRef<HTMLButtonElement>(null);
  const [error, setError] = useState("");
  const identifier = { pattern: String.raw`[a-zA-Z0-9][a-zA-Z0-9._\-]{0,127}`, maxLength: 128, title: t.identifier };

  function download(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const read = (key: string) => String(data.get(key) ?? "").trim();
    const rules = [];
    const operations = new Set<string>();
    const routes = new Set<string>();
    for (const id of ids) {
      const name = read(`operation-${id}`);
      const service = read(`service-${id}`);
      const mcp = data.has(`tool-${id}`);
      const endpoint = read(`endpoint-${id}`);
      const origin = mcp ? endpoint : read(`origin-${id}`).replace(/\/$/, "");
      const base = mcp && URL.canParse(origin) ? new URL(origin).origin : origin;
      const path = mcp ? origin.slice(base.length) || "/" : read(`path-${id}`);
      const item = read(`item-${id}`);
      const fields = read(`fields-${id}`)
        .split(",")
        .map((field) => field.trim());
      if (
        !URL.canParse(origin) ||
        !origin.startsWith(base) ||
        !/^https:\/\/[^/@?#%\\\s]+$/.test(base) ||
        new URL(origin).origin !== base ||
        !/^\/[a-zA-Z0-9._~/:@+$&,;=-]*$/.test(path) ||
        path.includes("//") ||
        path.split("/").some((part) => part === "." || part === "..") ||
        !item ||
        item.startsWith("kf://") ||
        fields.some((field) => !field)
      ) {
        setError(`${t.rule} ${ids.indexOf(id) + 1}. ${mcp ? t.invalidMcp : t.invalid}`);
        return;
      }
      const common = { name, service, origin, ref: `kf://${item}/value`, fields, approval: data.has(`approval-${id}`) };
      let route: string;
      if (mcp) {
        const tool = read(`tool-${id}`);
        const args = parseArguments(read(`arguments-${id}`));
        if (!tool || !args) {
          setError(`${t.rule} ${ids.indexOf(id) + 1}. ${t.invalidArgs}`);
          return;
        }
        route = JSON.stringify([service, tool, args]);
        rules.push({ ...common, kind: "mcp", catalog: "mcp", tool, arguments: args });
      } else {
        route = JSON.stringify([service, path]);
        rules.push({ ...common, kind: "api", method: "GET", path });
      }
      if (operations.has(name) || routes.has(route)) {
        setError(t.duplicate);
        return;
      }
      operations.add(name);
      routes.add(route);
    }
    const profile = {
      name: read("profile"),
      ttlSeconds: Number(read("ttlSeconds")),
      maxCalls: Number(read("maxCalls")),
      rules,
    };
    try {
      const blob = new Blob([JSON.stringify(profile, null, 2)], { type: "application/json" });
      const link = document.createElement("a");
      link.href = URL.createObjectURL(blob);
      link.download = "agent-profile.json";
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
      link.click();
      notify("success", t.started);
    } catch {
      setError(t.failed);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>{t.title}</h2>
        </CardTitle>
        <CardDescription>{t.intro}</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        <form autoComplete="off" className="grid gap-4" onSubmit={download} onInput={() => setError("")}>
          <div className="grid gap-3 sm:grid-cols-3">
            <Field label={t.profile} name="profile" placeholder="project" {...identifier} />
            <Field label={t.ttl} name="ttlSeconds" type="number" min={1} max={9223372036} defaultValue={900} />
            <Field
              label={t.calls}
              name="maxCalls"
              type="number"
              min={1}
              max={Number.MAX_SAFE_INTEGER}
              defaultValue={20}
            />
          </div>
          {ids.map((id, index) => (
            <fieldset key={id} className="grid min-w-0 gap-3 rounded-lg border p-3">
              <legend className="px-1 text-sm font-medium">
                {t.rule} {index + 1}
              </legend>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t.name} name={`operation-${id}`} placeholder="read-issue" {...identifier} />
                <Field label={t.service} name={`service-${id}`} placeholder="tracker" {...identifier} />
                <RuleTarget id={id} />
                <Field label={t.item} name={`item-${id}`} placeholder="tracker.token" />
                <Field label={t.fields} name={`fields-${id}`} placeholder="id, state" />
              </div>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <Label htmlFor={`approval-${id}`}>
                  <Checkbox id={`approval-${id}`} name={`approval-${id}`} defaultChecked />
                  {t.approval}
                </Label>
                {ids.length > 1 && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    aria-label={`${t.remove} ${index + 1}`}
                    onClick={() => {
                      if (!window.confirm(t.confirm)) return;
                      setError("");
                      setIds(ids.filter((key) => key !== id));
                      add.current?.focus();
                    }}
                  >
                    <Trash aria-hidden="true" />
                    {t.remove}
                  </Button>
                )}
              </div>
            </fieldset>
          ))}
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          <div className="flex flex-wrap gap-2">
            <Button
              ref={add}
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                const id = next.current++;
                setIds([...ids, id]);
                requestAnimationFrame(() => document.getElementById(`operation-${id}`)?.focus());
              }}
            >
              <Plus aria-hidden="true" />
              {t.add}
            </Button>
            <Button type="submit" size="sm">
              <Download aria-hidden="true" />
              {t.download}
            </Button>
          </div>
        </form>
        <p className="text-sm text-muted-foreground">{t.local}</p>
        <pre className="overflow-x-auto rounded-lg bg-muted p-3 font-mono text-xs">
          <code>{"chmod 600 agent-profile.json\nkf agent serve -profile agent-profile.json"}</code>
        </pre>
        <p className="text-sm text-muted-foreground">{t.boundary}</p>
        <pre className="overflow-x-auto rounded-lg bg-muted p-3 font-mono text-xs">
          <code>kf agent console ID</code>
        </pre>
      </CardContent>
    </Card>
  );
}
