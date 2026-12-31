import { parse } from "tldts";

function destination(value: string) {
  const url = new URL(value);
  if (url.protocol !== "https:" || url.username || url.password || url.hostname.includes("*"))
    throw Error("Expected HTTPS");
  return url;
}
export function serverOrigin(value: string) {
  const url = destination(value);
  if (url.href !== `${url.origin}/`) throw Error("Expected server origin");
  return url.origin;
}
export type Rule = "domain" | "origin" | "url" | "never";
export function matches(saved: string, active: string, rule: Rule = "origin") {
  try {
    const a = destination(saved),
      b = destination(active);
    if (rule === "domain") {
      if (a.origin === b.origin) return true;
      if (a.port !== b.port) return false;
      const options = { allowPrivateDomains: true, extractHostname: false };
      const first = parse(a.hostname, options),
        second = parse(b.hostname, options);
      return (
        !!first.domain &&
        !!(first.isIcann || first.isPrivate) &&
        !!(second.isIcann || second.isPrivate) &&
        first.domain === second.domain
      );
    }
    return rule === "origin" ? a.origin === b.origin : rule === "url" && a.href === b.href;
  } catch {
    return false;
  }
}

// Imported URI policies are upper bounds. Unsupported pattern matching and
// malformed indexes fail closed, even when the browser opts into domain matching.
export function matchesItem(
  item: { urls?: string[]; fields?: { name: string; value: string }[] },
  active: string,
  rule: Rule,
) {
  const urls = item.urls ?? [];
  const restrictions = new Map<number, Rule>();
  const prefix = "keyfold:uri-match:";
  for (const field of item.fields ?? []) {
    if (!field.name.startsWith(prefix)) continue;
    const raw = field.name.slice(prefix.length),
      index = Number(raw);
    if (
      !Number.isSafeInteger(index) ||
      index < 0 ||
      index >= urls.length ||
      String(index) !== raw ||
      restrictions.has(index)
    )
      return false;
    const policies = new Map<string, Rule>([
      ["0", "domain"],
      ["1", "origin"],
      ["3", "url"],
    ]);
    restrictions.set(index, policies.get(field.value) ?? "never");
  }
  return urls.some((url, index) => {
    if (!matches(url, active, rule)) return false;
    const cap = restrictions.get(index);
    if (cap === "url") return url === active;
    return !cap || matches(url, active, cap);
  });
}

export function saveDecision<T extends { username: string; value: string; allowed: boolean }>(
  candidates: T[],
  username: string,
  password: string,
) {
  const same = candidates.filter((c) => c.username === username);
  if (same.some((c) => !c.allowed)) return "excluded";
  if (same.length > 1) return "ambiguous";
  if (!same.length) return "create";
  return same[0].value === password ? "unchanged" : same[0];
}
