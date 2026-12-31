// Keeps the unlocked vault across tabs and browser restarts for 7 days, as
// long as the server's session cookie. The decrypted identity is stored
// encrypted with an AES-GCM key the browser made with extractable: false: a
// script running in the page could use it, but nothing can read the key out,
// and the profile on disk holds no identity in clear. Locking deletes both.
import type { OfflineCopy, OfflineStore } from "@keyfold/vault-core";
import { t } from "@/i18n";
import { removeStaleEnrollment } from "./device-unlock";

const DB_NAME = "keyfold";
const STORE = "session";
const RECORD = "current";
const LIFETIME_MS = 7 * 24 * 60 * 60 * 1000; // the server's cookie lifetime

type Stored = { key: CryptoKey; iv: Uint8Array<ArrayBuffer>; data: ArrayBuffer; recipient: string; expires: number };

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

export async function saveSession(identity: string, recipient: string): Promise<void> {
  const key = await crypto.subtle.generateKey({ name: "AES-GCM", length: 256 }, false, ["encrypt", "decrypt"]);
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
  await withStore("readwrite", (s) => s.delete(RECORD));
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
      await withStore("readwrite", (s) => s.delete(OFFLINE));
      return;
    }
    await removeStaleEnrollment(copy);
    await withStore("readwrite", (s) => {
      // The seven-day auto-unlock key must never coexist with an offline vault.
      s.delete(RECORD);
      return s.put(copy, OFFLINE);
    });
  },
};
