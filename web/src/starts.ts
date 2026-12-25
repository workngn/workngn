import type { Preview, Ticket, TicketChanges } from "./tickets";
import { statusWords } from "./ticketWords";

type State = Pick<Preview["start"], "ticketStatus" | "ticketAgentId">;

/** What a yes says about the ticket that the person saw. The server refuses it if this isn't true now. */
export const stateOf = ({ status, assignee }: Ticket): State => ({
  ticketStatus: status,
  ticketAgentId: assignee?.kind === "agent" ? assignee.id : "",
});

/**
 * Whether it makes sense to ask again after someone else changed the ticket. Not if the change would
 * start nothing now, and not in In progress, because an agent may be at work there.
 */
export function canStart(now: Ticket, changes: TicketChanges): boolean {
  const { ticketStatus, ticketAgentId } = stateOf(now);
  const agentId =
    changes.agentId ?? (changes.assigneeId === undefined ? ticketAgentId : "");
  return (
    ticketStatus !== "in_progress" &&
    agentId !== "" &&
    (changes.status ?? ticketStatus) === "todo" &&
    (ticketStatus !== "todo" || agentId !== ticketAgentId)
  );
}

/** What to know before saying yes again. */
export function changedWords({ status, assignee }: Ticket): string {
  const words = `Someone changed this ticket while you decided. Its status is now ${statusWords[status]}${assignee ? `, and it's assigned to ${assignee.name}` : ""}.`;
  return status === "todo" && assignee?.kind === "agent"
    ? `${words} If you start another agent, ${assignee.name} stops.`
    : words;
}
