// Decrypted entries shared by the unlocked pages. A LockedError (401 while
// unlocked) sends the user back to /personal/unlock and remembers the current page.
import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { classificationKey } from "@/lib/classification";
import { errorMessage } from "@/lib/labels";
import * as vault from "@/vault";
import { type Filter, flaggedIds } from "@/vault";

/** Fields available in the item form. */
export type Draft = Pick<vault.Item, "name" | "kind" | "value" | "note" | "environment"> &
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
    folder: item?.folder ?? "",
    project: item?.project ?? "",
    environment: item?.environment,
    attachments: item?.attachments ?? [],
  };
}

/** Empty optional fields are left out of the stored item. */
function compact(draft: Draft): Partial<vault.Item> {
  const urls = draft.urls.map((u) => u.trim()).filter(Boolean);
  const fields = draft.fields.filter((f) => f.name.trim());
  return {
    ...draft,
    username: draft.username || undefined,
    urls: urls.length ? urls : undefined,
    totp: draft.totp.trim() || undefined,
    fields: fields.length ? fields : undefined,
    favorite: draft.favorite || undefined,
    folder: draft.folder.trim() || undefined,
    project: draft.project.trim() || undefined,
    attachments: draft.attachments.length ? draft.attachments : undefined,
  };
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
  loading: boolean;
  error: string;
  /** Reference date for every statistic, taken when the entries were loaded. */
  now: Date;
  flags: Record<Filter, Set<string>>;
  /** Saves a draft and returns the id it was stored under, or null on failure (error is set). */
  save: (id: string | null, draft: Draft) => Promise<string | null>;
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
  const [entries, setEntries] = useState<vault.Entry[]>([]);
  const [projects, setProjects] = useState<vault.ProjectEntry[]>([]);
  const [unreadable, setUnreadable] = useState<string[]>([]);
  const [now, setNow] = useState(() => new Date());
  const [loading, setLoading] = useState(true);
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

  // Each listing also rewrites the catalogs of the deposit keys, so an agent
  // lists the names as they are now. A failure there leaves the vault usable.
  const reload = useCallback(async () => {
    const listing = await vault.listItems();
    setEntries(listing.entries);
    setProjects(listing.projects);
    setUnreadable(listing.unreadable);
    setNow(new Date());
    try {
      await vault.refreshCatalogs(listing.entries);
    } catch (e) {
      if (e instanceof vault.LockedError) throw e;
      setError(`Catalogue des clés de dépôt non mis à jour : ${errorMessage(e)}`);
    }
    return listing;
  }, []);

  // Deposits of agents enter the vault when it opens, then each deposit key gets
  // the item names it may list. A vault with an unreadable item is left alone:
  // a deposit could take that item's name. A failure here keeps the vault usable.
  const settleDeposits = useCallback(
    async (listing: vault.Listing) => {
      if (listing.unreadable.length > 0) return;
      try {
        const report = await vault.processDeposits(listing.entries);
        if (report.reload) await reload();
        if (report.incomplete) {
          setError(
            "Des dépôts des agents attendent encore : un élément du coffre est illisible (voir l'état du système). Réglez-le, puis rouvrez le coffre pour les traiter.",
          );
        }
        setDepositsAdded(report.added);
        setDepositConflicts(report.conflicts);
      } catch (e) {
        if (e instanceof vault.LockedError) throw e;
        setError(`Dépôts des agents non traités : ${errorMessage(e)}`);
      }
    },
    [reload],
  );

  // biome-ignore lint/correctness/useExhaustiveDependencies: load once on mount
  useEffect(() => {
    run(async () => settleDeposits(await reload())).finally(() => setLoading(false));
  }, []);

  // The name and the attachments of an item that cannot be read are unknown:
  // a write could take its name, or delete a file it still lists. Reading stays
  // possible; writing waits for the item to be readable again or gone. The
  // vault is listed anew before each write: another client may have stored
  // such an item since this page loaded, and a listing that fails proves
  // nothing. The entries on screen are left alone, with their ETags: a write
  // over an item changed elsewhere must still be refused as a conflict.
  const writable = useCallback(async () => {
    const listing = await vault.listItems();
    setUnreadable(listing.unreadable);
    if (listing.unreadable.length > 0) {
      throw new Error(
        "Coffre en lecture seule tant qu'un élément est illisible. Le détail est dans l'état du système.",
      );
    }
    return listing;
  }, []);

  const save = useCallback(
    (id: string | null, draft: Draft) =>
      run(async () => {
        const { entries: fresh } = await writable();
        // A name is unique: saving under an existing name overwrites that item, like `kf set`.
        const edited = entries.find((e) => e.id === id) ?? null;
        const target = vault.selectSaveTarget(entries, fresh, id, draft.name);
        if (
          target &&
          target.id !== id &&
          classificationKey(target.item.project ?? "") !== classificationKey(draft.project)
        ) {
          throw new Error("Ce nom existe déjà dans une autre vue du coffre. Choisissez un autre nom.");
        }
        const stamp = new Date().toISOString();
        // Keep fields outside the form from the original item, or from the
        // overwrite target when creating an item with an existing name.
        const base = edited?.item ?? target?.item;
        const merged = {
          ...base,
          ...compact(draft),
          value: base?.value ?? "",
          v: vault.ITEM_VERSION,
          created_at: base ? vault.createdAt(base) : stamp,
          updated_at: stamp,
        } as vault.Item;
        // A changed value goes to the history first.
        const saved = await vault.saveItem(target, vault.withValue(merged, draft.value, stamp));
        // Renaming an item onto another one's name replaced that other item: drop
        // the old copy, but not the attachments the new one carries over.
        const kept = draft.attachments.map((a) => a.id);
        // The item is stored now: a failed cleanup is reported, it does not fail
        // the save (the form would then delete the attachments it just uploaded).
        try {
          if (edited && saved !== edited.id) await vault.deleteItem(edited, kept);
          // An item replaced under its name (by a rename or a new item) leaves
          // attachments listed nowhere any more.
          if (target && target.id !== edited?.id) {
            for (const a of target.item.attachments ?? []) if (!kept.includes(a.id)) await vault.deleteAttachment(a.id);
          }
        } catch (e) {
          if (e instanceof vault.LockedError) throw e;
          setError(`Enregistré, mais l'ancienne copie n'a pas pu être supprimée : ${errorMessage(e)}`);
        }
        await reload();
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
          throw new Error("Un projet porte déjà ce nom.");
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
          throw new Error("Ce projet a changé. Vérifiez son contenu avant de réessayer.");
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
            throw new Error(
              `Éléments déplacés dans « Sans projet » : ${detached}. Réessayez pour terminer. ${errorMessage(error)}`,
            );
          }
          throw error;
        }
        const remaining = await reload();
        if (
          remaining.projects.some(({ project }) => project.name_key === key) ||
          remaining.entries.some(({ item }) => classificationKey(item.project ?? "") === key)
        ) {
          throw new Error("Le projet a changé pendant la suppression. Vérifiez son contenu avant de réessayer.");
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
      const key = classificationKey(name);
      const nextName = newName.trim();
      const nextKey = classificationKey(nextName);
      if (!nextName) throw new Error("Saisissez le nom du projet.");
      let moved = 0;
      try {
        const fresh = await writable();
        const target = fresh.projects.find((entry) => entry.project.name_key === key);
        if (target?.id !== id) {
          await reload();
          throw new Error("Ce projet a changé. Vérifiez son contenu avant de réessayer.");
        }
        if (
          nextKey !== key &&
          (fresh.projects.some(({ project }) => project.name_key === nextKey) ||
            fresh.entries.some(({ item }) => classificationKey(item.project ?? "") === nextKey))
        ) {
          throw new Error("Un projet porte déjà ce nom.");
        }
        try {
          const now = new Date().toISOString();
          for (const entry of fresh.entries) {
            if (classificationKey(entry.item.project ?? "") === key && entry.item.project !== nextName) {
              await vault.saveItem(entry, { ...entry.item, project: nextName, updated_at: now });
              moved++;
            }
          }
          if (target && target.project.name !== nextName) {
            await vault.saveProject(target, { ...target.project, name: nextName, name_key: nextKey, updated_at: now });
          }
        } catch (error) {
          if (error instanceof vault.LockedError) throw error;
          await reload();
          if (moved > 0) {
            throw new Error(`Éléments renommés : ${moved}. Réessayez pour terminer. ${errorMessage(error)}`);
          }
          throw error;
        }
        await reload();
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
      loading,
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
      loading,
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
  return <Context.Provider value={value}>{children}</Context.Provider>;
}
