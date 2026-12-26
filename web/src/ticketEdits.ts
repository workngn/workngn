import type { KeptTickets } from "./keptTickets";
import { type Problems, tooLong } from "./newTickets";
import { sameText, type Ticket, type Tickets } from "./tickets";

/** The new texts for a ticket. A missing one follows other people's changes. */
export type Edit = {
  title?: string;
  description?: string;
  titleFrom?: string; // the title that the new one started from
  version?: number; // of the description that the new one started from
  busy: boolean;
  problems: Problems;
};
export type TicketEdits = ReturnType<typeof createTicketEdits>;

const nothing: Edit = { busy: false, problems: {} };

/**
 * Keeps the unsaved texts of tickets, also while the person looks at another page. A save goes on
 * meanwhile, and its answer changes the text that is here, not a form that is no longer shown.
 */
export function createTicketEdits(
  change: Tickets["change"],
  kept?: KeptTickets,
) {
  const edits = new Map<string, Edit>();
  for (const [key, edit] of kept?.edits ?? [])
    edits.set(key, {
      ...edit,
      busy: false,
      problems: tooLong(edit.title ?? "", edit.description ?? "") ?? {},
    });
  const listeners = new Set<() => void>();

  /** Always the same object until something changes. */
  const read = (ticketId: string) => edits.get(ticketId) ?? nothing;

  function put(ticketId: string, part: Partial<Edit>) {
    const edit = { ...read(ticketId), ...part };
    if (edit.busy || isTyped(edit)) {
      edit.problems = {
        other: edit.problems.other,
        ...tooLong(edit.title ?? "", edit.description ?? ""),
      };
      edits.set(ticketId, edit);
    } else edits.delete(ticketId);
    if (kept) {
      const { title, titleFrom, description, version } = edit;
      if (isTyped(edit))
        kept.edits.set(ticketId, { title, titleFrom, description, version });
      else kept.edits.delete(ticketId);
      kept.save();
    }
    for (const listener of listeners) listener();
  }

  return {
    read,
    /** All that was typed and isn't saved yet. */
    drafts: () =>
      [...edits.values()]
        .flatMap(({ title, description }) => [title ?? "", description ?? ""])
        .filter((text) => text.trim() !== ""),
    isEmpty: () => ![...edits.values()].some(isTyped),
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    type(ticket: Ticket, field: "title" | "description", text: string) {
      const old = read(ticket.id);
      // The saved text is nothing to save, unless a save is about to replace it.
      const same = text === (ticket[field] ?? "") && !old.busy;
      const version = old.version ?? ticket.descriptionVersion;
      put(ticket.id, {
        [field]: same ? undefined : text,
        ...(field === "description" && {
          version: same ? undefined : version,
        }),
        ...(field === "title" && {
          titleFrom: same ? undefined : (old.titleFrom ?? ticket.title),
        }),
      });
    },
    /** The same as the next two, for the title. */
    keepMyTitle: (ticket: Ticket) =>
      put(ticket.id, { titleFrom: ticket.title, problems: {} }),
    takeTheirTitle: (ticketId: string) =>
      put(ticketId, { title: undefined, titleFrom: undefined, problems: {} }),
    /** The person has seen the other description, and wants their own. They still have to save it. */
    keepMine: (ticket: Ticket) =>
      put(ticket.id, { version: ticket.descriptionVersion, problems: {} }),
    takeTheirs: (ticketId: string) =>
      put(ticketId, { description: undefined, version: undefined }),
    discard: (ticketId: string) => {
      put(ticketId, {
        title: undefined,
        titleFrom: undefined,
        description: undefined,
        version: undefined,
        problems: {},
      });
    },
    /** Saves what is different, once at a time. Returns the ticket as it is now. */
    async save(ticketId: string): Promise<Ticket | undefined> {
      const sent = read(ticketId);
      if (sent.busy || !isTyped(sent)) return undefined;
      const { title, titleFrom, description, version } = sent;
      if (sent.problems.title || sent.problems.description) {
        if (sent.problems.other) put(ticketId, { problems: {} });
        return undefined;
      }
      put(ticketId, { busy: true, problems: {} });
      const result = await change(ticketId, {
        ...(title !== undefined && { title, titleFrom }),
        ...(description !== undefined && {
          description,
          descriptionVersion: version,
        }),
      });
      const now = read(ticketId);
      if (!result.ok) {
        const other = result.message;
        put(ticketId, { busy: false, problems: { ...now.problems, other } });
        return undefined;
      }
      // What they typed in the meantime stays.
      const kept =
        now.description === description ? undefined : now.description;
      const newTitle = now.title === title ? undefined : now.title;
      // After a new title alone, the answer can hold a description that they haven't seen.
      const startedFrom =
        description === undefined
          ? now.version
          : result.ticket.descriptionVersion;
      put(ticketId, {
        busy: false,
        title: newTitle,
        titleFrom:
          newTitle === undefined
            ? undefined
            : title === undefined
              ? now.titleFrom
              : result.ticket.title,
        description: kept,
        version: kept === undefined ? undefined : startedFrom,
      });
      return result.ticket;
    },
  };
}

export const isTyped = ({ title, description }: Edit) =>
  title !== undefined || description !== undefined;

/** Whether someone else saved another title after the person started theirs. */
export function hasOtherTitle(edit: Edit, ticket: Ticket): boolean {
  const { title, titleFrom, busy } = edit;
  return (
    !busy &&
    title !== undefined &&
    titleFrom !== ticket.title &&
    !sameText(title, ticket.title)
  );
}

/** Whether someone else saved another description after the person started theirs. */
export function inConflict(edit: Edit, ticket: Ticket): boolean {
  const { description, version, busy } = edit;
  return (
    !busy && // the new version may be their own
    description !== undefined &&
    version !== ticket.descriptionVersion &&
    !sameText(description, ticket.description ?? "")
  );
}
