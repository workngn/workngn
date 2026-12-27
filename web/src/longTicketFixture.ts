import type { Run, Ticket, TicketChange } from "./tickets";

/** Monday, 28 December. The browser supplies the IDs of a real ticket and thread. */
export function longTicket(
  ids = {
    id: "ticket",
    projectId: "project",
    channelId: "shop",
    threadId: "first",
  },
) {
  const person = (name: string) => ({ id: name.toLowerCase(), name });
  const ana = person("Ana");
  const bo = person("Bo");
  const dia = person("Dia");
  const cem = person("Cem");
  const agents = [person("Scout"), person("Patch"), person("Check")];
  const at = (day: number) =>
    new Date(Date.UTC(2026, 9, 29, 9) + day * 86400000).toISOString();
  const ticket: Ticket = {
    ...ids,
    number: 1,
    title: "Stop duplicate refunds",
    description: "Retry a refund only once per receipt.",
    status: "in_progress",
    blocked: true,
    priority: "high",
    creator: ana,
    createdAt: at(0),
    assignee: { ...cem, kind: "person" },
    version: 130,
    descriptionVersion: 3,
    place: "n",
  };
  const links = Array.from({ length: 11 }, (_, i) => ({
    kind: i ? "relates_to" : "blocked_by",
    ticket: {
      ...ticket,
      id: `linked-${i}`,
      number: i + 2,
      title: i ? `Receipt ${i}` : "Bank approval",
      blocked: false,
      assignee: { ...bo, kind: "person" },
    },
  }));
  const runs = Array.from(
    { length: 9 },
    (_, i): Run => ({
      id: `run-${i}`,
      number: i + 1,
      agent: agents[i % 3] ?? person("Check"),
      starter: dia,
      state: i === 8 ? "finished" : "failed",
      createdAt: at(3 + i * 6.8),
      endedAt: at(3.1 + i * 6.8),
      model: "",
      level: "",
      reason: "",
      detail: "",
      stopping: false,
      needsFolder: false,
      computerChanged: false,
      textChanged: false,
    }),
  ).reverse();
  const first = {
    id: ids.threadId,
    number: 1,
    author: ana,
    sentAt: at(0),
    text: ticket.title,
    replyCount: 240,
  };
  const replies = Array.from({ length: 240 }, (_, i) => ({
    id: `reply-${i}`,
    threadId: ids.threadId,
    number: i + 2,
    author: dia,
    sentAt: at((i + 1) / 4),
    text:
      i === 239
        ? "Use run 9. Cem takes over while I am away. Ask Bo for bank approval before shipping."
        : `Checked receipt ${i + 1}`,
  }));
  const events: Record<
    number,
    Pick<TicketChange, "field" | "from" | "to" | "person" | "agent">
  > = {
    1: { field: "assignee", to: "Ana" },
    18: { field: "description" },
    42: { field: "assignee", from: "Ana", to: "Bo" },
    75: { field: "assignee", from: "Bo", to: "Dia" },
    80: { field: "description", person: dia },
    81: { field: "priority", from: "low", to: "high", person: dia },
    125: {
      field: "status",
      from: "in_progress",
      to: "in_review",
      person: undefined,
      agent: agents[2],
    },
    126: { field: "blocked_by", to: "PAY-2", person: dia },
    127: { field: "status", from: "in_review", to: "in_progress", person: dia },
    130: { field: "assignee", from: "Dia", to: "Cem", person: dia },
  };
  let added = false;
  const changes = Array.from({ length: 130 }, (_, i): TicketChange => {
    const number = i + 1;
    const change = {
      number,
      person: ana,
      changedAt: at(((number === 81 ? 80 : number) * 60) / 130),
    };
    const event = events[number];
    if (event) return { ...change, ...event };
    if (number >= 2 && number <= 11)
      return { ...change, field: "relates_to", to: `PAY-${number + 1}` };
    added = !added;
    return {
      ...change,
      field: "labels",
      ...(added ? { to: "Trial" } : { from: "Trial" }),
    };
  }).reverse();

  function answer(url: URL) {
    const path = url.pathname;
    const before = Number(url.searchParams.get("before")) || Infinity;
    if (path.endsWith("/changes")) {
      const older = changes.filter((c) => c.number < before);
      return { changes: older.slice(0, 50), earlier: older.length > 50 };
    }
    if (path.endsWith("/replies")) {
      const older = replies.filter((r) => r.number < before);
      return {
        first,
        replies: older.slice(-50),
        earlier: older.length > 50,
        following: false,
      };
    }
    if (path.endsWith("/runs")) return { runs };
    if (path.endsWith("/links")) return { links, unseenBlocks: false };
    if (path.endsWith(`/${ticket.id}`)) return ticket;
  }
  return { ticket, changes, replies, runs, links, answer };
}
