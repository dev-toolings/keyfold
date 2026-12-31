import { CLASSIFICATION_FIELDS, type ClassificationFilters, classificationValues } from "@/lib/classification";
import type { Entry, Item, Kind } from "@/vault";

export type VaultSearchState = { query: string | null; filters: ClassificationFilters };

function normalize(text: string) {
  return text.normalize().toLocaleLowerCase("fr");
}

function values(item: Item, key: string, kindLabel: string) {
  switch (key) {
    case "domain":
      return (item.urls ?? []).flatMap((url) => {
        try {
          return [new URL(url).hostname];
        } catch {
          return [];
        }
      });
    case "kind":
      return [item.kind, kindLabel];
    case "username":
    case "name":
    case "folder":
    case "project":
    case "environment":
      return [item[key] ?? ""];
    case "tag":
      return item.tags ?? [];
    default:
      return [
        item.name,
        item.reprompt ? "" : item.note,
        item.username ?? "",
        item.folder ?? "",
        ...(item.urls ?? []),
        kindLabel,
        ...CLASSIFICATION_FIELDS.flatMap((field) => classificationValues(item, field)),
      ];
  }
}

// Keep the original free-text phrase intact. A colon contains, an equals sign matches exactly.
export function matchesVaultQuery(query: string, kindLabels: Record<Kind, string>) {
  const conditions: { field: string; exact: boolean; term: string }[] = [];
  const plain = query
    .replace(
      /(?:^|\s)(domain|kind|name|username|folder|project|environment|tag)([:=])(?:"([^"]+)"|([^\s"]+))/gi,
      (_, field, op, quoted, word) => {
        conditions.push({ field: field.toLowerCase(), exact: op === "=", term: normalize(quoted ?? word) });
        return "";
      },
    )
    .trim();
  if (plain) conditions.push({ field: "", exact: false, term: normalize(plain) });
  return ({ item }: Entry) =>
    conditions.every(({ field, exact, term }) =>
      values(item, field, kindLabels[item.kind]).some((value) =>
        exact ? normalize(value) === term : normalize(value).includes(term),
      ),
    );
}
