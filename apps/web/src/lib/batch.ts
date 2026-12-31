import type { Entry, Item } from "@keyfold/vault-core";

export type ClassificationChange = Partial<Pick<Item, "project" | "folder" | "environment" | "favorite">>;
export async function applyBatch(
  selected: Entry[],
  fresh: Entry[],
  change: ClassificationChange,
  write: (entry: Entry, item: Item) => Promise<unknown>,
) {
  const current = new Map(fresh.map((e) => [e.id, e]));
  const failed: Entry[] = [];
  let saved = 0,
    skipped = 0;
  for (const entry of selected) {
    const found = current.get(entry.id);
    if (!found || found.etag !== entry.etag || entry.item.reprompt) {
      failed.push(entry);
      continue;
    }
    if ((Object.keys(change) as (keyof ClassificationChange)[]).every((k) => entry.item[k] === change[k])) {
      skipped++;
      continue;
    }
    try {
      await write(entry, { ...entry.item, ...change, updated_at: new Date().toISOString() });
      saved++;
    } catch {
      failed.push(entry);
    }
  }
  return { failed, saved, skipped };
}
