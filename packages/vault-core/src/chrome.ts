import { ITEM_VERSION, type Item } from "./item";

// Positions count logical records (excluding the header), not physical lines.
// The item is sensitive. Render only its label, never serialize a preview.
export type ImportRow = {
  position: number;
  status: "ready" | "partial" | "unsupported" | "duplicate" | "invalid";
  item?: Item;
};
export type ImportResult = {
  position: number;
  status: "imported" | "failed" | "pending" | "skipped" | "duplicate" | "invalid" | "unsupported";
  id?: string;
};

function unique(rows: ImportRow[]): ImportRow[] {
  const seen = new Set<string>();
  return rows.map((row) => {
    if (!row.item) return row;
    if (seen.has(row.item.name)) return { position: row.position, status: "duplicate" };
    seen.add(row.item.name);
    return row;
  });
}

// Match encoding/csv with FieldsPerRecord = -1. Ignore blank physical
// lines outside quoted fields, normalize CRLF, and reject stray quotes.
function records(input: string): string[][] {
  const body = input
    .replace(/^\uFEFF/, "")
    .replace(/\r\n/g, "\n")
    .replace(/\r$/, "");
  const rows: string[][] = [];
  let row: string[] = [],
    start = 0,
    quoted = false,
    value = "";
  for (let i = 0; i <= body.length; i++) {
    const c = body[i];
    if (quoted) {
      if (c !== '"') continue;
      value += body.slice(start, i);
      if (body[i + 1] === '"') {
        value += '"';
        start = ++i + 1;
        continue;
      }
      quoted = false;
      start = i + 1;
      if (start < body.length && body[start] !== "," && body[start] !== "\n") throw Error("Invalid CSV");
    } else if (c === '"') {
      if (i !== start) throw Error("Invalid CSV");
      quoted = true;
      start = i + 1;
    } else if (c === "," || c === "\n" || c === undefined) {
      if (c === "," || row.length || i !== start || value || body[i - 1] === '"') {
        row.push((value + body.slice(start, i)).trim());
        if (c !== ",") {
          rows.push(row);
          row = [];
        }
      }
      value = "";
      start = i + 1;
    }
  }
  if (quoted) throw Error("Invalid CSV");
  return rows;
}

const columns = {
  name: ["name", "title"],
  url: ["url", "login_uri", "website", "origin"],
  username: ["username", "login_username", "user"],
  password: ["password", "login_password"],
  totp: ["totp", "login_totp", "otpauth"],
  note: ["notes", "note", "extra"],
  folder: ["folder", "grouping"],
  favorite: ["favorite", "fav"],
  type: ["type"],
};
export function parseChromeCSV(input: string, stamp = new Date().toISOString()): ImportRow[] {
  const [header, ...rows] = records(input);
  if (!header) throw Error("Invalid CSV");
  const indexes = new Map<string, number>();
  const unmapped: number[] = [];
  for (const [i, title] of header.entries()) {
    const key = Object.entries(columns).find(([, aliases]) => aliases.includes(title.toLowerCase()))?.[0];
    if (key && !indexes.has(key)) indexes.set(key, i);
    else unmapped.push(i);
  }
  if (!indexes.has("name") && !indexes.has("url")) throw Error("Invalid CSV");
  return unique(
    rows.map((row, index) => {
      const get = (key: keyof typeof columns) => row[indexes.get(key) ?? -1] ?? "";
      const position = index + 1,
        url = get("url"),
        type = get("type").toLowerCase(),
        note = type === "note";
      const partial =
        unmapped.some((i) => row[i]) ||
        row.length > header.length ||
        (type !== "" && !["note", "login"].includes(type)) ||
        (note && !!get("password"));
      return {
        position,
        status: partial ? "partial" : "ready",
        item: {
          v: ITEM_VERSION,
          name: get("name") || url || `import-${position}`,
          kind: note ? "note" : "login",
          created_at: stamp,
          updated_at: stamp,
          username: get("username"),
          urls: url ? [url] : [],
          value: note ? get("note") : get("password"),
          note: note ? "" : get("note"),
          totp: get("totp"),
          folder: get("folder"),
          favorite: ["1", "true", "yes"].includes(get("favorite").toLowerCase()),
        },
      };
    }),
  );
}

function object(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw Error("Invalid JSON");
  return value as Record<string, unknown>;
}
function str(value: unknown): string {
  if (value == null) return "";
  if (typeof value !== "string") throw Error("Invalid JSON");
  return value;
}
function list(value: unknown): Record<string, unknown>[] {
  if (value == null) return [];
  if (!Array.isArray(value)) throw Error("Invalid JSON");
  return value.map(object);
}
export function parseBitwardenJSON(input: string, stamp = new Date().toISOString()): ImportRow[] {
  let data: Record<string, unknown>;
  try {
    data = object(JSON.parse(input.replace(/^\uFEFF/, "")));
  } catch {
    throw Error("Invalid JSON");
  }
  if (data.encrypted || data.collections || !Array.isArray(data.items)) throw Error("Invalid JSON");
  const folders = new Map(list(data.folders).map((f) => [str(f.id), str(f.name)]));
  return unique(
    data.items.map((raw: unknown, i: number): ImportRow => {
      const position = i + 1;
      try {
        const b = object(raw),
          name = str(b.name);
        if (!name.trim()) return { position, status: "invalid" };
        if (
          b.deletedDate ||
          b.organizationId ||
          ![1, 2, 3, 4, 5].includes(Number(b.type)) ||
          typeof b.type !== "number"
        )
          return { position, status: "unsupported" };
        const folder = folders.get(str(b.folderId));
        let partial = !!(list(b.attachments).length || (b.folderId && !folder));
        const item: Item = {
          v: ITEM_VERSION,
          name,
          kind: "login",
          value: "",
          note: str(b.notes),
          folder,
          favorite: b.favorite === true,
          reprompt: !!b.reprompt,
          created_at: str(b.creationDate) || stamp,
          updated_at: str(b.revisionDate) || stamp,
          fields: [],
        };
        if (b.type === 1) {
          const login = object(b.login);
          item.username = str(login.username);
          item.value = str(login.password);
          item.totp = str(login.totp);
          partial ||= list(login.fido2Credentials).length > 0;
          item.urls = list(login.uris).map((u, index) => {
            if (u.match != null) {
              if (typeof u.match !== "number" || !Number.isSafeInteger(u.match)) throw Error("Invalid JSON");
              item.fields?.push({ name: `keyfold:uri-match:${index}`, value: String(u.match) });
              partial ||= ![0, 1, 3, 5].includes(u.match);
            }
            return str(u.uri);
          });
        } else if (b.type === 2) {
          item.kind = "note";
          item.value = item.note;
          item.note = "";
        } else if (b.type === 3) {
          item.kind = "card";
          const card = object(b.card);
          for (const key of ["cardholderName", "brand", "number", "expMonth", "expYear", "code"]) {
            if (str(card[key]))
              item.fields?.push({ name: key, value: str(card[key]), hidden: key === "number" || key === "code" });
          }
        } else if (b.type === 4) {
          item.kind = "identity";
          for (const [key, value] of Object.entries(object(b.identity)).sort(([a], [b]) => a.localeCompare(b))) {
            if (str(value)) item.fields?.push({ name: key, value: str(value) });
          }
        } else {
          const key = object(b.sshKey);
          item.kind = "ssh-key";
          item.ssh_key = {
            private: str(key.privateKey),
            public: str(key.publicKey),
            fingerprint: str(key.keyFingerprint),
          };
        }
        for (const f of list(b.fields)) {
          if (!str(f.name) || f.type === 3) {
            partial = true;
            continue;
          }
          item.fields?.push({ name: str(f.name), value: str(f.value), hidden: f.type === 1 });
        }
        const history = list(b.passwordHistory);
        partial ||= history.length > 20;
        item.history = history.slice(0, 20).map((h) => ({ value: str(h.password), changed_at: str(h.lastUsedDate) }));
        return { position, status: partial ? "partial" : "ready", item };
      } catch {
        return { position, status: "invalid" };
      }
    }),
  );
}

// The adapter rechecks authorization and the live listing before each write.
// On unknown outcome, leave the rest untouched. Reopening the preview after
// synchronization turns acknowledged writes into duplicates, never updates.
export async function applyImport(
  rows: ImportRow[],
  selected: ReadonlySet<number>,
  adapter: {
    existing: () => Promise<string[]>;
    create: (item: Item) => Promise<string>;
  },
): Promise<ImportResult[]> {
  const results: ImportResult[] = [];
  let stopped = false;
  for (const { position, status, item } of rows) {
    if (status === "unsupported" || status === "invalid" || status === "duplicate") {
      results.push({ position, status });
      continue;
    }
    if (!item || !selected.has(position)) {
      results.push({ position, status: "skipped" });
      continue;
    }
    if (stopped) {
      results.push({ position, status: "pending" });
      continue;
    }
    try {
      if ((await adapter.existing()).includes(item.name)) {
        results.push({ position, status: "duplicate" });
        continue;
      }
      results.push({ position, status: "imported", id: await adapter.create(item) });
    } catch {
      stopped = true;
      results.push({ position, status: "failed" });
    }
  }
  return results;
}
