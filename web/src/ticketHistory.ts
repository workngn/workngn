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
    `took this out of the sub-tickets of ${name}`,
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

/** Says what someone did, to go after their name, and which agent suggested it. */
export function describeChange(change: TicketChange): string {
  const did = whatChanged(change);
  return change.suggestedBy
    ? `${did}, as the agent ${change.suggestedBy.name} suggested`
    : did;
}

function whatChanged(change: TicketChange): string {
  const { field } = change;
  if (field === "description") return "changed the description";
  const link = linkWords[field]?.(change.to ?? change.from ?? "");
  if (link) return change.to ? link[0] : link[1];
  if (field === "labels")
    return change.to
      ? `added the label “${change.to}”`
      : `removed the label “${change.from}”`;
  const word = (value: string | undefined) => {
    if (field === "assignee") return value ?? "Nobody";
    const words: Record<string, string> =
      field === "status" ? statusWords : priorityWords;
    return field === "title"
      ? `“${showHidden(value ?? "")}”`
      : (words[value ?? ""] ?? value);
  };
  return `changed the ${field} from ${word(change.from)} to ${word(change.to)}`;
}
