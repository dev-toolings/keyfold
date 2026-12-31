import { afterEach, expect, spyOn, test } from "bun:test";
import { generateX25519Identity, identityToRecipient } from "age-encryption";
import { ConflictError, LockedError, NetworkError, type StoredItem } from "./client";
import { encryptItem, toBase64, wrapIdentity } from "./crypto";
import { totpCode } from "./generate";
import type { Item } from "./item";
import { type OfflineCopy, type OfflineStore, OfflineVaultClient } from "./offline";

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

async function fixture() {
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
    status: 200,
    items: [original] as StoredItem[],
    puts: [] as Headers[],
    loseResponse: false,
    rejectPut: false,
  };
  const mock = spyOn(globalThis, "fetch").mockImplementation((async (url: string, init?: RequestInit) => {
    if (!server.online) throw new TypeError("disconnected");
    if (server.status !== 200) return new Response(null, { status: server.status });
    if (url === "/api/v1/identity" && init?.method === "PUT") return new Response(null, { status: 204 });
    if (url === "/api/v1/identity") return Response.json({ identity: wrapped, recipient });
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
    rotate(wrapped: string) {
      return this.replaceIdentity(wrapped);
    }
  }
  const client = new Client(store);
  client.login();
  const enroll = async () => {
    await client.configureOffline(1, password);
    server.online = false;
    return (await client.listItems()).entries[0];
  };
  return { client, server, store, enroll, original, identity, reopen: () => new Client(store) };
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
  await expect(reopen().unlockOffline(password)).rejects.toBeInstanceOf(LockedError);
  await expect(client.listItems()).rejects.toBeInstanceOf(LockedError);
  expect(client.isUnlocked()).toBe(false);
});

test("offline edits survive reopening and use the original ETag, new items are create-only", async () => {
  const { client, enroll, server, store, original, reopen } = await fixture();
  const entry = await enroll();
  const first = await client.prepareItemSave(entry, { ...item, value: "edit-one" });
  await first.write();
  await expect(first.write()).rejects.toBeInstanceOf(ConflictError);
  const [edited] = (await client.listItems()).entries;
  await (await client.prepareItemSave(edited, { ...item, value: "edit-two" })).write();
  await (await client.prepareItemSave(null, { ...item, name: "second-name" })).write();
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
  await (await client.prepareItemSave(null, { ...item, name: "new" })).write();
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
    const write = await client.prepareItemSave(kind === "name" ? null : entry, { ...item, value: "local-edit" });
    await write.write();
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
  await (await client.prepareItemSave(entry, item)).write();
  server.online = true;
  server.status = 403;
  await expect(client.listItems()).rejects.toThrow("server error 403");
  server.status = 401;
  await expect(client.listItems()).rejects.toBeInstanceOf(LockedError);
  await expect(reopen().unlockOffline(password)).rejects.toBeInstanceOf(LockedError);
  expect((await store.read())?.pending.length).toBe(1);
});

test("failed storage commit never acknowledges a queued edit or loses the previous version", async () => {
  const { client, store, enroll } = await fixture();
  const entry = await enroll();
  const write = await client.prepareItemSave(entry, { ...item, value: "not-persisted" });
  store.write = async () => {
    throw new Error("quota exceeded");
  };
  await expect(write.write()).rejects.toThrow("quota exceeded");
  expect(client.offlineState().pending).toBe(0);
  expect((await client.listItems()).entries[0].etag).toBe(entry.etag);
});

test("discarding a conflict requires the local ETag and sends no server write", async () => {
  const { client, server, enroll } = await fixture();
  const entry = await enroll();
  const write = await client.prepareItemSave(entry, item);
  await write.write();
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
  await (await client.prepareItemSave(entry, item)).write();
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
  await (await client.prepareItemSave(entry, { ...item, value: "local-only" })).write();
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
  const next = "fixture-next-password";
  await client.rotate(toBase64(await wrapIdentity(identity, next, 10)));
  server.online = false;
  const device = reopen();
  await expect(device.unlockOffline(password)).rejects.toThrow("Wrong password");
  await device.unlockOffline(next);
  expect(device.isUnlocked()).toBe(true);
});
