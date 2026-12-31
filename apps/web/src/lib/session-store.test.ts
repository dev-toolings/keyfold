import { afterEach, expect, spyOn, test } from "bun:test";
import type { OfflineCopy } from "@keyfold/vault-core";
import { clearSession, loadReload, loadSession, offlineStore, saveReload, saveSession } from "./session-store";

// Bun has Web Crypto but no IndexedDB. Model just the requests used here.
const records = new Map<string, unknown>();
const tab = new Map<string, string>();
const offline: OfflineCopy = {
  recipient: "recipient",
  wrapped: "fixture",
  hours: 0,
  expires: 0,
  items: [],
  pending: [],
};
const cleanups: (() => void)[] = [];

function install(target: object, key: string, value: unknown) {
  const prior = Object.getOwnPropertyDescriptor(target, key);
  Object.defineProperty(target, key, { value, configurable: true });
  cleanups.push(() => {
    if (prior) Object.defineProperty(target, key, prior);
    else Reflect.deleteProperty(target, key);
  });
}

function fixture() {
  const store = {
    put: (value: unknown, key: string) => ({ result: records.set(key, value) }),
    get: (key: string) => ({ result: records.get(key) }),
    delete: (key: string) => ({ result: records.delete(key) }),
  };
  const db = {
    close() {},
    transaction() {
      const tx = { objectStore: () => store, oncomplete: () => {} };
      queueMicrotask(() => tx.oncomplete());
      return tx;
    },
  };
  install(globalThis, "indexedDB", {
    open() {
      const request = { result: db, onsuccess: () => {} };
      queueMicrotask(() => request.onsuccess());
      return request;
    },
  });
  install(globalThis, "sessionStorage", {
    setItem: (key: string, value: string) => tab.set(key, value),
    getItem: (key: string) => tab.get(key) ?? null,
    removeItem: (key: string) => tab.delete(key),
  });
  install(navigator, "locks", {});
  const navigation = { type: "reload" };
  const timing = spyOn(performance, "getEntriesByType").mockReturnValue([navigation as PerformanceNavigationTiming]);
  cleanups.push(() => timing.mockRestore());
  return navigation;
}

afterEach(() => {
  for (const cleanup of cleanups.splice(0)) cleanup();
  records.clear();
  tab.clear();
});

test("sync preserves encrypted tab reloads but removes the seven-day session", async () => {
  fixture();
  await saveSession("fixture-only", offline.recipient);
  await saveReload("fixture-only", offline.recipient, 10);
  await offlineStore.write(offline);
  expect(await loadSession()).toBeNull();
  expect(await loadReload(10)).toEqual({ identity: "fixture-only", recipient: offline.recipient });
  expect(JSON.stringify([...tab, ...records])).not.toContain("fixture-only");
  expect(await loadReload(11)).toBeNull();
  await clearSession();
  expect(await loadReload(10)).toBeNull();
  expect(await offlineStore.read()).toEqual(offline);
});

test("a navigation discards inherited tab state before any later reload", async () => {
  const navigation = fixture();
  await saveReload("fixture-only", offline.recipient, 10);
  navigation.type = "navigate";
  expect(await loadReload(10)).toBeNull();
  navigation.type = "reload";
  expect(await loadReload(10)).toBeNull();
});

test("suspending or removing the offline copy invalidates tab reloads", async () => {
  fixture();
  for (const copy of [{ ...offline, wrapped: "" }, null]) {
    await saveReload("fixture-only", offline.recipient, 10);
    await offlineStore.write(copy);
    expect(await loadReload(10)).toBeNull();
  }
});
