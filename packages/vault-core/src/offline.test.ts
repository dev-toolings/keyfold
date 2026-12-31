import { afterEach, expect, spyOn, test } from "bun:test";
import { generateX25519Identity, identityToRecipient } from "age-encryption";
import { ConflictError, LockedError, NetworkError, type StoredItem } from "./client";
import { encryptItem, toBase64, wrapIdentity } from "./crypto";
import { totpCode } from "./generate";
import type { Entry, Item } from "./item";
import { copyStatus, type OfflineCopy, type OfflineStore, OfflineVaultClient } from "./offline";

const password = "fixture-only-password";
const item: Item = {
  v: 2,
  kind: "login",
  name: "fixture-name",
  value: "fixture-value",
  note: "",
  updated_at: "2026-01-01T00:00:00Z",
  totp: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ",
};
let restore: () => void;
afterEach(() => restore());

async function fixture(installed = false) {
  const identity = await generateX25519Identity();
  const recipient = await identityToRecipient(identity);
  const wrapped = toBase64(await wrapIdentity(identity, password, 10));
  const original = {
    id: "a".repeat(32),
    etag: "b".repeat(64),
    ciphertext: toBase64(await encryptItem(item, recipient)),
  };
  const server = {
    online: true,
    requests: 0,
    status: 200,
    items: [original] as StoredItem[],
    puts: [] as Headers[],
    loseResponse: false,
    rejectPut: false,
  };
  const mock = spyOn(globalThis, "fetch").mockImplementation((async (url: string, init?: RequestInit) => {
    server.requests++;
    if (!server.online) throw new TypeError("disconnected");
    if (server.status !== 200) return new Response(null, { status: server.status });
    if (url === "/api/v1/identity" && init?.method === "PUT") return new Response(null, { status: 204 });
    if (url === "/api/v1/identity") return Response.json({ identity: wrapped, recipient });
    if (url === "/api/v1/lock") return new Response(null, { status: 204 });
    if (url === "/api/v1/items") return Response.json(server.items);
    if (init?.method !== "PUT") throw new Error("unexpected request");
    server.puts.push(new Headers(init.headers));
    if (server.rejectPut) return new Response(null, { status: 412 });
    const id = String(url).split("/").pop() as string;
    const { ciphertext } = JSON.parse(String(init.body));
    const etag = new Bun.CryptoHasher("sha256").update(Buffer.from(ciphertext, "base64")).digest("hex");
    server.items = [...server.items.filter((r) => r.id !== id), { id, etag, ciphertext }];
    if (server.loseResponse) throw new TypeError("lost response");
    return new Response(null, { status: 204 });
  }) as typeof fetch);
  restore = () => mock.mockRestore();
  let copy: OfflineCopy | null = null;
  const store: OfflineStore = {
    exclusive: (run) => run(),
    read: async () => structuredClone(copy),
    write: async (data) => {
      copy = structuredClone(data);
    },
  };
  class Client extends OfflineVaultClient {
    login() {
      this.setSession({ identity, recipient });
    }
    // Seed ciphertext left by the previous offline editor, without issuing a new write.
    async queued(entry: Entry | null, value: Item) {
      const copy = (await store.read()) as OfflineCopy;
      const record = await this.prepareRecord(entry?.id ?? null, value, recipient);
      copy.pending.push({ record, base: entry?.etag });
      await store.write(copy);
      return record;
    }
    rotate(wrapped: string) {
      return this.replaceIdentity(wrapped);
    }
  }
  const client = new Client(store, installed);
  client.login();
  const enroll = async () => {
    await client.configureOffline(1, password);
    server.online = false;
    return (await client.listItems()).entries[0];
  };
  return { client, server, store, enroll, original, identity, reopen: () => new Client(store, installed) };
}

test("a fresh device never falls back, enrollment needs the password and saves ciphertext only", async () => {
  const { client, server, store, enroll, identity, reopen } = await fixture();
  await expect(client.configureOffline(1, "wrong")).rejects.toThrow("Wrong password");
  expect(await store.read()).toBeNull();
  server.online = false;
  await expect(client.listItems()).rejects.toBeInstanceOf(NetworkError);
  server.online = true;
  await enroll();
  const data = JSON.stringify(await store.read());
  for (const text of [password, identity, item.name, item.value, item.totp as string])
    expect(data.includes(text)).toBe(false);
  const next = reopen();
  await expect(next.unlockOffline("wrong")).rejects.toThrow("Wrong password");
  expect(next.isUnlocked()).toBe(false);
  await next.unlockOffline(password);
  const [entry] = (await next.listItems()).entries;
  expect(entry.item.value === item.value).toBe(true);
  expect((await totpCode(entry.item.totp as string, 59000)).code.length).toBe(6);
  await next.configureOffline(null, "");
  expect(await store.read()).toBeNull();
  expect(next.isUnlocked()).toBe(false);
});

test("expiry blocks both a new unlock and an already open offline vault", async () => {
  const { client, store, enroll, reopen } = await fixture();
  await enroll();
  const copy = (await store.read()) as OfflineCopy;
  await store.write({ ...copy, expires: Date.now() - 1 });
  expect(await reopen().localAccess()).toBe("expired");
  await expect(reopen().unlockOffline(password)).rejects.toBeInstanceOf(LockedError);
  await expect(client.listItems()).rejects.toBeInstanceOf(LockedError);
  expect(client.isUnlocked()).toBe(false);
});

test("installed app opens its first authenticated copy without any network request after weeks offline", async () => {
  const { client, server, store, reopen } = await fixture(true);
  await client.listItems();
  expect((await store.read())?.hours).toBe(0);
  await client.lockDevice();
  expect(client.isUnlocked()).toBe(false);
  const requests = server.requests;
  const future = Date.now() + 60 * 24 * 3600000;
  const clock = spyOn(Date, "now").mockReturnValue(future);
  try {
    const next = reopen();
    expect(await next.offlineAvailable()).toBe(true);
    await next.unlockOffline(password);
    expect((await next.localListing()).entries[0].item.value === item.value).toBe(true);
    expect(server.requests).toBe(requests);
    server.status = 503;
    expect((await next.listItems()).entries).toHaveLength(1);
    server.status = 200;
    server.items = [];
    expect((await next.listItems()).entries).toHaveLength(0);
    expect(next.offlineState().offline).toBe(false);
    await next.configureOffline(null, "");
    expect(await next.offlineAvailable()).toBe(false);
  } finally {
    clock.mockRestore();
  }
});

test("a browser tab does not automatically retain the vault", async () => {
  const { client, store } = await fixture();
  await client.listItems();
  expect(await store.read()).toBeNull();
});

test("a local unlock is read-only even when the phone reports a network", async () => {
  const { client, server, store, enroll } = await fixture();
  const entry = await enroll();
  server.online = true;
  const before = server.requests;
  for (const target of [null, entry]) {
    const save = await client.prepareItemSave(target, item);
    await expect(save.write()).rejects.toThrow("read-only");
  }
  await expect(client.saveItem(entry, item)).rejects.toThrow("read-only");
  await expect(client.deleteItem(entry)).rejects.toThrow("read-only");
  expect(server.requests).toBe(before);
  expect((await store.read())?.pending).toHaveLength(0);
});

test("existing pending edits survive reopening and use their original conditional headers", async () => {
  const { client, enroll, server, store, original, reopen } = await fixture();
  const entry = await enroll();
  await client.queued(entry, { ...item, value: "edit-two" });
  await client.queued(null, { ...item, name: "second-name" });
  expect(JSON.stringify(await store.read())).not.toContain("edit-two");
  await expect(client.configureOffline(null, "")).rejects.toThrow("Sync local changes");
  const next = reopen();
  await next.unlockOffline(password);
  expect((await next.listItems()).entries.length).toBe(2);
  server.online = true;
  const result = await next.listItems();
  expect(result.entries[0].item.value).toBe("edit-two");
  expect(server.puts[0].get("If-Match")).toBe(original.etag);
  expect(server.puts[1].get("If-None-Match")).toBe("*");
  expect(next.offlineState().pending).toBe(0);
});

test("a lost response is reconciled by ciphertext ETag without a second write", async () => {
  const { client, enroll, server } = await fixture();
  await enroll();
  await client.queued(null, { ...item, name: "new" });
  server.online = true;
  server.loseResponse = true;
  await client.listItems();
  expect(client.offlineState().pending).toBe(1);
  await client.listItems();
  expect(client.offlineState().pending).toBe(0);
  expect(server.puts).toHaveLength(1);
});

test.each(["changed", "deleted", "name", "412"])(
  "conflict (%s) keeps the remote and lets the owner save a separate copy",
  async (kind) => {
    const { client, enroll, server, original } = await fixture();
    const entry = await enroll();
    const write = await client.queued(kind === "name" ? null : entry, { ...item, value: "local-edit" });
    server.online = true;
    if (kind === "changed") server.items = [{ ...original, etag: "c".repeat(64) }];
    if (kind === "deleted") server.items = [];
    if (kind === "412") server.rejectPut = true;
    const remote = await client.listItems();
    expect(remote.entries.some((e) => e.item.value === "local-edit")).toBe(false);
    expect(client.offlineState().conflicts).toHaveLength(1);
    expect(server.puts.length).toBe(kind === "412" ? 1 : 0);
    server.rejectPut = false;
    await client.resolveOffline(write.id, write.etag, "separate");
    const result = await client.listItems();
    expect(result.entries.find((e) => e.item.name === "separate")?.item.value).toBe("local-edit");
    expect(server.puts.at(-1)?.get("If-None-Match")).toBe("*");
    expect(client.offlineState().pending).toBe(0);
  },
);

test("HTTP errors never fall back and a revoked session suspends offline access without losing pending work", async () => {
  const { client, server, enroll, store, reopen } = await fixture();
  const entry = await enroll();
  await client.queued(entry, item);
  server.online = true;
  server.status = 403;
  await expect(client.listItems()).rejects.toThrow("server error 403");
  server.status = 401;
  await expect(client.listItems()).rejects.toBeInstanceOf(LockedError);
  await expect(reopen().unlockOffline(password)).rejects.toBeInstanceOf(LockedError);
  expect((await store.read())?.pending.length).toBe(1);
});

test("failed enrollment reports unavailable local storage and keeps online reads working", async () => {
  const { client, store } = await fixture(true);
  store.write = async () => {
    throw new Error("quota exceeded");
  };
  expect((await client.listItems()).entries).toHaveLength(1);
  expect(client.offlineState().storageError).toBe(true);
  expect(await client.offlineAvailable()).toBe(false);
});

test("discarding a conflict requires the local ETag and sends no server write", async () => {
  const { client, server, enroll } = await fixture();
  const entry = await enroll();
  const write = await client.queued(entry, item);
  server.items = [];
  server.online = true;
  await client.listItems();
  await expect(client.resolveOffline(write.id, "stale", null)).rejects.toBeInstanceOf(ConflictError);
  await client.resolveOffline(write.id, write.etag, null);
  expect((await client.listItems()).entries).toHaveLength(0);
  expect(client.offlineState().pending).toBe(0);
  expect(server.puts).toHaveLength(0);
});

test("a failed identity check cannot send queued records to a different vault", async () => {
  const { client, server, store, enroll } = await fixture();
  const entry = await enroll();
  await client.queued(entry, item);
  const copy = (await store.read()) as OfflineCopy;
  await store.write({ ...copy, recipient: "other-vault" });
  server.online = true;
  await expect(client.listItems()).rejects.toThrow("identity does not match");
  expect(server.puts).toHaveLength(0);
  expect((await store.read())?.pending).toHaveLength(1);
});

test("the online client still loads items when browser storage is unavailable", async () => {
  const { client, store } = await fixture();
  store.read = async () => {
    throw new Error("storage blocked");
  };
  expect((await client.listItems()).entries).toHaveLength(1);
  await expect(client.configureOffline(1, password)).rejects.toThrow("storage blocked");
});

test("an unreadable server item freezes replay without hiding the pending local edit", async () => {
  const { client, server, enroll, original } = await fixture();
  const entry = await enroll();
  await client.queued(entry, { ...item, value: "local-only" });
  server.items = [{ ...original, ciphertext: "invalid" }];
  server.online = true;
  const listing = await client.listItems();
  expect(listing.unreadable).toEqual([entry.id]);
  expect(listing.entries[0].item.value).toBe("local-only");
  expect(server.puts).toHaveLength(0);
  expect(client.offlineState().pending).toBe(1);
});

test("replacing the wrapped identity changes the password required on this device", async () => {
  const { client, server, enroll, identity, reopen } = await fixture();
  await enroll();
  server.online = true;
  await client.listItems();
  const next = "fixture-next-password";
  await client.rotate(toBase64(await wrapIdentity(identity, next, 10)));
  server.online = false;
  const device = reopen();
  await expect(device.unlockOffline(password)).rejects.toThrow("Wrong password");
  await device.unlockOffline(next);
  expect(device.isUnlocked()).toBe(true);
});

test("only complete committed refreshes advance freshness, including an empty vault", async () => {
  const { client, server, store, original, reopen } = await fixture(true);
  const clock = spyOn(Date, "now").mockReturnValue(10000);
  try {
    expect(copyStatus(client.offlineState())).toBe("missing");
    server.items = [];
    await client.listItems();
    expect(client.offlineState().count).toBe(0);
    expect(client.offlineState().syncedAt).toBe(10000);
    expect(copyStatus(client.offlineState())).toBe("ready");
    expect(copyStatus(client.offlineState(), 10000 + 86400000)).toBe("stale");
    expect(copyStatus({ ...client.offlineState(), expires: 9999 })).toBe("expired");
    clock.mockReturnValue(20000);
    server.items = [{ ...original, ciphertext: "invalid" }];
    await client.listItems();
    expect(copyStatus(client.offlineState())).toBe("partial");
    expect((await store.read())?.syncedAt).toBe(10000);
    server.items = [original];
    await client.listItems();
    const next = reopen();
    server.online = false;
    await next.unlockOffline(password);
    await next.localListing();
    expect(next.offlineState().count).toBe(1);
    clock.mockReturnValue(30000);
    await next.listItems();
    expect(next.offlineState().syncedAt).toBe(20000);
    server.online = true;
    store.write = async () => {
      throw new Error("quota");
    };
    await expect(next.listItems()).rejects.toThrow("quota");
    expect(copyStatus(next.offlineState())).toBe("storageError");
    expect(next.offlineState().syncedAt).toBe(20000);
    expect((await store.read())?.syncedAt).toBe(20000);
  } finally {
    clock.mockRestore();
  }
});
