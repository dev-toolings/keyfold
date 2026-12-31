import { decryptEntries, type StoredItem } from "./client";
import { classificationKey } from "./item";
import { messages } from "./messages";

type Deleted = StoredItem & { version: string; expires: string };
export type TrashRow = Pick<Deleted, "id" | "version" | "expires"> & { name: string | null; project: boolean };
type Request = <T>(method: string, path: string, headers?: Record<string, string>) => Promise<T>;

function path(row: TrashRow) {
  if (!/^[a-f0-9]{32}$/.test(row.id) || !/^[a-f0-9]{32}$/.test(row.version))
    throw new Error(messages().reloadBeforeItemChange);
  return `/api/v1/trash/${row.id}`;
}

export class TrashClient {
  constructor(
    private readonly request: Request,
    private readonly identity: () => string | null,
  ) {}
  private async inventory() {
    const identity = this.identity();
    if (!identity) throw new Error(messages().sessionExpired);
    const rows = await this.request<Deleted[]>("GET", "/api/v1/trash");
    const listing = await decryptEntries(rows, identity);
    if (this.identity() !== identity) throw new Error(messages().sessionExpired);
    return { rows, listing };
  }

  async attachmentIds(): Promise<string[]> {
    const { listing } = await this.inventory();
    if (listing.unreadable.length) throw new Error(messages().invalidAttachmentList);
    return listing.entries.flatMap(({ item }) => item.attachments?.map((a) => a.id) ?? []);
  }

  async list(): Promise<TrashRow[]> {
    const {
      rows,
      listing: { entries, projects },
    } = await this.inventory();
    const names = new Map(entries.map((e) => [e.id, e.item.name]));
    const projectNames = new Map(projects.map((e) => [e.id, e.project.name]));
    return rows.map(({ id, version, expires }) => ({
      id,
      version,
      expires,
      name: names.get(id) ?? projectNames.get(id) ?? null,
      project: projectNames.has(id),
    }));
  }

  async restore(row: TrashRow) {
    const identity = this.identity();
    if (!identity) throw new Error(messages().sessionExpired);
    const name = row.name;
    if (name === null) throw new Error(messages().reloadBeforeItemChange);
    const records = await this.request<StoredItem[]>("GET", "/api/v1/items");
    const { entries, projects, unreadable } = await decryptEntries(records, identity);
    if (unreadable.length) throw new Error(messages().reloadBeforeItemChange);
    if (
      row.project
        ? projects.some((e) => e.project.name_key === classificationKey(name))
        : entries.some((e) => e.item.name === name)
    ) {
      throw new Error(messages().nameTaken);
    }
    // The Go store computes the same digest in the transaction that restores the item.
    const input = records.map((r) => r.id + r.etag).join("");
    const hash = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(input));
    const inventory = Array.from(new Uint8Array(hash), (n) => n.toString(16).padStart(2, "0")).join("");
    if (this.identity() !== identity) throw new Error(messages().sessionExpired);
    await this.request("POST", `${path(row)}/restore`, { "If-Match": row.version, "X-Keyfold-Inventory": inventory });
  }

  async purge(row: TrashRow) {
    if (!this.identity()) throw new Error(messages().sessionExpired);
    await this.request("DELETE", path(row), { "If-Match": row.version, "X-Keyfold-Confirm": "purge" });
  }
}
