import { excess, trimSpace } from "./excess";
import type { KeptTickets } from "./keptTickets";
import { newId } from "./messages";
import {
  type Draft,
  holds,
  type Status,
  type Ticket,
  type Tickets,
} from "./tickets";
import { titleLimit } from "./ticketWords";

/** Why the ticket couldn't be created: because of one of the fields, or for another reason. */
export type Problems = { title?: string; description?: string; other?: string };
/** A form to create a ticket, with all that the person must still find when they come back to it. */
export type Form = {
  draft: Draft;
  busy: boolean;
  problems: Problems;
  /** The last ticket from this form. "older" says that the text has changed since. */
  created?: { ticket: Ticket; older: boolean };
};
export type NewTickets = ReturnType<typeof createNewTickets>;

const descriptionLimit = 10_000;

/**
 * Keeps one form for each project, also while the person looks at another page. A save goes on
 * meanwhile, and its answer changes the form that is here, not one that is no longer shown.
 * The key of a form is the project's ID, or for a column of the board what columnForm returns.
 */
export function createNewTickets(
  create: Tickets["create"],
  kept?: KeptTickets,
) {
  const forms = new Map<string, Form>();
  for (const [key, draft] of kept?.forms ?? [])
    forms.set(key, {
      draft,
      busy: false,
      problems: tooLong(draft.title, draft.description) ?? {},
    });
  const listeners = new Set<() => void>();

  const empty = (): Form => ({
    draft: { id: newId(), title: "", description: "" },
    busy: false,
    problems: {},
  });

  /** Always the same object until something changes. */
  function read(key: string): Form {
    const form = forms.get(key) ?? empty();
    forms.set(key, form);
    return form;
  }

  function change(key: string, part: Partial<Form>) {
    forms.set(key, { ...read(key), ...part });
    if (kept && part.draft) {
      if (part.draft.title || part.draft.description || hasChoices(part.draft))
        kept.forms.set(key, part.draft);
      else kept.forms.delete(key);
      kept.save();
    }
    for (const listener of listeners) listener();
  }

  return {
    read,
    /** All that was typed and isn't a ticket yet. */
    drafts: () =>
      [...forms.values()]
        .flatMap(({ draft }) => [draft.title, draft.description])
        .filter((text) => text.trim() !== ""),
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    choose(
      key: string,
      choices: Pick<Draft, "assigneeId" | "priority" | "labelIds">,
    ) {
      const { draft, created } = read(key);
      change(key, {
        draft: { ...draft, ...choices },
        problems: tooLong(draft.title, draft.description) ?? {},
        created: created?.older ? created : undefined,
      });
    },
    edit(key: string, field: "title" | "description", text: string) {
      const { draft, problems, created } = read(key);
      const next = { ...draft, [field]: text };
      change(key, {
        draft: next,
        problems: {
          other: problems.other,
          ...tooLong(next.title, next.description),
        },
        created: created?.older ? created : undefined, // a warning stays
      });
    },
    /** Creates the ticket, once at a time. Returns it if it has all of the text. */
    async send(key: string): Promise<Ticket | undefined> {
      const { draft, busy } = read(key);
      if (busy) return undefined;
      const problems = tooLong(draft.title, draft.description);
      if (problems) {
        change(key, { problems, created: undefined });
        return undefined;
      }
      change(key, { busy: true, problems: {}, created: undefined });
      const [project = "", status] = key.split(" ");
      const result = await create(
        project,
        status ? { ...draft, status: status as Status } : draft,
      );
      if (!result.ok) {
        change(key, {
          busy: false,
          problems: { ...read(key).problems, other: result.message },
        });
        return undefined;
      }
      const { ticket } = result;
      const now = read(key).draft;
      if (holds(ticket, now)) {
        change(key, { ...empty(), created: { ticket, older: false } });
        return ticket;
      }
      // They typed more during the save, or after a try that seemed to fail.
      change(key, {
        draft: { ...now, id: newId() },
        busy: false,
        created: { ticket, older: true },
      });
      return undefined;
    },
    /** Forgets the news about the last ticket, because the person is looking at it. */
    seen: (key: string) => change(key, { created: undefined }),
  };
}

export function hasChoices(draft: Draft) {
  return !!(
    draft.assigneeId ||
    draft.labelIds?.length ||
    (draft.priority && draft.priority !== "none")
  );
}

/** The name of the form that creates tickets in one column of a board. */
export const columnForm = (projectId: string, status: Status) =>
  `${projectId} ${status}`;

/** Says what is too long, or nothing. The server doesn't count space around the text either. */
export function tooLong(
  title: string,
  description: string,
): Problems | undefined {
  const problems = {
    title: excess(trimSpace(title), "A title", titleLimit),
    description: excess(
      trimSpace(description.replaceAll("\r\n", "\n").replace(/^\n+/, ""), true),
      "A description",
      descriptionLimit,
    ),
  };
  return problems.title || problems.description ? problems : undefined;
}
