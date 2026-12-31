// Regular online sessions can survive a browser restart. Offline vaults
// instead resume only on a same-tab reload within the active idle interval.
import { fromBase64, type OfflineCopy, type OfflineStore, toBase64 } from "@keyfold/vault-core";
import { t } from "@/i18n";
import { removeStaleEnrollment } from "./device-unlock";

const DB_NAME = "keyfold";
const STORE = "session";
const RECORD = "current";
const RELOAD_KEY = "reload-key";
const TAB = "keyfold.reload";
const LIFETIME_MS = 7 * 24 * 60 * 60 * 1000; // the server's cookie lifetime

type Stored = { key: CryptoKey; iv: Uint8Array<ArrayBuffer>; data: ArrayBuffer; recipient: string; expires: number };
type ReloadKey = { key: CryptoKey; since: number; recipient: string };

function openDB(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1);
    req.onupgradeneeded = () => req.result.createObjectStore(STORE);
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

async function withStore<T>(mode: IDBTransactionMode, run: (store: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await openDB();
  try {
    return await new Promise<T>((resolve, reject) => {
      const tx = db.transaction(STORE, mode);
      const req = run(tx.objectStore(STORE));
      // A request may succeed and still be rolled back, for example on quota exhaustion.
      tx.oncomplete = () => resolve(req.result);
      tx.onabort = () => reject(tx.error);
    });
  } finally {
    db.close();
  }
}

function createKey() {
  return crypto.subtle.generateKey({ name: "AES-GCM", length: 256 }, false, ["encrypt", "decrypt"]);
}

// For offline vaults, IndexedDB alone must not contain enough to resume.
// Each unlocked tab keeps its own ciphertext. The key is shared only within
// the same idle interval, so unlocking a second tab does not evict the first.
export async function saveReload(identity: string, recipient: string, since: number) {
  const prior = await withStore<ReloadKey | undefined>("readonly", (s) => s.get(RELOAD_KEY));
  const key = prior?.since === since && prior.recipient === recipient ? prior.key : await createKey();
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const data = await crypto.subtle.encrypt({ name: "AES-GCM", iv }, key, new TextEncoder().encode(identity));
  await withStore("readwrite", (s) => {
    s.delete(RECORD);
    return s.put({ key, recipient, since } satisfies ReloadKey, RELOAD_KEY);
  });
  sessionStorage.setItem(TAB, toBase64(new Uint8Array([...iv, ...new Uint8Array(data)])));
}

export async function loadReload(since: number) {
  const navigation = performance.getEntriesByType("navigation")[0] as PerformanceNavigationTiming | undefined;
  const encoded = sessionStorage.getItem(TAB);
  if (!encoded) return null;
  // A new navigation can inherit sessionStorage from its opener.
  if (navigation?.type !== "reload") {
    sessionStorage.removeItem(TAB);
    return null;
  }
  const stored = await withStore<ReloadKey | undefined>("readonly", (s) => s.get(RELOAD_KEY));
  if (!stored || stored.since !== since) return null;
  const bytes = fromBase64(encoded);
  const plain = await crypto.subtle.decrypt({ name: "AES-GCM", iv: bytes.slice(0, 12) }, stored.key, bytes.slice(12));
  return { identity: new TextDecoder().decode(plain), recipient: stored.recipient };
}

export async function saveSession(identity: string, recipient: string): Promise<void> {
  const key = await createKey();
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const data = await crypto.subtle.encrypt({ name: "AES-GCM", iv }, key, new TextEncoder().encode(identity));
  const stored: Stored = { key, iv, data, recipient, expires: Date.now() + LIFETIME_MS };
  await withStore("readwrite", (s) => s.put(stored, RECORD));
}

/** The stored session, or null when there is none, it expired or it cannot be read. */
export async function loadSession(): Promise<{ identity: string; recipient: string } | null> {
  const stored = await withStore<Stored | undefined>("readonly", (s) => s.get(RECORD));
  if (!stored) return null;
  if (stored.expires <= Date.now()) {
    await clearSession();
    return null;
  }
  const plain = await crypto.subtle.decrypt({ name: "AES-GCM", iv: stored.iv }, stored.key, stored.data);
  return { identity: new TextDecoder().decode(plain), recipient: stored.recipient };
}

export async function clearSession(): Promise<void> {
  try {
    sessionStorage.removeItem(TAB);
  } catch {
    // Storage can be disabled independently of IndexedDB.
  }
  await withStore("readwrite", (s) => {
    s.delete(RELOAD_KEY);
    return s.delete(RECORD);
  });
}

// Serialize the whole read, compare and write across tabs, including network round trips.
const OFFLINE = "offline";
export const offlineStore: OfflineStore = {
  exclusive: (run) => (navigator.locks ? navigator.locks.request("keyfold-offline", run) : run()),
  async read() {
    if (!navigator.locks || !globalThis.indexedDB) return null;
    return (await withStore<OfflineCopy | undefined>("readonly", (s) => s.get(OFFLINE))) ?? null;
  },
  async write(copy) {
    if (!navigator.locks || !globalThis.indexedDB) throw new Error(t().offline.unsupported);
    if (!copy) {
      await withStore("readwrite", (s) => {
        s.delete(RELOAD_KEY);
        return s.delete(OFFLINE);
      });
      return;
    }
    await removeStaleEnrollment(copy);
    await withStore("readwrite", (s) => {
      // The seven-day auto-unlock key must never coexist with an offline vault.
      s.delete(RECORD);
      if (!copy.wrapped) s.delete(RELOAD_KEY);
      return s.put(copy, OFFLINE);
    });
  },
};
