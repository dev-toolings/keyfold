// Decrypted entries shared by the unlocked pages. A LockedError (401 while
// unlocked) sends the user back to /personal/unlock and remembers the current page.
import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { useLocation, useNavigate } from "react-router";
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
  loading: boolean;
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
            throw new Error("Ce nom existe déjà dans une autre vue du coffre. Choisissez un autre nom.");
          }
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
              throw new vault.ConflictError(
                "Le coffre a changé depuis cet envoi. Impossible de confirmer l'enregistrement. Les pièces jointes sont conservées.",
              );
            }
          }
          try {
            await write.write();
          } catch (e) {
            if (!pending && (e instanceof vault.ConflictError || e instanceof vault.LockedError)) throw e;
            if (state) state.pending = attempt;
            if (e instanceof vault.LockedError) throw e;
            const listing = await vault.listItems().catch((error: unknown) => {
              if (error instanceof vault.LockedError) throw error;
              return null;
            });
            if (!listing || !confirmsWrite(listing.entries, write)) {
              throw new Error("Impossible de confirmer l'enregistrement. Les pièces jointes sont conservées.");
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
          warnings.push(`L'ancienne copie n'a pas pu être supprimée. ${errorMessage(e)}`);
        }
        try {
          const listing = await reload();
          if (dropped.size && listing.unreadable.length === 0) {
            const referenced = new Set(listing.entries.flatMap(({ item }) => item.attachments?.map((a) => a.id) ?? []));
            for (const id of dropped) if (!referenced.has(id)) await vault.deleteAttachment(id);
          }
        } catch (e) {
          warnings.push(`Impossible d'actualiser complètement le coffre. ${errorMessage(e)}`);
        }
        if (warnings.length) setError(`Enregistrement confirmé. ${warnings.join(" ")}`);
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
      const nextName = newName.trim();
      const nextKey = classificationKey(nextName);
      if (!nextName) throw new Error("Saisissez le nom du projet.");
      try {
        const fresh = await writable();
        const pending = readProjectRename(name);
        if (pending && pending.destination !== nextName) {
          throw new Error("Reprenez d’abord le renommage en cours ou oubliez sa reprise.");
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
          throw new ProjectRenameUnverified(`Impossible de vérifier l’état du renommage. ${errorMessage(error)}`);
        }
        const result = inspectProjectRename(verified, name, rename);
        if (!result.done) {
          rename.movedIds = result.moved;
          rename.projectMoved = result.projectAtDestination;
          rememberProjectRename(name, rename);
          if (writeError instanceof vault.ConflictError) {
            throw new Error(
              "Une modification simultanée a interrompu le renommage. Vérifiez le projet avant de reprendre.",
            );
          }
          throw writeError ?? new Error("Le renommage est incomplet. Vérifiez le projet avant de reprendre.");
        }
        if (pending || !start.done) {
          try {
            forgetProjectRename(name);
          } catch (error) {
            setError(`Projet renommé. ${errorMessage(error)}`);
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
