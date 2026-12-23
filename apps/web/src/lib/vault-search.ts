import { CLASSIFICATION_FIELDS, type ClassificationFilters, classificationValues } from "@/lib/classification";
import type { Entry, Kind } from "@/vault";

export type VaultSearchState = { query: string | null; filters: ClassificationFilters };

/** kindLabels: the kind names of the language shown, so that a search on a kind name finds its items. */
export function matchesVaultQuery(query: string, kindLabels: Record<Kind, string>) {
  const needle = query.trim().normalize().toLocaleLowerCase("fr");

  return ({ item }: Entry) =>
    !needle ||
    [
      item.name,
      item.note,
      item.username ?? "",
      item.folder ?? "",
      ...(item.urls ?? []),
      kindLabels[item.kind],
      ...CLASSIFICATION_FIELDS.flatMap((field) => classificationValues(item, field)),
    ].some((text) => text.normalize().toLocaleLowerCase("fr").includes(needle));
}
