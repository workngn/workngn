import { expect, test } from "vitest";
import { canStart, changedWords, stateOf } from "./starts";
import type { Run, Status, Ticket } from "./tickets";

const claude = { kind: "agent" as const, id: "c", name: "Claude" };
const bo = { kind: "person" as const, id: "bo", name: "Bo" };
const ticket = (status: Status, assignee?: Ticket["assignee"]) =>
  ({ status, ...(assignee && { assignee }) }) as Ticket;

test("a yes carries the status and the agent, and no person", () => {
  expect(stateOf(ticket("todo", claude))).toEqual({
    ticketStatus: "todo",
    ticketAgentId: "c",
  });
  expect(stateOf(ticket("backlog", bo)).ticketAgentId).toBe("");
});

test("asks again only if the change would still start an agent", () => {
  const todo = { status: "todo" as const };
  expect(canStart(ticket("in_review", claude), todo)).toBe(true);
  expect(canStart(ticket("todo", claude), { ...todo, agentId: "b" })).toBe(
    true,
  );
  expect(canStart(ticket("todo", claude), todo)).toBe(false); // it has started
  expect(canStart(ticket("in_progress", claude), todo)).toBe(false);
  expect(canStart(ticket("in_review", bo), todo)).toBe(false);
  expect(canStart(ticket("in_review"), { agentId: "b" })).toBe(false);
});

test("says what changed, and whose work would end", () => {
  expect(changedWords(ticket("todo", claude))).toBe(
    "Someone changed this ticket while you decided. Its status is now Todo, and it's assigned to Claude. If you start another agent, Claude stops.",
  );
  expect(changedWords(ticket("in_review"))).toBe(
    "Someone changed this ticket while you decided. Its status is now In review.",
  );
  const run = { number: 2, state: "finished", agent: { name: "Betty" } } as Run;
  expect(changedWords(ticket("backlog", claude), run)).toBe(
    "Someone started Betty on this ticket while you decided, and it has finished. Its status is now Backlog, and it's assigned to Claude.",
  );
});
