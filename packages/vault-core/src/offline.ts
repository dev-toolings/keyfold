import { identityToRecipient } from "age-encryption";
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

// Zero means the encrypted copy is kept until sign-out. A missing wrapper still suspends unlock.
export const offlineHours = [0, 1, 24, 168] as const;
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
  syncedAt?: number;
  partial?: boolean;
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
  storageError?: boolean;
  syncedAt?: number;
  partial?: boolean;
  count?: number;
  pending: number;
  conflicts: { id: string; etag: string; name: string }[];
};

const initial: OfflineState = { expires: 0, offline: false, pending: 0, conflicts: [] };

export function copyStatus(state: OfflineState, now = Date.now()) {
  if (state.storageError) return "storageError";
  if (state.hours === undefined) return "missing";
  if (state.expires && now >= state.expires) return "expired";
  if (state.partial) return "partial";
  if (!state.syncedAt) return "unknown";
  if (now - state.syncedAt >= 86400000 || now < state.syncedAt) return "stale";
  return "ready";
}

function localItems(copy: OfflineCopy) {
  const items = new Map(copy.items.map((row) => [row.id, row]));
  for (const change of copy.pending) if (!change.conflict) items.set(change.record.id, change.record);
  return [...items.values()];
}

function expiresAt(hours: OfflineHours) {
  return hours === 0 ? 0 : Date.now() + hours * 3600000;
}

function available(copy: OfflineCopy | null): copy is OfflineCopy {
  return !!copy?.wrapped && (copy.hours === 0 || copy.expires > Date.now());
}

function checkExpiry(copy: OfflineCopy) {
  if (!available(copy)) throw new LockedError(messages().offlineExpired);
}

/** Installed apps retain the authenticated inventory. Browser tabs can opt in. */
export class OfflineVaultClient extends VaultClient {
  private state = initial;
  private listeners = new Set<() => void>();

  constructor(
    private readonly store: OfflineStore,
    private readonly installed = false,
    baseURL = "",
  ) {
    super(baseURL);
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

  /** Locked views get a reason, never an item count or a list of names. */
  async localAccess(): Promise<"available" | "expired" | "storageError" | "missing" | "rejected"> {
    try {
      return await this.store.exclusive(async () => {
        const copy = await this.store.read();
        if (!copy) return "missing" as const;
        if (!copy.wrapped) return "rejected" as const;
        return available(copy) ? ("available" as const) : ("expired" as const);
      });
    } catch {
      return "storageError";
    }
  }

  async offlineAvailable(): Promise<boolean> {
    return this.store.exclusive(async () => available(await this.store.read()));
  }

  /** Read before making any request, even if the device reports that it is online. */
  async localListing(): Promise<Listing> {
    const copy = await this.store.read();
    if (!available(copy)) {
      this.setSession(null);
      throw new LockedError(messages().offlineExpired);
    }
    const identity = this.checkSession(copy.recipient);
    const listing = await decryptEntries(localItems(copy), identity);
    this.checkSession(copy.recipient);
    this.publish({
      ...this.state,
      count: listing.entries.length,
      partial: !!copy.partial || listing.unreadable.length > 0,
    });
    return listing;
  }

  /** Locking a trusted device forgets the decrypted key and keeps its server session. */
  async lockDevice() {
    if (this.state.hours === undefined) return this.lock();
    this.setSession(null);
  }

  async unlockOffline(password: string): Promise<void> {
    return this.unlockLocal((copy) =>
      this.openIdentity({ identity: copy.wrapped, recipient: copy.recipient }, password),
    );
  }

  protected async unlockLocal(open: (copy: OfflineCopy) => Promise<string>): Promise<void> {
    await this.store.exclusive(async () => {
      const copy = await this.store.read();
      if (!copy) throw new Error(messages().offlineUnavailable);
      checkExpiry(copy);
      const identity = await open(copy);
      if ((await identityToRecipient(identity)) !== copy.recipient) throw new Error(messages().identityMismatch);
      checkExpiry(copy);
      // A local unlock must never create a persistent browser session.
      super.setSession({ identity, recipient: copy.recipient });
      this.publish({
        ...initial,
        offline: true,
        expires: copy.expires,
        hours: copy.hours,
        pending: copy.pending.length,
        syncedAt: copy.syncedAt,
        partial: copy.partial,
      });
    });
  }

  async configureOffline(hours: OfflineHours | null, password: string): Promise<void> {
    await this.store.exclusive(async () => {
      const current = await this.store.read();
      if (current?.pending.length) throw new Error(messages().pendingChanges);
      if (hours === null) {
        await this.store.write(null);
        await this.lock();
        return;
      }
      if (this.readOnly) throw new Error(messages().offlineReadOnly);
      if (!offlineHours.includes(hours)) throw new Error(messages().offlineUnavailable);
      const items = await this.api<StoredItem[]>("GET", "/api/v1/items");
      const wrapped = await this.api<{ identity: string; recipient: string }>("GET", "/api/v1/identity");
      const identity = await this.openIdentity(wrapped, password);
      if (identity !== this.checkSession(wrapped.recipient)) throw new Error(messages().identityMismatch);
      const listing = await decryptEntries(items, identity);
      this.checkSession(wrapped.recipient);
      const partial = listing.unreadable.length > 0;
      const syncedAt = partial ? current?.syncedAt : Date.now();
      const expires = expiresAt(hours);
      await this.store.write({
        recipient: wrapped.recipient,
        wrapped: wrapped.identity,
        hours,
        expires,
        items,
        syncedAt,
        partial,
        pending: [],
      });
      this.checkSession(wrapped.recipient);
      this.publish({ ...initial, expires, hours, syncedAt, partial, count: listing.entries.length });
    });
  }

  protected override async replaceIdentity(identity: string, code?: string) {
    if (this.readOnly) throw new Error(messages().offlineReadOnly);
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
      this.publish({
        ...initial,
        hours: copy.hours,
        expires: copy.expires,
        syncedAt: copy.syncedAt,
        partial: copy.partial,
      });
    });
  }

  override async listItems(): Promise<Listing> {
    return this.store.exclusive(async () => {
      let copy: OfflineCopy | null;
      try {
        copy = await this.store.read();
      } catch (error) {
        this.publish({ ...this.state, storageError: true });
        if (this.state.hours !== undefined) throw error;
        return super.listItems();
      }
      if (!copy) {
        if (this.state.offline) {
          this.setSession(null);
          throw new LockedError(messages().offlineExpired);
        }
        if (!this.installed) {
          this.publish(initial);
          return super.listItems();
        }
        // Only a successful authenticated inventory can enroll an installed app.
        if (!this.recipient) throw new LockedError(messages().sessionExpired);
        copy = { recipient: this.recipient, hours: 0, expires: 0, wrapped: "", items: [], pending: [] };
      }
      const identity = this.checkSession(copy.recipient);
      let offline = false;
      let refreshed = false;
      let unreadable: string[] = [];
      try {
        const items = await this.api<StoredItem[]>("GET", "/api/v1/items", undefined, undefined, "refresh");
        const wrapped = await this.api<{ identity: string; recipient: string }>(
          "GET",
          "/api/v1/identity",
          undefined,
          undefined,
          "refresh",
        );
        this.checkSession(wrapped.recipient);
        copy.items = items;
        copy.wrapped = wrapped.identity;
        copy.expires = expiresAt(copy.hours);
        refreshed = true;
        if (copy.pending.length) unreadable = await this.sync(copy, identity);
      } catch (error) {
        if (!(error instanceof NetworkError)) throw error;
        if (!copy.wrapped) throw error;
        if (!available(copy)) {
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
      if (refreshed) {
        copy.partial = offline || listing.unreadable.length > 0 || local.unreadable.length > 0;
        if (!copy.partial) copy.syncedAt = Date.now();
        try {
          await this.store.write(copy);
        } catch (error) {
          this.publish({ ...this.state, storageError: true });
          if (this.state.hours !== undefined || copy.pending.length) throw error;
          return listing;
        }
      }
      this.checkSession(copy.recipient);
      this.publish({
        offline,
        syncedAt: copy.syncedAt,
        partial: copy.partial || listing.unreadable.length > 0,
        count: listing.entries.length,
        hours: copy.hours,
        expires: copy.expires,
        pending: copy.pending.length,
        conflicts: local.entries.map(({ id, etag, item }) => ({ id, etag, name: item.name })),
      });
      return listing;
    });
  }

  protected override get readOnly() {
    return this.state.offline;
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
          await super.writePrepared(record, base, "replay");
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
      if (this.state.offline) throw new Error(messages().offlineReadOnly);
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
