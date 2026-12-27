import type { Channel } from "./channels";
import type { TicketStage } from "./design";
import { nameInList } from "./people";
import { showHidden } from "./showHidden";
import type { Priority, Status, Ticket } from "./tickets";

/** What people read for each status, in the order of the work. */
export const statusWords: Record<Status, string> = {
  backlog: "Backlog",
  todo: "Todo",
  in_progress: "In progress",
  in_review: "In review",
  done: "Done",
  cancelled: "Cancelled",
};

export const stages: Record<Status, TicketStage> = {
  backlog: "waiting",
  todo: "waiting",
  in_progress: "going",
  in_review: "going",
  done: "done",
  cancelled: "cancelled",
};

export const priorityWords: Record<Priority, string> = {
  none: "None",
  low: "Low",
  medium: "Medium",
  high: "High",
  urgent: "Urgent",
};

export const ticketPath = (projectId: string, ticketId: string) =>
  `p/${projectId}/t/${ticketId}`;

export const ticketNumber = (prefix: string, number: number) =>
  `${prefix}-${number}`;

// Letters that don't fall apart into a plain letter and an accent.
const plainLetters: Record<string, string> = {
  ß: "ss",
  æ: "ae",
  œ: "oe",
  ø: "o",
  ł: "l",
  đ: "d",
  ð: "d",
  þ: "th",
  ı: "i",
};

/** A name for a branch, such as "pay-12-checkout-is-slow". It ends at a whole word. */
export function ticketBranch(number: string, title: string) {
  let name = number.toLowerCase();
  const words = title
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]/g, (sign) => plainLetters[sign] ?? sign)
    .match(/[a-z0-9]+/g);
  for (const word of words ?? []) {
    if (name.length + 1 + word.length > 60) break;
    name += `-${word}`;
  }
  return name;
}

export const titleLimit = 200; // characters, as on the server

/** A ticket's title for people to read. Fields to change it have the title itself. */
export const titleOf = (ticket: Pick<Ticket, "title">) =>
  showHidden(ticket.title);

/** A person who left the workspace or its private channel, and an archived agent, keep the ticket until somebody else gets it. */
export const nameWithLeft = ({
  kind,
  name,
  left,
}: NonNullable<Ticket["assignee"]>) =>
  left
    ? `${nameInList(name)} (${kind === "agent" ? "archived" : "left"})`
    : nameInList(name);

/** Whether an open ticket waits for somebody who left, or for an archived agent. */
export const lacksWorker = ({
  assignee,
  status,
}: Pick<Ticket, "assignee" | "status">) =>
  !!assignee?.left && status !== "done" && status !== "cancelled";

/** Who has the ticket, in a list or on the board. For finished work, it doesn't matter who left. */
export const assigneeWords = (ticket: Pick<Ticket, "assignee" | "status">) =>
  !ticket.assignee
    ? ""
    : lacksWorker(ticket)
      ? nameWithLeft(ticket.assignee)
      : nameInList(ticket.assignee.name);

/** What a ticket's thread says about itself while nobody has replied. */
export const whoReads = (
  channel: Pick<Channel, "name" | "private">,
  alone = false,
) =>
  alone
    ? "Keep notes about this ticket here."
    : `Talk about this ticket here. ${
        channel.private
          ? `Only the people in #${nameInList(channel.name)} can read it.`
          : `Everyone who can see #${nameInList(channel.name)} can read it.`
      }`;

export const addressOf = (base: string, ticket: Ticket) =>
  `${base}/${ticketPath(ticket.projectId, ticket.id)}`;
