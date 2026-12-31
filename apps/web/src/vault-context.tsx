// Decrypted entries shared by the unlocked pages. A LockedError (401 while
// unlocked) sends the user back to /personal/unlock and remembers the current page.
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  useSyncExternalStore,
} from "react";
import { Navigate, useLocation, useNavigate } from "react-router";
import { useVaultChanges } from "@/hooks/use-vault-changes";
import { t } from "@/i18n";
import { classificationKey } from "@/lib/classification";
import { errorMessage } from "@/lib/labels";
import {
  forgetProjectRename,
  inspectProjectRename,
  newProjectRename,
  ProjectRenameConflict,
  ProjectRenameUnverified,
  readProjectRename,
  rememberProjectRename,
} from "@/lib/project-rename";
import { removeAddress } from "@/lib/structured-fields";
import * as vault from "@/vault";
import { type Filter, flaggedIds } from "@/vault";

/** Fields available in the item form. */
export type Draft = Pick<vault.Item, "name" | "kind" | "value" | "note" | "environment" | "archived" | "reprompt"> &
  Required<
    Pick<vault.Item, "username" | "urls" | "totp" | "fields" | "favorite" | "folder" | "project" | "attachments">
  >;

/** The draft of a stored item, or of a new one. */
export function toDraft(item?: vault.Item): Draft {
  return {
    name: item?.name ?? "",
    kind: item?.kind ?? "login",
    value: item?.value ?? "",
    note: item?.note ?? "",
    username: item?.username ?? "",
    urls: item?.urls ?? [],
    totp: item?.totp ?? "",
    fields: item?.fields ?? [],
    favorite: item?.favorite ?? false,
    archived: item?.archived,
    reprompt: item?.reprompt,
    folder: item?.folder ?? "",
    project: item?.project ?? "",
    environment: item?.environment,
    attachments: item?.attachments ?? [],
  };
}

/** Empty optional fields are left out of the stored item. */
function compact(draft: Draft): Partial<vault.Item> {
  let urls = draft.urls.map((u) => u.trim());
  let fields = draft.fields.filter((f) => f.name.trim());
  for (let i = urls.length - 1; i >= 0; i--) if (!urls[i]) ({ urls, fields } = removeAddress(urls, fields, i));
  return {
    ...draft,
    username: draft.username || undefined,
    urls: urls.length ? urls : undefined,
    totp: draft.totp.trim() || undefined,
    fields: fields.length ? fields : undefined,
    favorite: draft.favorite || undefined,
    archived: draft.archived || undefined,
    reprompt: draft.reprompt || undefined,
    folder: draft.folder.trim() || undefined,
    project: draft.project.trim() || undefined,
    attachments: draft.attachments.length ? draft.attachments : undefined,
  };
}

type ItemSaveAttempt = {
  edited: vault.Entry | null;
  target: vault.Entry | null;
  item: vault.Item;
  write: vault.PreparedItemSave;
};

/** Kept by the form for as long as it can retry a write with an unknown outcome. */
export type ItemSaveState = { entries: readonly vault.Entry[]; pending?: ItemSaveAttempt };

function confirmsWrite(entries: readonly vault.Entry[], write: vault.PreparedItemSave): boolean {
  return entries.some(({ id, etag }) => id === write.id && etag === write.etag);
}

type VaultContext = {
  entries: vault.Entry[];
  projects: vault.ProjectEntry[];
  /** Items still stored in an older format: `kf migrate -apply` rewrites them. */
  oldFormat: number;
  /**
   * Ids of the items that could not be read: they are in no list, and the vault
   * is read-only while there is one (save, remove and attach fail with an error).
   */
  unreadable: string[];
  device: vault.OfflineState;
  synchronize: () => Promise<void>;
  loading: boolean;
  hasListing: boolean;
  checkingConnection: boolean;
  error: string;
  /** Reference date for every statistic, taken when the entries were loaded. */
  now: Date;
  flags: Record<Filter, Set<string>>;
  /** Saves a draft and returns the id it was stored under, or null on failure (error is set). */
  save: (id: string | null, draft: Draft, state?: ItemSaveState) => Promise<string | null>;
  removeProject: (name: string, id?: string) => Promise<void>;
  /** Renames a project and every item filed under it; a change of case alone is allowed. */
  renameProject: (name: string, newName: string, id?: string) => Promise<void>;
  createProject: (fields: Pick<vault.Project, "name" | "specialty" | "languages" | "tags">) => Promise<void>;
  remove: (id: string) => Promise<boolean>;
  /** Encrypts and uploads a file; the caller lists the ref in a draft. Null on failure. */
  attach: (file: File) => Promise<vault.BlobRef | null>;
  /** Decrypts an attachment and hands it to the browser as a download. */
  download: (ref: vault.BlobRef) => Promise<void>;
  lock: () => Promise<void>;
  /** Deposits of agents whose name holds another value: the owner chooses. */
  depositConflicts: vault.DepositConflict[];
  /** Names the deposits added to the vault when it was opened. */
  depositsAdded: string[];
  resolveDeposit: (conflict: vault.DepositConflict, choice: vault.DepositChoice) => Promise<boolean>;
};

const Context = createContext<VaultContext | null>(null);

export function useVault(): VaultContext {
  const ctx = useContext(Context);
  if (!ctx) throw new Error("useVault outside VaultProvider");
  return ctx;
}

export function VaultProvider({ children }: { children: ReactNode }) {
  const navigate = useNavigate();
  const location = useLocation();
  const device = useSyncExternalStore(vault.subscribeOffline, vault.offlineState);
  const [entries, setEntries] = useState<vault.Entry[]>([]);
  const [projects, setProjects] = useState<vault.ProjectEntry[]>([]);
  const [unreadable, setUnreadable] = useState<string[]>([]);
  const [now, setNow] = useState(() => new Date());
  const [hasListing, setHasListing] = useState(false);
  const [initialSync, setInitialSync] = useState(true);
  const loading = initialSync && !hasListing;
  // The local copy is read-only immediately. Connectivity is still unknown
  // until the first refresh finishes, even after the records are visible.
  const checkingConnection = device.offline && initialSync;
  const [error, setError] = useState("");
  const [depositConflicts, setDepositConflicts] = useState<vault.DepositConflict[]>([]);
  const [depositsAdded, setDepositsAdded] = useState<string[]>([]);

  const run = useCallback(
    async <T,>(action: () => Promise<T>): Promise<T | null> => {
      setError("");
      try {
        return await action();
      } catch (e) {
        if (e instanceof vault.LockedError) navigate("/personal/unlock", { replace: true, state: { from: location } });
        else setError(errorMessage(e));
        return null;
      }
    },
    [navigate, location],
  );

  const display = useCallback((listing: vault.Listing) => {
    setHasListing(true);
    setEntries(listing.entries);
    setProjects(listing.projects);
    setUnreadable(listing.unreadable);
    setNow(new Date());
  }, []);

  // Publish only a synchronized inventory to the deposit keys.
  const reload = useCallback(async () => {
    const listing = await vault.listItems();
    display(listing);
    if (vault.offlineState().offline) return listing;
    try {
      await vault.refreshCatalogs(listing.entries);
    } catch (e) {
      if (e instanceof vault.LockedError) throw e;
      setError(t().vaultErrors.catalogNotUpdated(errorMessage(e)));
    }
    return listing;
  }, [display]);

  // Deposits of agents enter the vault when it opens, then each deposit key gets
  // the item names it may list. A vault with an unreadable item is left alone:
  // a deposit could take that item's name. A failure here keeps the vault usable.
  const settleDeposits = useCallback(
    async (listing: vault.Listing) => {
      if (vault.offlineState().offline || listing.unreadable.length > 0) return;
      try {
        const report = await vault.processDeposits(listing.entries);
        if (report.reload) await reload();
        if (report.incomplete) {
          setError(t().vaultErrors.depositsWaiting);
        }
        setDepositsAdded(report.added);
        setDepositConflicts(report.conflicts);
      } catch (e) {
        if (e instanceof vault.LockedError) throw e;
        setError(t().vaultErrors.depositsNotProcessed(errorMessage(e)));
      }
    },
    [reload],
  );

  // biome-ignore lint/correctness/useExhaustiveDependencies: load once on mount
  useEffect(() => {
    run(async () => {
      // Render local records before the first request to the self-hosted server.
      if (vault.offlineState().offline) {
        display(await vault.localListing());
      }
      await settleDeposits(await reload());
    }).finally(() => setInitialSync(false));
  }, []);

  const synchronize = useCallback(async () => {
    await run(reload);
  }, [run, reload]);

  useVaultChanges(!initialSync && !device.offline && !device.pending, synchronize);

  useEffect(() => {
    if (device.hours === undefined) return;
    const refresh = () => {
      if (!vault.isUnlocked()) return;
      if (device.offline && device.expires > 0 && Date.now() >= device.expires) {
        void vault.lock();
        navigate("/personal/unlock", { replace: true, state: { from: location } });
      } else void synchronize();
    };
    const resume = () => {
      if (document.visibilityState === "visible") refresh();
    };
    const expiry = device.expires ? window.setTimeout(refresh, Math.max(0, device.expires - Date.now())) : undefined;
    // The browser may stay online while the vault server alone is unreachable.
    const retry = window.setInterval(
      () => {
        if (navigator.onLine && document.visibilityState === "visible") refresh();
      },
      device.offline ? 30000 : 5 * 60000,
    );
    window.addEventListener("online", refresh);
    window.addEventListener("offline", refresh);
    document.addEventListener("visibilitychange", resume);
    return () => {
      window.clearTimeout(expiry);
      window.clearInterval(retry);
      window.removeEventListener("online", refresh);
      window.removeEventListener("offline", refresh);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [device.hours, device.offline, device.expires, synchronize, navigate, location]);

  // The name and the attachments of an item that cannot be read are unknown:
  // a write could take its name, or delete a file it still lists. Reading stays
  // possible; writing waits for the item to be readable again or gone. The
  // vault is listed anew before each write: another client may have stored
  // such an item since this page loaded, and a listing that fails proves
  // nothing. The entries on screen are left alone, with their ETags: a write
  // over an item changed elsewhere must still be refused as a conflict.
  const writable = useCallback(async () => {
    if (vault.offlineState().offline) throw new Error(t().offline.onlineOnly);
    const listing = await vault.listItems();
    if (vault.offlineState().offline) throw new Error(t().offline.onlineOnly);
    setUnreadable(listing.unreadable);
    if (listing.unreadable.length > 0) {
      throw new Error(t().vaultErrors.readOnly);
    }
    return listing;
  }, []);

  const save = useCallback(
    (id: string | null, draft: Draft, state?: ItemSaveState) =>
      run(async () => {
        const { entries: fresh } = await writable();
        const pageEntries = state?.entries ?? entries;
        const pending = state?.pending;
        let attempt = pending;
        if (!attempt) {
          // A name is unique: saving under an existing name overwrites that item, like `kf set`.
          const edited = pageEntries.find((e) => e.id === id) ?? null;
          const target = vault.selectSaveTarget(pageEntries, fresh, id, draft.name);
          if (
            target &&
            target.id !== id &&
            classificationKey(target.item.project ?? "") !== classificationKey(draft.project)
          ) {
            throw new Error(t().vaultErrors.nameInOtherView);
          }
          if (target?.item.reprompt && target.id !== id) throw new vault.ConflictError(t().item.nameTaken);
          const stamp = new Date().toISOString();
          // Keep fields outside the form from the original item or the overwrite target.
          const base = edited?.item ?? target?.item;
          const merged = {
            ...base,
            ...compact(draft),
            value: base?.value ?? "",
            v: vault.ITEM_VERSION,
            created_at: base ? vault.createdAt(base) : stamp,
            updated_at: stamp,
          } as vault.Item;
          const item = vault.withValue(merged, draft.value, stamp);
          attempt = { edited, target, item, write: await vault.prepareItemSave(target, item) };
        }
        const { edited, target, item, write } = attempt;
        const saved = write.id;
        if (!pending || !confirmsWrite(fresh, write)) {
          if (pending) {
            const current = fresh.find((e) => e.id === saved);
            const nameTarget = vault.selectSaveTarget(pageEntries, fresh, id, item.name);
            if (current?.etag !== target?.etag || nameTarget?.id !== target?.id) {
              throw new vault.ConflictError(t().vaultErrors.changedSinceSend);
            }
          }
          try {
            await write.write();
          } catch (e) {
            if (
              !pending &&
              (vault.offlineState().offline || e instanceof vault.ConflictError || e instanceof vault.LockedError)
            )
              throw e;
            if (state) state.pending = attempt;
            if (e instanceof vault.LockedError) throw e;
            const listing = await vault.listItems().catch((error: unknown) => {
              if (error instanceof vault.LockedError) throw error;
              return null;
            });
            if (!listing || !confirmsWrite(listing.entries, write)) {
              throw new Error(t().vaultErrors.cannotConfirmSave);
            }
          }
        }
        if (state) delete state.pending;

        // A confirmed write stays visible even if the follow-up listing fails.
        setEntries((current) =>
          [
            ...current.filter((entry) => entry.id !== saved),
            { id: saved, item, etag: write.etag, oldFormat: false },
          ].sort((a, b) => a.item.name.localeCompare(b.item.name)),
        );
        const previousAttachments = [...(edited?.item.attachments ?? []), ...(target?.item.attachments ?? [])];
        const kept = new Set(item.attachments?.map((a) => a.id));
        const dropped = new Set(previousAttachments.filter((a) => !kept.has(a.id)).map((a) => a.id));
        const warnings: string[] = [];
        try {
          if (edited && saved !== edited.id) {
            // Defer all attachment deletion until a fresh inventory proves it safe.
            await vault.deleteItem(
              edited,
              edited.item.attachments?.map((a) => a.id),
            );
            setEntries((current) => current.filter((entry) => entry.id !== edited.id));
          }
        } catch (e) {
          warnings.push(t().vaultErrors.oldCopyNotDeleted(errorMessage(e)));
        }
        try {
          const listing = await reload();
          if (dropped.size && !vault.offlineState().offline && listing.unreadable.length === 0) {
            const referenced = new Set(listing.entries.flatMap(({ item }) => item.attachments?.map((a) => a.id) ?? []));
            for (const id of dropped) if (!referenced.has(id)) await vault.deleteAttachment(id);
          }
        } catch (e) {
          warnings.push(t().vaultErrors.refreshIncomplete(errorMessage(e)));
        }
        if (warnings.length) setError(t().vaultErrors.saveConfirmed(warnings.join(" ")));
        return saved;
      }),
    [entries, run, reload, writable],
  );

  const createProject = useCallback<VaultContext["createProject"]>(
    async (fields) => {
      try {
        const fresh = await writable();
        const key = classificationKey(fields.name);
        if (fresh.projects.some(({ project }) => project.name_key === key)) {
          setProjects(fresh.projects);
          throw new Error(t().vaultErrors.projectNameTaken);
        }
        const now = new Date().toISOString();
        const project: vault.Project = {
          ...fields,
          v: vault.PROJECT_VERSION,
          kind: "project",
          name_key: key,
          created_at: now,
          updated_at: now,
        };
        const id = await vault.createProject(project);
        setProjects((current) => [...current.filter((entry) => entry.id !== id), { id, project }]);
      } catch (error) {
        if (error instanceof vault.LockedError) {
          navigate("/personal/unlock", { replace: true, state: { from: location } });
        }
        throw error;
      }
    },
    [location, navigate, writable],
  );

  const removeProject = useCallback(
    async (name: string, id?: string) => {
      const key = classificationKey(name);
      let detached = 0;
      try {
        const fresh = await writable();
        const target = fresh.projects.find((entry) => entry.project.name_key === key);
        if (target && target.id !== id) {
          await reload();
          throw new Error(t().vaultErrors.projectChanged);
        }
        try {
          for (const entry of fresh.entries) {
            if (classificationKey(entry.item.project ?? "") === key) {
              await vault.saveItem(entry, { ...entry.item, project: undefined, updated_at: new Date().toISOString() });
              detached++;
            }
          }
          if (target) await vault.deleteProject(target);
        } catch (error) {
          if (error instanceof vault.LockedError) throw error;
          await reload();
          if (detached > 0) {
            throw new Error(t().vaultErrors.itemsDetached(detached, errorMessage(error)));
          }
          throw error;
        }
        const remaining = await reload();
        if (
          remaining.projects.some(({ project }) => project.name_key === key) ||
          remaining.entries.some(({ item }) => classificationKey(item.project ?? "") === key)
        ) {
          throw new Error(t().vaultErrors.projectChangedDuringDelete);
        }
      } catch (error) {
        if (error instanceof vault.LockedError) {
          navigate("/personal/unlock", { replace: true, state: { from: location } });
        }
        throw error;
      }
    },
    [location, navigate, reload, writable],
  );

  const renameProject = useCallback(
    async (name: string, newName: string, id?: string) => {
      const nextName = newName.trim();
      const nextKey = classificationKey(nextName);
      if (!nextName) throw new Error(t().common.projectNameRequired);
      try {
        const fresh = await writable();
        const pending = readProjectRename(name);
        if (pending && pending.destination !== nextName) {
          throw new Error(t().vaultErrors.resumeRenameFirst);
        }
        const rename = pending ?? newProjectRename(fresh.entries, name, nextName, id);
        let start: ReturnType<typeof inspectProjectRename>;
        try {
          start = inspectProjectRename(fresh, name, rename);
        } catch (error) {
          if (error instanceof ProjectRenameConflict) await reload();
          throw error;
        }

        // Record ownership before the first write, including a write whose response can be lost.
        rename.movedIds = start.moved;
        rename.projectMoved = start.projectAtDestination;
        if (!start.done) rememberProjectRename(name, rename);
        let writeError: unknown;
        try {
          const now = new Date().toISOString();
          for (const entry of start.remaining) {
            await vault.saveItem(entry, { ...entry.item, project: nextName, updated_at: now });
            rename.movedIds.push(entry.id);
            rememberProjectRename(name, rename);
          }
          if (start.project && !start.projectAtDestination) {
            const latest = inspectProjectRename(await writable(), name, rename);
            if (!latest.projectAtDestination) {
              await vault.saveProject(start.project, {
                ...start.project.project,
                name: nextName,
                name_key: nextKey,
                updated_at: now,
              });
            }
            rename.projectMoved = true;
            rememberProjectRename(name, rename);
          }
        } catch (error) {
          if (error instanceof vault.LockedError) throw error;
          writeError = error;
        }

        let verified: vault.Listing;
        try {
          verified = await reload();
        } catch (error) {
          if (error instanceof vault.LockedError) throw error;
          throw new ProjectRenameUnverified(t().vaultErrors.renameUnverified(errorMessage(error)));
        }
        const result = inspectProjectRename(verified, name, rename);
        if (!result.done) {
          rename.movedIds = result.moved;
          rename.projectMoved = result.projectAtDestination;
          rememberProjectRename(name, rename);
          if (writeError instanceof vault.ConflictError) {
            throw new Error(t().vaultErrors.renameInterrupted);
          }
          throw writeError ?? new Error(t().vaultErrors.renameIncomplete);
        }
        if (pending || !start.done) {
          try {
            forgetProjectRename(name);
          } catch (error) {
            setError(t().vaultErrors.projectRenamed(errorMessage(error)));
          }
        }
      } catch (error) {
        if (error instanceof vault.LockedError) {
          navigate("/personal/unlock", { replace: true, state: { from: location } });
        }
        throw error;
      }
    },
    [location, navigate, reload, writable],
  );

  const remove = useCallback(
    async (id: string) =>
      (await run(async () => {
        await writable();
        const entry = entries.find((e) => e.id === id);
        if (entry) await vault.deleteItem(entry);
        await reload();
        return true;
      })) ?? false,
    [entries, run, reload, writable],
  );

  const attach = useCallback(
    (file: File) =>
      run(async () => {
        await writable();
        return vault.uploadAttachment(file.name, new Uint8Array(await file.arrayBuffer()));
      }),
    [run, writable],
  );

  const download = useCallback(
    async (ref: vault.BlobRef) => {
      const data = await run(() => vault.downloadAttachment(ref));
      if (!data) return;
      const url = URL.createObjectURL(new Blob([data as Uint8Array<ArrayBuffer>]));
      const a = document.createElement("a");
      a.href = url;
      a.download = ref.name;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    },
    [run],
  );

  const resolveDeposit = useCallback(
    async (conflict: vault.DepositConflict, choice: vault.DepositChoice) =>
      (await run(async () => {
        const forget = () =>
          setDepositConflicts((current) => current.filter((d) => d.keyId !== conflict.keyId || d.id !== conflict.id));
        const fresh = await writable();
        try {
          await vault.resolveDeposit(conflict, choice, fresh.entries);
        } catch (e) {
          if (e instanceof vault.GoneDepositError) forget();
          throw e;
        }
        forget();
        await reload();
        return true;
      })) ?? false,
    [run, reload, writable],
  );

  const lock = useCallback(async () => {
    await vault.lock();
    navigate("/personal/unlock", { replace: true });
  }, [navigate]);

  const flags = useMemo(() => flaggedIds(entries, now), [entries, now]);
  const oldFormat = useMemo(() => entries.filter((e) => e.oldFormat).length, [entries]);

  const value = useMemo(
    () => ({
      entries,
      projects,
      oldFormat,
      unreadable,
      device,
      synchronize,
      loading,
      hasListing,
      checkingConnection,
      error,
      now,
      flags,
      save,
      createProject,
      removeProject,
      renameProject,
      remove,
      attach,
      download,
      lock,
      depositConflicts,
      depositsAdded,
      resolveDeposit,
    }),
    [
      entries,
      projects,
      oldFormat,
      unreadable,
      device,
      synchronize,
      loading,
      hasListing,
      checkingConnection,
      error,
      now,
      flags,
      save,
      createProject,
      removeProject,
      renameProject,
      remove,
      attach,
      download,
      lock,
      depositConflicts,
      depositsAdded,
      resolveDeposit,
    ],
  );
  if (!vault.isUnlocked()) return <Navigate to="/personal/unlock" replace state={{ from: location }} />;
  return <Context.Provider value={value}>{children}</Context.Provider>;
}
