import { z } from "zod";
import { classificationKey, type Entry, type Listing } from "@/vault";

const renameSchema = z.object({
  destination: z.string().trim().min(1),
  projectId: z.string().nullable(),
  itemIds: z.array(z.string()),
  movedIds: z.array(z.string()),
  projectMoved: z.boolean(),
});

export type ProjectRename = z.infer<typeof renameSchema>;
export class ProjectRenameConflict extends Error {}
export class ProjectRenameUnverified extends Error {}

function storageKey(name: string) {
  return `keyfold.project-rename:${classificationKey(name)}`;
}

export function readProjectRename(name: string): ProjectRename | null {
  try {
    const result = renameSchema.safeParse(JSON.parse(sessionStorage.getItem(storageKey(name)) ?? "null"));
    return result.success ? result.data : null;
  } catch {
    return null;
  }
}

export function rememberProjectRename(name: string, rename: ProjectRename) {
  try {
    sessionStorage.setItem(storageKey(name), JSON.stringify(rename));
  } catch {
    throw new Error("Le navigateur ne permet pas de conserver la reprise du renommage dans cet onglet.");
  }
}

export function forgetProjectRename(name: string) {
  try {
    sessionStorage.removeItem(storageKey(name));
  } catch {
    throw new Error("Le navigateur ne permet pas d’effacer cette reprise.");
  }
}

export function newProjectRename(entries: Entry[], name: string, destination: string, id?: string): ProjectRename {
  const sourceKey = classificationKey(name);
  return {
    destination,
    projectId: id ?? null,
    itemIds: entries.filter(({ item }) => classificationKey(item.project ?? "") === sourceKey).map(({ id }) => id),
    movedIds: [],
    projectMoved: false,
  };
}

export function inspectProjectRename(listing: Listing, name: string, rename: ProjectRename) {
  if (listing.unreadable.length) {
    throw new ProjectRenameConflict("Un élément du coffre est illisible. Consultez l’état du système.");
  }
  const { destination, projectId, itemIds, movedIds, projectMoved } = rename;
  const sourceKey = classificationKey(name);
  const destinationKey = classificationKey(destination);
  const planned = new Set(itemIds);
  const confirmed = new Set(movedIds);
  const remaining: Entry[] = [];
  const moved: string[] = [];
  const changed = "Le projet ou ses éléments ont changé. Vérifiez leur affectation dans le coffre.";
  if (
    destinationKey !== sourceKey &&
    (listing.projects.some(({ id, project }) => id !== projectId && project.name_key === destinationKey) ||
      listing.entries.some(
        ({ id, item }) => !planned.has(id) && classificationKey(item.project ?? "") === destinationKey,
      ))
  ) {
    throw new ProjectRenameConflict(
      `« ${destination} » contient un autre projet ou des éléments qui ne figuraient pas dans ce renommage. Choisissez un nom libre. Si un renommage a été interrompu, vérifiez les deux projets et réaffectez un par un les éléments dont vous connaissez le projet d’origine.`,
    );
  }
  const project = listing.projects.find(({ id }) => id === projectId);
  if (
    (projectId !== null && !project) ||
    (project && project.project.name_key !== sourceKey && project.project.name_key !== destinationKey) ||
    listing.projects.some(({ id, project }) => id !== projectId && project.name_key === sourceKey)
  ) {
    throw new ProjectRenameConflict(changed);
  }
  const projectAtDestination = project?.project.name === destination;
  if (projectMoved && !projectAtDestination) throw new ProjectRenameConflict(changed);
  for (const entry of listing.entries) {
    const key = classificationKey(entry.item.project ?? "");
    if (!planned.has(entry.id)) {
      if (key === sourceKey) throw new ProjectRenameConflict(changed);
      continue;
    }
    if (entry.item.project === destination) {
      moved.push(entry.id);
    } else if (key === sourceKey && !confirmed.has(entry.id)) {
      remaining.push(entry);
    } else {
      throw new ProjectRenameConflict(changed);
    }
  }
  if (remaining.length + moved.length !== planned.size || (!project && planned.size === 0)) {
    throw new ProjectRenameConflict(changed);
  }
  return {
    remaining,
    moved,
    project,
    projectAtDestination,
    done: remaining.length === 0 && (!project || projectAtDestination),
  };
}
