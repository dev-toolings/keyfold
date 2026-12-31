import type { Entry } from "@keyfold/vault-core";

export function addressStatus(value: string) {
  try {
    const { protocol, hostname } = new URL(value);
    if (protocol === "https:") return "secure";
    if (protocol !== "http:") return "other";
    if (
      hostname === "localhost" ||
      hostname.endsWith(".localhost") ||
      hostname.endsWith(".local") ||
      hostname === "[::1]" ||
      (hostname.startsWith("127.") && /^\d+(\.\d+){3}$/.test(hostname))
    )
      return "local";
    return "http";
  } catch {
    return "invalid";
  }
}
export function insecureEntries(entries: Entry[]) {
  return entries.filter(
    ({ item }) => !item.archived && item.kind === "login" && item.urls?.some((url) => addressStatus(url) === "http"),
  );
}

export type Directory = { date: string; hosts: Set<string> };
export function readDirectory(input: string): Directory {
  const { date, domains } = JSON.parse(input);
  if (
    typeof date !== "string" ||
    !/^\d{4}-\d{2}-\d{2}$/.test(date) ||
    !Number.isFinite(Date.parse(date)) ||
    Date.parse(date) > Date.now() ||
    !Array.isArray(domains) ||
    !domains.every(
      (domain) =>
        typeof domain === "string" &&
        /^[a-z0-9.-]+$/i.test(domain) &&
        domain.includes(".") &&
        new URL(`https://${domain}`).hostname === domain.toLowerCase(),
    )
  )
    throw new Error("Invalid directory");
  return { date, hosts: new Set(domains.map((domain) => domain.toLowerCase())) };
}
export function upgradeCandidates(entries: Entry[], directory: Directory) {
  return entries.filter(
    ({ item }) =>
      !item.archived &&
      item.kind === "login" &&
      !item.passkeys?.length &&
      item.urls?.some((value) => {
        try {
          const url = new URL(value);
          return url.protocol === "https:" && directory.hosts.has(url.hostname);
        } catch {
          return false;
        }
      }),
  );
}
