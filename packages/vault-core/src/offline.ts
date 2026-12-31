import {
  ConflictError,
  decryptEntries,
  LockedError,
  NetworkError,
  type StoredItem,
  VaultClient,
  type VaultSession,
} from "./client";
import type { Entry, Listing } from "./item";
import { messages } from "./messages";

export const offlineHours = [1, 24, 168] as const;
export type OfflineHours = (typeof offlineHours)[number];
type Pending = { record: StoredItem; base?: string; conflict?: boolean };

// Only ciphertext and synchronization metadata cross the storage boundary.
export type OfflineCopy = {
  recipient: string;
  wrapped: string;
  hours: OfflineHours;
  expires: number;
  items: StoredItem[];
  pending: Pending[];
};

export type OfflineStore = {
  exclusive<T>(run: () => Promise<T>): Promise<T>;
  read(): Promise<OfflineCopy | null>;
  write(copy: OfflineCopy | null): Promise<void>;
};

export type OfflineState = {
  hours?: OfflineHours;
  expires: number;
  offline: boolean;
  pending: number;
  conflicts: { id: string; etag: string; name: string }[];
};

const initial: OfflineState = { expires: 0, offline: false, pending: 0, conflicts: [] };

function localItems(copy: OfflineCopy) {
  const items = new Map(copy.items.map((row) => [row.id, row]));
  for (const change of copy.pending) if (!change.conflict) items.set(change.record.id, change.record);
  return [...items.values()];
}

function checkExpiry(copy: OfflineCopy) {
  if (!copy.wrapped || !(copy.expires > Date.now())) throw new LockedError(messages().offlineExpired);
}

/** The web client opts in per browser. The ordinary client never touches device storage. */
export class OfflineVaultClient extends VaultClient {
  private state = initial;
  private listeners = new Set<() => void>();

  constructor(private readonly store: OfflineStore) {
    super();
  }

  readonly offlineState = () => this.state;
  readonly subscribe = (fn: () => void) => {
    this.listeners.add(fn);
    return () => this.listeners.delete(fn);
  };

  private publish(state: OfflineState) {
    this.state = state;
    for (const fn of this.listeners) fn();
  }

  protected override setSession(session: VaultSession | null) {
    super.setSession(session);
    if (!session) this.publish(initial);
  }

  protected override sessionRejected() {
    const recipient = this.recipient;
    super.sessionRejected();
    // A rejected cookie must not let the next offline open revive that access.
    // Keep unsent ciphertext for the next authenticated login.
    void this.store
      .exclusive(async () => {
        const copy = await this.store.read();
        if (copy && copy.recipient === recipient) await this.store.write({ ...copy, wrapped: "", expires: 0 });
      })
      .catch(() => {});
  }

  private checkSession(recipient: string) {
    if (!this.identity) throw new LockedError(messages().sessionExpired);
    if (this.recipient !== recipient) throw new Error(messages().identityMismatch);
    return this.identity;
  }

  async offlineAvailable(): Promise<boolean> {
    return this.store.exclusive(async () => {
      const copy = await this.store.read();
      if (!copy) return false;
      checkExpiry(copy);
      return true;
    });
  }

  async unlockOffline(password: string): Promise<void> {
    await this.store.exclusive(async () => {
      const copy = await this.store.read();
      if (!copy) throw new Error(messages().offlineUnavailable);
      checkExpiry(copy);
      const identity = await this.openIdentity({ identity: copy.wrapped, recipient: copy.recipient }, password);
      checkExpiry(copy);
      // A local unlock must never create a persistent browser session.
      super.setSession({ identity, recipient: copy.recipient });
      this.publish({
        ...initial,
        offline: true,
        expires: copy.expires,
        hours: copy.hours,
        pending: copy.pending.length,
      });
    });
  }

  async configureOffline(hours: OfflineHours | null, password: string): Promise<void> {
    await this.store.exclusive(async () => {
      const current = await this.store.read();
      if (current?.pending.length) throw new Error(messages().pendingChanges);
      if (hours === null) {
        await this.store.write(null);
        if (this.state.offline) this.setSession(null);
        else this.publish(initial);
        return;
      }
      if (!offlineHours.includes(hours)) throw new Error(messages().offlineUnavailable);
      const items = await this.api<StoredItem[]>("GET", "/api/v1/items");
      const wrapped = await this.api<{ identity: string; recipient: string }>("GET", "/api/v1/identity");
      const identity = await this.openIdentity(wrapped, password);
      if (identity !== this.checkSession(wrapped.recipient)) throw new Error(messages().identityMismatch);
      const expires = Date.now() + hours * 3600000;
      await this.store.write({
        recipient: wrapped.recipient,
        wrapped: wrapped.identity,
        hours,
        expires,
        items,
        pending: [],
      });
      this.publish({ ...initial, expires, hours });
    });
  }

  protected override async replaceIdentity(identity: string, code?: string) {
    await this.store.exclusive(async () => {
      const copy = await this.store.read();
      if (!copy) return super.replaceIdentity(identity, code);
      this.checkSession(copy.recipient);
      if (copy.pending.length) throw new Error(messages().pendingChanges);
      // A lost PUT response leaves local unlock suspended until the next authenticated refresh.
      await this.store.write({ ...copy, wrapped: "", expires: 0 });
      this.publish({ ...initial, hours: copy.hours });
      await super.replaceIdentity(identity, code);
      try {
        await this.store.write({ ...copy, wrapped: identity });
      } catch {
        throw new Error(messages().passwordChangedOfflineSuspended);
      }
      this.publish({ ...initial, hours: copy.hours, expires: copy.expires });
    });
  }

  override async listItems(): Promise<Listing> {
    return this.store.exclusive(async () => {
      const copy = await this.store.read().catch((error) => {
        // Browsers that refuse IndexedDB can still use the server.
        if (this.state.hours) throw error;
        return null;
      });
      if (!copy) {
        if (this.state.offline) {
          this.setSession(null);
          throw new LockedError(messages().offlineExpired);
        }
        this.publish(initial);
        return super.listItems();
      }
      const identity = this.checkSession(copy.recipient);
      let offline = false;
      let refreshed = false;
      let unreadable: string[] = [];
      try {
        const items = await this.api<StoredItem[]>("GET", "/api/v1/items");
        const wrapped = await this.api<{ identity: string; recipient: string }>("GET", "/api/v1/identity");
        this.checkSession(wrapped.recipient);
        copy.items = items;
        copy.wrapped = wrapped.identity;
        copy.expires = Date.now() + copy.hours * 3600000;
        refreshed = true;
        if (copy.pending.length) unreadable = await this.sync(copy, identity);
      } catch (error) {
        if (!(error instanceof NetworkError)) throw error;
        if (!copy.wrapped || !(copy.expires > Date.now())) {
          this.setSession(null);
          throw new LockedError(messages().offlineExpired);
        }
        offline = true;
      }
      const listing = await decryptEntries(localItems(copy), identity);
      // A pending edit may mask an unreadable server row with the same ID.
      listing.unreadable = [...new Set([...listing.unreadable, ...unreadable])].sort();
      const conflicts = copy.pending.filter((p) => p.conflict).map((p) => p.record);
      const local = await decryptEntries(conflicts, identity);
      this.checkSession(copy.recipient);
      if (refreshed) await this.store.write(copy);
      this.publish({
        offline,
        hours: copy.hours,
        expires: copy.expires,
        pending: copy.pending.length,
        conflicts: local.entries.map(({ id, etag, item }) => ({ id, etag, name: item.name })),
      });
      return listing;
    });
  }

  protected override async writePrepared(record: StoredItem, base?: string): Promise<string> {
    if (!this.state.offline) return super.writePrepared(record, base);
    return this.store.exclusive(async () => {
      const copy = await this.store.read();
      if (!copy?.wrapped || !(copy.expires > Date.now())) {
        this.setSession(null);
        throw new LockedError(messages().offlineExpired);
      }
      this.checkSession(copy.recipient);
      const previous = copy.pending.find((p) => p.record.id === record.id);
      if (previous?.conflict || localItems(copy).find((row) => row.id === record.id)?.etag !== base) {
        throw new ConflictError(messages().itemChangedElsewhere);
      }
      // Repeated offline edits keep the first server ETag (or create-only condition).
      if (previous) previous.record = record;
      else copy.pending.push({ record, base });
      await this.store.write(copy);
      this.publish({ ...this.state, pending: copy.pending.length });
      return record.id;
    });
  }

  private async sync(copy: OfflineCopy, identity: string) {
    const remote = await decryptEntries(copy.items, identity);
    const local = await decryptEntries(
      copy.pending.map((p) => p.record),
      identity,
    );
    if (remote.unreadable.length || local.unreadable.length) return [...remote.unreadable, ...local.unreadable];
    if (local.entries.length !== copy.pending.length) throw new Error(messages().pendingChanges);
    for (const pending of [...copy.pending]) {
      const { record, base } = pending;
      const current = copy.items.find((row) => row.id === record.id);
      const entry = local.entries.find((row) => row.id === record.id) as Entry;
      this.checkSession(copy.recipient);
      if (current?.etag !== record.etag) {
        if (
          pending.conflict ||
          current?.etag !== base ||
          remote.entries.some((e) => e.id !== record.id && e.item.name === entry.item.name)
        ) {
          pending.conflict = true;
          continue;
        }
        if (!/^[a-f0-9]{32}$/.test(record.id) || (base !== undefined && !/^[a-f0-9]{64}$/.test(base))) {
          throw new Error(messages().pendingChanges);
        }
        try {
          await super.writePrepared(record, base);
        } catch (error) {
          if (!(error instanceof ConflictError)) throw error;
          pending.conflict = true;
          continue;
        }
        copy.items = [...copy.items.filter((row) => row.id !== record.id), record];
        remote.entries = [...remote.entries.filter((row) => row.id !== record.id), entry];
      }
      copy.pending.splice(copy.pending.indexOf(pending), 1);
      await this.store.write(copy);
    }
    return [];
  }

  /** Resolve exactly the version shown. A new name always means a separate create-only write. */
  async resolveOffline(id: string, etag: string, name: string | null) {
    await this.store.exclusive(async () => {
      const copy = await this.store.read();
      const change = copy?.pending.find((p) => p.conflict && p.record.id === id && p.record.etag === etag);
      if (!copy || !change) throw new ConflictError(messages().itemChangedElsewhere);
      const identity = this.checkSession(copy.recipient);
      if (this.state.offline) checkExpiry(copy);
      if (name === null) copy.pending.splice(copy.pending.indexOf(change), 1);
      else {
        const listing = await decryptEntries(localItems(copy), identity);
        if (!name.trim() || listing.entries.some((e) => e.item.name === name.trim()))
          throw new ConflictError(messages().nameTaken);
        const [entry] = (await decryptEntries([change.record], identity)).entries;
        const item = { ...entry.item, name: name.trim(), attachments: undefined };
        change.record = await this.prepareRecord(null, item, copy.recipient);
        delete change.base;
        delete change.conflict;
      }
      this.checkSession(copy.recipient);
      await this.store.write(copy);
    });
  }
}
