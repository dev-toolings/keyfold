import { Download, Plus, Trash } from "lucide-react";
import { type ComponentProps, type FormEvent, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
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
    const rules: {
      name: string;
      service: string;
      kind: "api";
      method: "GET";
      origin: string;
      path: string;
      ref: string;
      fields: string[];
      approval: boolean;
    }[] = [];
    for (const id of ids) {
      const name = read(`operation-${id}`);
      const service = read(`service-${id}`);
      const origin = read(`origin-${id}`).replace(/\/$/, "");
      const path = read(`path-${id}`);
      const item = read(`item-${id}`);
      const fields = read(`fields-${id}`)
        .split(",")
        .map((field) => field.trim());
      if (
        !URL.canParse(origin) ||
        !/^https:\/\/[^/@?#%\\\s]+$/.test(origin) ||
        new URL(origin).origin !== origin ||
        !/^\/[a-zA-Z0-9._~/:@+$&,;=-]*$/.test(path) ||
        path.includes("//") ||
        path.split("/").some((part) => part === "." || part === "..") ||
        !item ||
        item.startsWith("kf://") ||
        fields.some((field) => !field)
      ) {
        setError(`${t.rule} ${ids.indexOf(id) + 1}. ${t.invalid}`);
        return;
      }
      if (rules.some((rule) => rule.name === name || (rule.service === service && rule.path === path))) {
        setError(t.duplicate);
        return;
      }
      rules.push({
        name,
        service,
        kind: "api",
        method: "GET",
        origin,
        path,
        ref: `kf://${item}/value`,
        fields,
        approval: data.has(`approval-${id}`),
      });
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
                <Field label={t.origin} name={`origin-${id}`} type="url" placeholder="https://api.example.org" />
                <Field label={t.path} name={`path-${id}`} placeholder="/issues/42" />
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
