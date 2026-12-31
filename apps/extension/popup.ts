import {
  applyImport,
  type Entry,
  type ImportRow,
  ITEM_VERSION,
  type OfflineCopy,
  type OfflineStore,
  OfflineVaultClient,
  parseChromeCSV,
  totpCode,
  withValue,
} from "../../packages/vault-core/src";
import { checkout } from "./checkout";
import { type Fill, fill } from "./fill";
import { matches, matchesItem, type Rule, saveDecision } from "./matching";

declare const VAULT_ORIGIN: string;
type Tab = { id?: number; url?: string };
declare const chrome: {
  tabs: { query: (q: { active: true; currentWindow: true }) => Promise<Tab[]> };
  scripting: {
    executeScript: (q: {
      target: { tabId: number; frameIds: number[] };
      func: typeof fill;
      args: [string, Fill];
    }) => Promise<{ result: boolean }[]>;
  };
};

declare const browser: typeof chrome;
const api = typeof browser === "undefined" ? chrome : browser;
const copyKey = `encrypted:${VAULT_ORIGIN}`;
const store: OfflineStore = {
  exclusive: (run) => navigator.locks.request(copyKey, run),
  async read() {
    return JSON.parse(localStorage.getItem(copyKey) ?? "null") as OfflineCopy | null;
  },
  async write(copy) {
    if (copy) localStorage.setItem(copyKey, JSON.stringify(copy));
    else localStorage.removeItem(copyKey);
  },
};

const byId = (id: string) => document.getElementById(id) as HTMLElement;
const input = (id: string) => byId(id) as HTMLInputElement;
const message = (text: string) => {
  byId("message").textContent = text;
};
const form = byId("login") as HTMLFormElement;
const query = async () => (await api.tabs.query({ active: true, currentWindow: true }))[0];
let client = new OfflineVaultClient(store, false, VAULT_ORIGIN);
let tab: Tab = {},
  entries: Entry[] = [],
  rows: ImportRow[] = [];
let busy = false;
let deadline = 0;

function resetPreview() {
  rows = [];
  input("file").value = "";
  byId("preview").replaceChildren();
  byId("apply").hidden = byId("cancel").hidden = true;
}

function lock() {
  deadline = 0;
  entries = [];
  resetPreview();
  input("search").value = "";
  byId("items").replaceChildren();
  byId("site").textContent = "";
  byId("vault").hidden = byId("lock").hidden = true;
  form.hidden = false;
  form.reset();
  saveForm.reset();
  void client.lock();
  client = new OfflineVaultClient(store, false, VAULT_ORIGIN);
  message("Locked.");
  void showCopy();
}

async function showCopy() {
  byId("local").hidden = !(await client.offlineAvailable().catch(() => false));
  byId("forget").hidden = !client.isUnlocked() && !localStorage.getItem(copyKey);
}

function check(current: OfflineVaultClient) {
  if (client !== current || !current.isUnlocked() || Date.now() >= deadline) throw Error();
  const state = current.offlineState();
  if (state.offline && state.expires && Date.now() >= state.expires) {
    lock();
    throw Error();
  }
}
function action(run: (current: OfflineVaultClient) => Promise<void>) {
  return async () => {
    if (busy) return;
    busy = true;
    const current = client;
    message("Working…");
    try {
      await run(current);
    } catch {
      if (client === current) {
        if (!current.isUnlocked() && deadline) lock();
        message("Unable to complete the request. Check the server, unlock details and current page.");
      }
    } finally {
      busy = false;
    }
  };
}

function touch() {
  if (!deadline) return;
  if (Date.now() >= deadline) lock();
  else deadline = Date.now() + 60000;
}
for (const type of ["keydown", "pointerdown"]) document.addEventListener(type, touch, true);
window.addEventListener("pagehide", lock);
window.addEventListener("storage", (e) => {
  if (e.key === copyKey && !e.newValue) lock();
});
window.setInterval(() => {
  const { offline, expires } = client.offlineState();
  if (deadline && (Date.now() >= deadline || (offline && expires && Date.now() >= expires))) lock();
}, 1000);

function rule(id: string): Rule {
  const value = localStorage.getItem(`match:${VAULT_ORIGIN}:${id}`);
  if (value === null) return "origin";
  return value === "domain" || value === "origin" || value === "url" ? value : "never";
}
function accepts(entry: Entry, url: string) {
  return matchesItem(entry.item, url, rule(entry.id));
}
async function currentCode(secret: string, current: OfflineVaultClient) {
  const now = Date.now();
  const { code, period } = await totpCode(secret, now);
  const step = period * 1000;
  if (!Number.isSafeInteger(step) || step < 1000) throw Error();
  const expires = (Math.floor(now / step) + 1) * step;
  const left = expires - Date.now();
  if (left > 500) return { code, expires };
  // Do not hand a code about to expire to the isolated page.
  if (left > 0) await new Promise((resolve) => window.setTimeout(resolve, left));
  check(current);
  const next = Date.now();
  const fresh = await totpCode(secret, next);
  return { code: fresh.code, expires: (Math.floor(next / step) + 1) * step };
}
function send(entry: Entry, code: boolean, field?: { field: string; value: string }) {
  return action(async (current) => {
    check(current);
    const item = entry.item;
    const data =
      field ??
      (code ? await currentCode(item.totp ?? "", current) : { username: item.username ?? "", password: item.value });
    const active = await query();
    check(current);
    if (!active?.id || active.id !== tab.id || !active.url || tab.url !== active.url || !accepts(entry, active.url))
      throw Error();
    const [result] = await api.scripting.executeScript({
      target: { tabId: active.id, frameIds: [0] },
      func: fill,
      args: [active.url, data],
    });
    check(current);
    message(result?.result ? "Filled. Review before submitting." : "No unambiguous empty field on this page.");
  });
}
function render() {
  const container = byId("items");
  container.replaceChildren();
  const search = input("search").value.trim().toLowerCase();
  for (const entry of entries) {
    const { item } = entry;
    if (!["login", "identity", "card"].includes(item.kind) || item.archived || item.reprompt) continue;
    const match = accepts(entry, tab.url ?? "");
    if (search ? !item.name.toLowerCase().includes(search) : !match) continue;
    const row = document.createElement("article");
    const name = document.createElement("strong");
    name.textContent = item.name;
    row.append(name, document.createElement("br"), item.username ?? "", document.createElement("br"));
    const label = document.createElement("label");
    label.textContent = "Match on this browser ";
    const select = document.createElement("select");
    select.add(new Option("Exact host and port", "origin"));
    select.add(new Option("Registrable domain and port", "domain"));
    select.add(new Option("Exact URL", "url"));
    select.add(new Option("Never", "never"));
    select.value = rule(entry.id);
    select.onchange = () => {
      const value = select.value as Rule;
      const wouldMatch = matchesItem(item, tab.url ?? "", value);
      if (
        window.confirm(
          wouldMatch ? "Allow this item on the current page?" : "Save this rule? This page will not match.",
        )
      ) {
        localStorage.setItem(`match:${VAULT_ORIGIN}:${entry.id}`, value);
      }
      render();
    };
    label.append(select);
    row.append(label);
    if (match && (item.kind === "identity" || item.kind === "card")) {
      const options = checkout(item.kind, item.fields ?? []);
      for (const { field, value, label } of options) {
        const button = document.createElement("button");
        button.type = "button";
        button.textContent = label;
        button.onclick = send(entry, false, { field, value });
        row.append(button);
      }
      if (!options.length) row.append("No compatible field.");
    } else if (match && item.kind === "login") {
      for (const code of [false, true]) {
        if (code ? !item.totp : !item.value) continue;
        const button = document.createElement("button");
        button.textContent = code ? "Fill code" : "Fill login";
        button.onclick = send(entry, code);
        row.append(button);
      }
    }
    container.append(row);
  }
  if (!container.childElementCount) container.textContent = "No matching item.";
}
input("search").oninput = render;
function open(offline: boolean) {
  return action(async () => {
    const password = input("password").value;
    const trust = input("trust").checked;
    const code = input("code").value;
    input("password").value = input("code").value = "";
    client = new OfflineVaultClient(store, false, VAULT_ORIGIN);
    const current = client;
    try {
      if (offline) await current.unlockOffline(password);
      else await current.unlock(password, code, input("email").value);
      if (client !== current) {
        await current.lock();
        return;
      }
      if (offline === false && trust) await current.configureOffline(24, password);
      const listing = offline ? await current.localListing() : await current.listItems();
      const active = await query();
      if (client !== current || !current.isUnlocked()) return;
      tab = active ?? {};
      deadline = Date.now() + 60000;
      entries = listing.entries;
      form.hidden = true;
      byId("lock").hidden = byId("vault").hidden = byId("forget").hidden = false;
      byId("import").hidden = offline || current.offlineState().offline || listing.unreadable.length > 0;
      byId("edit").hidden = byId("import").hidden || !matches(tab.url ?? "", tab.url ?? "");
      byId("site").textContent = tab.url ? new URL(tab.url).origin : "No supported page";
      message(
        offline || current.offlineState().offline
          ? "Offline, read only."
          : listing.unreadable.length
            ? "Some items could not be read."
            : "Unlocked. Locks after one minute of inactivity.",
      );
      render();
    } catch {
      if (client === current) {
        lock();
        message("Could not unlock. Check your credentials, server and extension registration.");
      }
    }
  });
}
form.onsubmit = (e) => {
  e.preventDefault();
  void open(false)();
};
byId("local").onclick = open(true);
byId("lock").onclick = lock;
byId("forget").onclick = async () => {
  if (!confirm("Sign out and permanently remove this encrypted copy?")) return;
  lock();
  await store.exclusive(() => store.write(null));
  await showCopy();
};
byId("server").textContent = VAULT_ORIGIN;
void showCopy();
input("file").onchange = action(async (current) => {
  check(current);
  const file = input("file").files?.[0];
  resetPreview();
  if (!file) return;
  const csv = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
  check(current);
  rows = parseChromeCSV(csv);
  const existing = new Set(entries.map((e) => e.item.name));
  for (const row of rows) {
    const label = document.createElement("label");
    const box = document.createElement("input");
    box.type = "checkbox";
    box.value = String(row.position);
    box.disabled = !row.item || existing.has(row.item.name);
    box.checked = !box.disabled && row.status === "ready";
    const status = box.disabled ? "duplicate" : row.status;
    label.append(box, ` Row ${row.position} · ${status} · ${row.item?.name ?? ""}`);
    byId("preview").append(label);
  }
  byId("apply").hidden = byId("cancel").hidden = !rows.length;
  message(rows.length ? "Partial imports can omit fields. Confirm your selection." : "Empty CSV.");
});
byId("cancel").onclick = () => {
  resetPreview();
  message("Cancelled.");
};
byId("apply").onclick = action(async (current) => {
  const selected = new Set(
    Array.from(document.querySelectorAll<HTMLInputElement>("#preview input:checked")).map((el) => Number(el.value)),
  );
  if (!selected.size) {
    message("Select rows to import.");
    return;
  }
  const batch = rows;
  resetPreview();
  const report = await applyImport(batch, selected, {
    async existing() {
      check(current);
      const live = await current.listItems();
      check(current);
      if (live.unreadable.length || current.offlineState().offline) throw Error();
      return live.entries.map((e) => e.item.name);
    },
    async create(item) {
      const write = await current.prepareItemSave(null, item);
      check(current);
      return write.write();
    },
  });
  check(current);
  const counts = Array.from(new Set(report.map((r) => r.status))).map(
    (status) => `${status} ${report.filter((r) => r.status === status).length}`,
  );
  message(counts.join(" · "));
  try {
    const fresh = await current.listItems();
    check(current);
    entries = fresh.entries;
    render();
  } catch {
    if (client === current && !current.isUnlocked()) lock();
  }
});

const saveForm = byId("save") as HTMLFormElement;
saveForm.onsubmit = (event) => {
  event.preventDefault();
  void action(async (current) => {
    check(current);
    const url = tab.url,
      username = input("username").value,
      password = input("secret").value;
    if (!url || !matches(url, url) || !username || !password) throw Error();
    const live = await current.listItems();
    check(current);
    if (current.offlineState().offline || live.unreadable.length) throw Error();
    const candidates = live.entries
      .filter((e) => e.item.kind === "login" && (accepts(e, url) || e.item.urls?.some((u) => matches(u, url))))
      .map((e) => ({
        entry: e,
        username: e.item.username ?? "",
        value: e.item.value,
        allowed: !!accepts(e, url) && !e.item.archived && !e.item.reprompt,
      }));
    const decision = saveDecision(candidates, username, password);
    if (typeof decision === "string" && decision !== "create") {
      message(
        {
          excluded: "This login is excluded.",
          ambiguous: "Several logins match. Open the web vault.",
          unchanged: "Already saved.",
        }[decision],
      );
      return;
    }
    const entry = decision === "create" ? null : decision.entry;
    const site = new URL(url),
      stamp = new Date().toISOString();
    const name = entry?.item.name ?? `${site.host} (${username})`;
    if (!entry && live.entries.some((e) => e.item.name === name)) {
      message("This name is taken. Open the web vault.");
      return;
    }
    if (!confirm(`${entry ? "Update" : "Save"} ${name} for ${site.origin}?`)) {
      saveForm.reset();
      message("Cancelled.");
      return;
    }
    const item = entry
      ? withValue({ ...entry.item, updated_at: stamp }, password, stamp)
      : {
          v: ITEM_VERSION,
          name,
          kind: "login" as const,
          username,
          value: password,
          note: "",
          urls: [site.origin],
          created_at: stamp,
          updated_at: stamp,
        };
    const write = await current.prepareItemSave(entry, item);
    const active = await query();
    check(current);
    if (active?.id !== tab.id || active?.url !== url || (entry && !accepts(entry, url))) throw Error();
    await write.write();
    check(current);
    saveForm.reset();
    const refreshed = await current.listItems();
    check(current);
    entries = refreshed.entries;
    render();
    message("Login saved.");
  })();
};
