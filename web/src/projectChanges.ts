import type { LabelDraft } from "./labelEdits";
import type { TicketLabel } from "./labels";
import type { Project } from "./projects";

export function projectSaveMessage(saved: Project, now: Project) {
  if (saved.name === now.name && saved.prefix === now.prefix)
    return "The changes are saved.";
  return `You saved ${saved.name} (${saved.prefix}). The project is now ${now.name} (${now.prefix}).`;
}

/** What a person typed for a project and hasn't saved. A missing field follows other people's changes. */
export type Typed = {
  label?: { original?: TicketLabel; draft: LabelDraft };
  name?: string;
  prefix?: string;
  nameFrom?: string; // what the new one started from
  prefixFrom?: string;
};
export type ProjectChanges = ReturnType<typeof createProjectChanges>;

const nothing: Typed = {};

/** Keeps unsaved changes of projects, also while the person looks at another page. */
export function createProjectChanges() {
  const changes = new Map<string, Typed>(); // for each project
  const listeners = new Set<() => void>();
  return {
    /** Always the same object until something changes. */
    read: (projectId: string) => changes.get(projectId) ?? nothing,
    edit(projectId: string, change: Typed) {
      const typed = { ...changes.get(projectId), ...change };
      if (
        typed.name === undefined &&
        typed.prefix === undefined &&
        !typed.label
      )
        changes.delete(projectId);
      else changes.set(projectId, typed);
      for (const listener of listeners) listener();
    },
    isEmpty: () => changes.size === 0,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}
