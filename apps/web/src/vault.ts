// The web UI's single vault client, on the same origin as the server. Pages
// call these functions; the crypto and the API live in @keyfold/vault-core.
import {
  type BlobRef,
  type DepositChoice,
  type DepositConflict,
  type Entry,
  type Item,
  type OfflineHours,
  OfflineVaultClient,
  type Project,
  type ProjectEntry,
  type VaultSession,
} from "@keyfold/vault-core";

import { t } from "@/i18n";
import { isInstalledApp } from "@/lib/app-update";
import { clearSession, loadSession, offlineStore, saveSession } from "@/lib/session-store";

export * from "@keyfold/vault-core";

class WebVaultClient extends OfflineVaultClient {
  // Same origin: the session token lives in an HttpOnly cookie for 7 days.
  protected override useCookie = true;
  // Writes and deletes of the stored session run in order: a lock right after
  // an unlock must not be overtaken by the save.
  private persisting: Promise<void> = Promise.resolve();

  /** Takes back the session a previous tab or browser run left, if still valid. */
  async restore(): Promise<void> {
    const stored = await loadSession().catch(() => null);
    if (stored && !this.isUnlocked()) super.setSession(stored);
  }

  protected override setSession(session: VaultSession | null): void {
    super.setSession(session);
    // The vault still works in this tab if the browser refuses storage.
    this.persisting = this.persisting
      .then(() =>
        offlineStore.exclusive(async () => {
          if (!session || installed || (await offlineStore.read())) return clearSession();
          await saveSession(session.identity, session.recipient);
        }),
      )
      .catch(() => {});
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
export const localListing = () => client.localListing();

export const offlineState = client.offlineState;
export const subscribeOffline = client.subscribe;
export const configureOffline = (hours: OfflineHours | null, password: string) =>
  client.configureOffline(hours, password);
export const resolveOffline = (id: string, etag: string, name: string | null) => client.resolveOffline(id, etag, name);
export const unlockOffline = (password: string) => client.unlockOffline(password);
export async function unlockStatus(serverLogin = false) {
  if (!serverLogin && !client.isUnlocked() && (await client.offlineAvailable().catch(() => false))) {
    return { initialized: true, totp: false, offline: true };
  }
  return { ...(await client.status()), offline: false };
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
