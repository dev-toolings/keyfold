// The web UI's single vault client, on the same origin as the server. Pages
// call these functions; the crypto and the API live in @keyfold/vault-core.
import {
  type BlobRef,
  type DepositChoice,
  type DepositConflict,
  type Entry,
  type Item,
  NetworkError,
  type OfflineCopy,
  type OfflineHours,
  OfflineVaultClient,
  type Project,
  type ProjectEntry,
  type VaultSession,
} from "@keyfold/vault-core";

import { t } from "@/i18n";
import { isInstalledApp } from "@/lib/app-update";
import { type DeviceCopy, deviceMaterial, openDevice, registerDevice, wrapDevice } from "@/lib/device-unlock";
import { idle } from "@/lib/idle";
import { clearSession, loadReload, loadSession, offlineStore, saveReload, saveSession } from "@/lib/session-store";

export * from "@keyfold/vault-core";

class WebVaultClient extends OfflineVaultClient {
  // Same origin: the session token lives in an HttpOnly cookie for 7 days.
  protected override useCookie = true;
  // Writes and deletes of the stored session run in order: a lock right after
  // an unlock must not be overtaken by the save.
  private persisting: Promise<void> = Promise.resolve();

  /** Takes back the session a previous tab or browser run left, if still valid. */
  async restore(): Promise<void> {
    if (this.isUnlocked()) return;
    try {
      if (!idle.restore(Date.now()) || idle.startedAt === undefined) {
        await clearSession();
        return;
      }
      const copy = await offlineStore.read();
      const stored = installed || copy ? await loadReload(idle.startedAt) : await loadSession();
      if (!stored || this.isUnlocked() || !idle.remaining(Date.now(), false)) return;
      if (copy) {
        // Check the recipient, suspension and expiry under the offline lock.
        // Stay read-only until the server confirms the next refresh.
        await super.unlockLocal(async () => stored.identity);
      } else {
        super.setSession(stored);
      }
      if (!idle.remaining(Date.now(), false)) this.localLock();
    } catch {
      // Missing storage or an unusable copy leaves the normal unlock screen.
    }
  }

  override async unlock(password: string, code?: string, email?: string) {
    await super.unlock(password, code, email);
    await this.persisting;
  }

  protected override async unlockLocal(open: (copy: OfflineCopy) => Promise<string>) {
    await super.unlockLocal(open);
    this.startIdle();
    await this.persist();
  }

  override async configureOffline(hours: OfflineHours | null, password: string) {
    await super.configureOffline(hours, password);
    if (hours !== null) await this.persist();
  }

  /** Verify locally, without creating or replacing any session. */
  async verifyMaster(password: string): Promise<string> {
    const current = this.identity;
    if (!current) throw new Error(t().common.decryptFailed);
    const copy = this.offlineState().offline ? await offlineStore.read() : null;
    if (this.offlineState().offline && (!copy?.wrapped || (copy.hours && copy.expires <= Date.now()))) {
      throw new Error(t().common.decryptFailed);
    }
    const wrapped = copy
      ? { identity: copy.wrapped, recipient: copy.recipient }
      : await this.api<{ identity: string; recipient: string }>("GET", "/api/v1/identity");
    const id = await this.openIdentity(wrapped, password);
    if (id !== current || this.identity !== current) throw new Error(t().common.decryptFailed);
    return id;
  }

  async configureDevice(password: string, pin: string | null) {
    const current = this.identity;
    if (!current) throw new Error(t().common.decryptFailed);
    const copy: DeviceCopy | null = await offlineStore.read();
    if (!copy?.wrapped || copy.recipient !== this.recipient || (copy.hours && copy.expires <= Date.now()))
      throw new Error(t().offline.unsupported);
    const identity = await this.openIdentity({ identity: copy.wrapped, recipient: copy.recipient }, password);
    if (this.identity !== current || identity !== current) throw new Error(t().common.decryptFailed);
    let next: DeviceCopy["device"];
    if (pin !== null) {
      const id = await registerDevice();
      const material = await deviceMaterial(id, pin);
      next = await wrapDevice(copy, identity, id, !!pin, material);
    }
    await offlineStore.exclusive(async () => {
      const latest: DeviceCopy | null = await offlineStore.read();
      if (
        this.identity !== current ||
        latest?.wrapped !== copy.wrapped ||
        latest.device?.id !== copy.device?.id ||
        (latest.hours && latest.expires <= Date.now())
      )
        throw new Error(t().common.decryptFailed);
      if (next) latest.device = next;
      else delete latest.device;
      await offlineStore.write(latest);
    });
  }

  async unlockDevice(pin: string) {
    const copy: DeviceCopy | null = await offlineStore.read();
    const enrolled = copy?.device;
    if (!enrolled || enrolled.pin !== !!pin) throw new Error(t().offline.unsupported);
    const material = await deviceMaterial(enrolled.id, pin);
    await this.unlockLocal(async (current: DeviceCopy) => {
      if (this.isUnlocked() || current.device?.id !== enrolled.id) throw new Error(t().common.decryptFailed);
      return openDevice(current, material, () => offlineStore.write(current));
    });
  }

  webAuthn<T>(action: "list" | "register" | "confirm" | "login" | "verify" | "remove", body: unknown = {}) {
    return this.api<T>("POST", `/api/v1/webauthn/${action}`, body);
  }

  async signInWithPasskey(email: string) {
    const { id, options } = await this.webAuthn<{
      id: string;
      options: { publicKey: PublicKeyCredentialRequestOptionsJSON };
    }>("login", { email });
    const result = await navigator.credentials.get({
      publicKey: PublicKeyCredential.parseRequestOptionsFromJSON(options.publicKey),
    });
    if (!(result instanceof PublicKeyCredential)) throw new Error(t().common.decryptFailed);
    const wrapped = await this.webAuthn<{ identity: string; recipient: string }>("verify", {
      id,
      credential: result.toJSON(),
    });
    if (!wrapped?.identity || !wrapped?.recipient || this.isUnlocked()) throw new Error(t().common.decryptFailed);
    this.downloaded = wrapped;
  }

  generateRecoveryCodes(code: string) {
    return this.api<{ codes: string[] }>("POST", "/api/v1/totp/recovery", { code });
  }

  sessionsAPI<T>(path: "" | "/challenge" | "/revoke", body?: unknown) {
    return this.api<T>(body ? "POST" : "GET", `/api/v1/sessions${path}`, body);
  }

  localLock() {
    this.setSession(null);
  }

  protected override setSession(session: VaultSession | null): void {
    if (!session && !idle.end()) {
      // A newer session in another tab owns the persisted key.
      super.setSession(null);
      return;
    }
    super.setSession(session);
    if (session) this.startIdle();
    void this.persist();
  }

  private startIdle() {
    idle.begin(Date.now());
    window.dispatchEvent(new Event("keyfold:unlocked"));
  }

  private persist() {
    const { identity, recipient } = this;
    const since = idle.startedAt;
    // The vault still works in this tab if the browser refuses storage.
    this.persisting = this.persisting
      .then(() =>
        offlineStore.exclusive(async () => {
          if (!identity || !recipient || since === undefined) return clearSession();
          if (this.identity !== identity || !idle.remaining(Date.now(), false)) return;
          if (installed || (await offlineStore.read())) return saveReload(identity, recipient, since);
          await saveSession(identity, recipient);
        }),
      )
      .catch(() => {});
    return this.persisting;
  }

  protected override async unwrapIdentityForUnlock(wrappedIdentity: string, password: string): Promise<string | null> {
    const worker = new Worker(new URL("./unlock.worker.ts", import.meta.url), { type: "module" });
    try {
      return await new Promise<string | null>((resolve, reject) => {
        worker.onmessage = ({ data }: MessageEvent<string | null>) => resolve(data);
        worker.onerror = worker.onmessageerror = () => {
          reject(new Error(t().common.decryptFailed));
        };
        worker.postMessage({ wrappedIdentity, password });
      });
    } finally {
      worker.terminate();
    }
  }
}

export const installed = isInstalledApp();
const client = new WebVaultClient(offlineStore, installed);
export const familyAPI = client.familyAPI.bind(client);
export const webAuthn = client.webAuthn.bind(client);
export const signInWithPasskey = client.signInWithPasskey.bind(client);
export const trash = client.trash;
export const generateRecoveryCodes = client.generateRecoveryCodes.bind(client);
export const sessionsAPI = client.sessionsAPI.bind(client);
export const localListing = () => client.localListing();

export const offlineState = client.offlineState;
export const subscribeOffline = client.subscribe;
export const configureOffline = (hours: OfflineHours | null, password: string) =>
  client.configureOffline(hours, password);
export const resolveOffline = (id: string, etag: string, name: string | null) => client.resolveOffline(id, etag, name);
export const configureDevice = client.configureDevice.bind(client);
export async function deviceMode() {
  const copy: DeviceCopy | null = await offlineStore.read();
  return copy?.device ? (copy.device.pin ? "pin" : "platform") : null;
}
export const unlockDevice = client.unlockDevice.bind(client);
export const unlockOffline = client.unlockOffline.bind(client);
export const localLock = () => client.localLock();
export const verifyMaster = (password: string) => client.verifyMaster(password);
export async function unlockStatus(serverLogin = false) {
  if (serverLogin || client.isUnlocked()) return { ...(await client.status()), offline: false };
  const reason = await client.localAccess();
  if (reason === "available") return { initialized: true, totp: false, offline: true };
  try {
    return { ...(await client.status()), offline: false };
  } catch (error) {
    if (error instanceof NetworkError) throw new Error(t().offline.readiness[reason]);
    throw error;
  }
}

export const restoreSession = () => client.restore();
export const isUnlocked = () => client.isUnlocked();
export const status = () => client.status();
export const health = () => client.health();
export const requestSetupCode = (email: string) => client.requestSetupCode(email);
export const verifySetupCode = (code: string) => client.verifySetupCode(code);
export const create = (password: string, installToken?: string) => client.create(password, installToken);
export const hasDownloadedIdentity = () => client.hasDownloadedIdentity();
export const unlock = (password: string, code?: string, email?: string) => client.unlock(password, code, email);
export const changePassword = (current: string, next: string, code?: string) =>
  client.changePassword(current, next, code);
export const depositKeys = () => client.depositKeys();
export const createDepositKey = (name: string) => client.createDepositKey(name);
export const revokeDepositKey = (id: string) => client.revokeDepositKey(id);
export const processDeposits = (entries: Entry[]) => client.processDeposits(entries);
export const resolveDeposit = (c: DepositConflict, choice: DepositChoice, entries: Entry[]) =>
  client.resolveDeposit(c, choice, entries);
export const refreshCatalogs = (entries: Entry[]) => client.refreshCatalogs(entries);
export const totpSetup = () => client.totpSetup();
export const totpEnable = (code: string) => client.totpEnable(code);
export const totpDisable = (code: string) => client.totpDisable(code);
export const lock = () => client.lockDevice();
export const listItems = () => client.listItems();
export const saveItem = (entry: Entry | null, item: Item) => client.saveItem(entry, item);
export const prepareItemSave = (entry: Entry | null, item: Item) => client.prepareItemSave(entry, item);
export const createProject = (project: Project) => client.createProject(project);
export const saveProject = (entry: ProjectEntry, project: Project) => client.saveProject(entry, project);
export const deleteProject = (entry: ProjectEntry) => client.deleteProject(entry);
export const deleteItem = (entry: Entry, keep?: string[]) => client.deleteItem(entry, keep);
export const uploadAttachment = (name: string, data: Uint8Array) => client.uploadAttachment(name, data);
export const listAttachmentIds = () => client.listAttachmentIds();
export const downloadAttachment = (ref: BlobRef) => client.downloadAttachment(ref);
export const deleteAttachment = (id: string) => client.deleteAttachment(id);
