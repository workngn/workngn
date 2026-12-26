import type { Agent } from "./agents";
import { localFormat } from "./localTime";
import { sentWhen } from "./sentWhen";
import type { Preview, Status, Ticket } from "./tickets";

export function offlineWords(
  agent?: Agent,
  status?: Status | "start" | "ended",
) {
  if (!agent || agent.archived || agent.status !== "offline") return "";
  const seen = new Date(agent.lastSeenAt);
  const since = localFormat("message").format(seen);
  const away = `${agent.ownerName}'s computer has been offline since ${since}.`;
  switch (status) {
    case "start":
      return `${away} This run will wait. You can cancel now and choose another agent.`;
    case "ended":
      return `${away} This run won't restart. To start over, choose another agent and move the ticket to Todo.`;
    case "backlog":
      return `${away} New runs wait.`;
    case "todo":
      return `${away} New runs wait. People who can use this agent can stop a waiting run.`;
    case "in_progress":
      return `${away} People who can use this agent can answer questions now. Only ${agent.ownerName} can approve commands or tool calls.`;
    case "in_review":
      return `${away} People who can use this agent can accept a saved result. Merging needs the computer.`;
    default:
      return `${away} New runs wait. People who can use this agent can still answer questions, stop waiting runs and accept saved results.`;
  }
}

/** The agent that a ticket needs next. A finished ticket needs none. */
function agentOf({ assignee, status }: Ticket, agents: Agent[]) {
  if (assignee?.kind !== "agent" || ["done", "cancelled"].includes(status))
    return undefined;
  return agents.find((one) => one.id === assignee.id);
}

export function offlineTicket(ticket: Ticket, agents: Agent[]) {
  return offlineWords(
    agentOf(ticket, agents),
    ticket.needsAttention ? "ended" : ticket.status,
  );
}

const onCard: Partial<Record<Status, string>> = {
  in_progress: "Questions can still be answered.",
  in_review: "The result can still be accepted.",
};

/** The same for the narrow card on the board. The ticket's page says the rest. */
export function offlineCard(ticket: Ticket, agents: Agent[]) {
  const agent = agentOf(ticket, agents);
  if (!offlineWords(agent) || !agent) return "";
  const since = sentWhen(new Date(agent.lastSeenAt));
  const now = ticket.needsAttention
    ? "This run won't restart."
    : (onCard[ticket.status] ?? "New runs wait.");
  return `${agent.ownerName}'s computer has been offline since ${since}. ${now}`;
}

export function beforeStart(
  { start }: Preview,
  agents: Agent[],
  news?: string,
) {
  const agent = agents.find(
    (one) => one.id === start.agentId && one.computerId === start.computerId,
  );
  return [news, offlineWords(agent, "start")].filter(Boolean).join(" ");
}
