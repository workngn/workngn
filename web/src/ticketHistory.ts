import { nameInList } from "./people";
import { showHidden } from "./showHidden";
import type { TicketChange, TicketHistory } from "./tickets";
import { priorityWords, statusWords } from "./ticketWords";

/**
 * Puts a newer first page above the lines that are already there, or earlier lines below them.
 * If lines between the two are missing, only the newer ones stay.
 */
export function joinHistory(
  old: TicketHistory,
  next: TicketHistory,
): TicketHistory {
  if (!old.ok || !next.ok) return next;
  const lowest = next.changes.at(-1)?.number ?? 0;
  const below = old.changes.filter((one) => one.number < lowest);
  const highest = below[0]?.number;
  if (highest === undefined || highest !== lowest - 1) return next;
  return {
    ok: true,
    changes: [...next.changes, ...below],
    earlier: old.earlier,
  };
}

/** What someone did with a linked ticket: added it, or removed it. */
const linkWords: Partial<
  Record<TicketChange["field"], (name: string) => [string, string]>
> = {
  parent: (name) => [
    `made this a sub-ticket of ${name}`,
    `removed this from the sub-tickets of ${name}`,
  ],
  sub_ticket: (name) => [
    `added the sub-ticket ${name}`,
    `removed the sub-ticket ${name}`,
  ],
  blocked_by: (name) => [
    `marked this as blocked by ${name}`,
    `removed that ${name} blocks this`,
  ],
  blocks: (name) => [
    `marked ${name} as blocked by this`,
    `removed that this blocks ${name}`,
  ],
  relates_to: (name) => [
    `linked ${name} as related`,
    `removed the link to ${name}`,
  ],
};

const inOneSentence = new Intl.ListFormat("en");

/** Says what someone did in one save, to go after their name, and which agent suggested it. */
export function describeChange(
  change: TicketChange,
  ...more: TicketChange[]
): string {
  const did = inOneSentence.format([change, ...more].map(whatChanged));
  return change.suggestedBy
    ? `${did}, as the agent ${nameInList(change.suggestedBy.name)} suggested`
    : did;
}

function whatChanged(change: TicketChange): string {
  const { field } = change;
  if (field === "description") return "changed the description";
  const link = Object.hasOwn(linkWords, field)
    ? linkWords[field]?.(nameInList(change.to ?? change.from ?? ""))
    : undefined;
  if (link) return change.to ? link[0] : link[1];
  if (field === "labels")
    return change.to
      ? `added the label “${nameInList(change.to)}”`
      : `removed the label “${nameInList(change.from ?? "")}”`;
  if (!["title", "assignee", "priority", "status"].includes(field))
    return "changed the ticket";
  const word = (value: string | undefined) => {
    if (field === "assignee") return nameInList(value ?? "Nobody");
    const words: Record<string, string> =
      field === "status" ? statusWords : priorityWords;
    if (field === "title") return `“${nameInList(showHidden(value ?? ""))}”`;
    return value && Object.hasOwn(words, value) ? words[value] : undefined;
  };
  const from = word(change.from);
  const to = word(change.to);
  if (!from || !to) return `changed the ${field}`;
  return `changed the ${field} from ${from} to ${to}`;
}

/** Whether one person or agent saved both together. Before 0.1, each line had a time of its own. */
const isSameSave = (one: TicketChange, other: TicketChange) =>
  one.changedAt === other.changedAt &&
  one.person?.id === other.person?.id &&
  one.agent?.id === other.agent?.id &&
  one.suggestedBy?.id === other.suggestedBy?.id;

/** The history in whole sentences, one for each save. */
export function historyEntries(changes: TicketChange[]) {
  const saves: [TicketChange, ...TicketChange[]][] = [];
  for (const change of changes) {
    const last = saves.at(-1);
    if (last && isSameSave(last[0], change)) last.push(change);
    else saves.push([change]);
  }
  return saves.map(([first, ...more]) => {
    const who = first.agent
      ? `The agent ${nameInList(first.agent.name)}`
      : first.person && nameInList(first.person.name);
    return {
      number: first.number,
      changedAt: first.changedAt,
      text: `${who} ${describeChange(first, ...more)}.`,
    };
  });
}

type Loaded = Extract<TicketHistory, { ok: true }>;

/** Loads earlier lines, page by page, until the one with this number is there, or the first of all. */
export async function loadThrough(
  page: Loaded,
  target: number,
  ask: (before: number) => Promise<TicketHistory>,
): Promise<TicketHistory> {
  const changes = [...page.changes];
  let earlier = page.earlier;
  while (earlier) {
    const before = changes.at(-1)?.number;
    if (!before || before <= target) break;
    const more = await ask(before);
    if (!more.ok) return more;
    if (more.changes[0]?.number !== before - 1)
      return { ok: false, message: "History changed. Try again." };
    changes.push(...more.changes);
    earlier = more.earlier;
  }
  return { ok: true, changes, earlier };
}
