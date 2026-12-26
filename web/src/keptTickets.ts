import { type Owner, remembered } from "./remembered";
import type { Unfinished } from "./threadDrafts";
import type { Edit } from "./ticketEdits";
import type { Choices, Draft } from "./tickets";
import { priorityWords } from "./ticketWords";

type Changes = Omit<Edit, "busy" | "problems">;
export type KeptTickets = ReturnType<typeof keepTickets>;

function read<T>(entries: unknown, valid: (value: T) => boolean) {
  const result = new Map<string, T>();
  if (Array.isArray(entries))
    for (const pair of entries)
      if (
        Array.isArray(pair) &&
        typeof pair[0] === "string" &&
        pair[1] &&
        valid(pair[1])
      )
        result.set(pair[0], pair[1]);
  return result;
}

function validChoices({ assigneeId, priority, labelIds }: Choices) {
  return (
    (assigneeId === undefined || typeof assigneeId === "string") &&
    (priority === undefined ||
      (typeof priority === "string" &&
        Object.hasOwn(priorityWords, priority))) &&
    (labelIds === undefined ||
      (Array.isArray(labelIds) &&
        labelIds.every((id) => typeof id === "string")))
  );
}

function validThread(ticket: Unfinished) {
  const { id, title, projectId, drafted } = ticket;
  if (!validChoices(ticket)) return false;
  if (
    typeof id !== "string" ||
    typeof title !== "string" ||
    typeof projectId !== "string"
  )
    return false;
  if (drafted === undefined) return true;
  return (
    typeof drafted?.description === "string" &&
    typeof drafted.priority === "string" &&
    Object.hasOwn(priorityWords, drafted.priority) &&
    Array.isArray(drafted.labelIds) &&
    drafted.labelIds.every((id) => typeof id === "string") &&
    typeof drafted.from?.service === "string" &&
    typeof drafted.from.model === "string" &&
    typeof drafted.from.messages === "number" &&
    typeof drafted.from.sentMessages === "number"
  );
}

/** Only the form contents survive a reload. Requests, errors and permission to ask for a draft don't. */
export function keepTickets(owner: Owner, isKept: () => boolean) {
  const saved = remembered.unsent(owner, "tickets") as Record<
    string,
    unknown
  > | null;
  const forms = read<Draft>(
    saved?.forms,
    ({ id, title, description, assigneeId, priority, labelIds }) =>
      typeof id === "string" &&
      typeof title === "string" &&
      typeof description === "string" &&
      validChoices({ assigneeId, priority, labelIds }),
  );
  const edits = read<Changes>(
    saved?.edits,
    ({ title, titleFrom, description, version }) =>
      (title !== undefined || description !== undefined) &&
      (title === undefined ||
        (typeof title === "string" && typeof titleFrom === "string")) &&
      (description === undefined ||
        (typeof description === "string" && typeof version === "number")),
  );
  const threads = read<Unfinished>(saved?.threads, validThread);
  return {
    forms,
    edits,
    threads,
    save() {
      if (!isKept()) return;
      const value =
        forms.size || edits.size || threads.size
          ? { forms: [...forms], edits: [...edits], threads: [...threads] }
          : undefined;
      remembered.saveUnsent(owner, value, "tickets");
    },
  };
}
