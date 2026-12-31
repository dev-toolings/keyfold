import { type Entry, passwordEntries, pwnedCount } from "@keyfold/vault-core";

export async function scanExposures(
  entries: Entry[],
  allowed: () => boolean,
  lookup: (value: string) => Promise<number> = pwnedCount,
) {
  const seen = new Map<string, number>();
  const findings = new Map<string, number>();
  for (const { item, id } of passwordEntries(entries)) {
    if (!allowed()) return null;
    let count = seen.get(item.value);
    if (count === undefined) {
      count = await lookup(item.value);
      seen.set(item.value, count);
    }
    if (count > 0) findings.set(id, count);
  }
  return allowed() ? findings : null;
}
