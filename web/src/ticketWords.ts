import type { Channel } from "./channels";
import type { TicketStage } from "./design";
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

export const titleLimit = 200; // characters, as on the server

/** A ticket's title for people to read. Fields to change it have the title itself. */
export const titleOf = (ticket: Pick<Ticket, "title">) =>
  showHidden(ticket.title);

/** What a ticket's thread says about itself while nobody has replied. */
export const whoReads = (channel: Pick<Channel, "name" | "private">) =>
  `Talk about this ticket here. ${
    channel.private
      ? `Only the people in #${channel.name} can read it.`
      : `Everyone who can see #${channel.name} can read it.`
  }`;
