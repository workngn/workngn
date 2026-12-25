import { expect, test } from "vitest";
import { type AgentToAsk, howFar, whatIsAsked } from "./askingAgents";

const agent = (change: Partial<AgentToAsk> = {}): AgentToAsk => ({
  id: "a1",
  name: "Claude",
  ownerName: "Sam",
  computerId: "c1",
  computerName: "Sams-MacBook",
  online: true,
  projects: [{ id: "p1", name: "Web app" }],
  ...change,
});
const claude = { id: "a1", name: "Claude" };
const offers = (...agents: AgentToAsk[]) => ({ agents, minutes: 5, cost: 1 });
const nothing = { projectId: "", files: false };

test("a message that names no agent asks nobody", () => {
  expect(whatIsAsked([], offers(agent()), nothing)).toEqual({ kind: "nobody" });
});

test("before sending, the page says who answers, where and for how much", () => {
  expect(whatIsAsked([claude], offers(agent()), nothing)).toEqual({
    kind: "agent",
    line: "Claude answers here, on Sams-MacBook, for up to US$1.",
    ask: { agentId: "a1", projectId: "p1", computerId: "c1" },
  });
});

test("it says what the agent won't see, and that it may take a while", () => {
  const asked = whatIsAsked([claude], offers(agent({ online: false })), {
    projectId: "",
    files: true,
  });
  expect(asked).toMatchObject({
    line: "Claude answers here, on Sams-MacBook, for up to US$1. That computer is offline, so your question waits for it, for up to an hour. Claude doesn't see your files.",
  });
});

test("with several projects, the person has to choose one", () => {
  const projects = [
    { id: "p1", name: "Web app" },
    { id: "p2", name: "Website" },
  ];
  const list = offers(agent({ projects }));
  expect(whatIsAsked([claude], list, nothing)).toMatchObject({
    kind: "choose",
    projects,
  });
  const other = { projectId: "gone", files: false }; // chosen for another agent
  expect(whatIsAsked([claude], list, other).kind).toBe("choose");
  const chosen = { projectId: "p2", files: false };
  expect(whatIsAsked([claude], list, chosen)).toMatchObject({
    kind: "agent",
    projects,
    ask: { projectId: "p2" },
  });
});

test.each([
  ["not-allowed", "only people whom Sam has chosen can use it"],
  ["no-computer", "its computer isn't connected"],
  ["no-project", "this channel belongs to no project"],
  ["owner-outside", "Sam can't see this channel"],
  ["no-folder", "Sam hasn't approved a folder for this project"],
  ["off", "Sam hasn't switched on answers for this project"],
] as const)("if it isn't possible, it says why: %s", (problem, why) => {
  const list = offers(agent({ projects: [], problem }));
  expect(whatIsAsked([claude], list, nothing)).toEqual({
    kind: "nobody",
    line: `Claude can't answer here: ${why}. This sends only your message.`,
  });
});

test("one message asks one agent", () => {
  const codex = { id: "a2", name: "Codex" };
  const list = offers(agent(), agent(codex));
  expect(whatIsAsked([claude, codex], list, nothing)).toEqual({
    kind: "nobody",
    line: "A message can ask only one agent, so this asks none.",
  });
});

test("an agent in an old draft can be gone, or not known yet", () => {
  expect(whatIsAsked([claude], offers(), nothing)).toEqual({
    kind: "nobody",
    line: "Claude can't answer here any more. This sends only your message.",
  });
  expect(whatIsAsked([claude], undefined, nothing).kind).toBe("unknown");
});

test("the question says how far its answer is", () => {
  const say = (state: string, reason?: string) =>
    howFar({ agent: claude, state, reason } as Parameters<typeof howFar>[0]);
  expect(say("waiting")).toBe("Waiting for Claude's computer.");
  expect(say("working")).toBe("Claude is looking for an answer.");
  expect(say("answered")).toBeUndefined();
  expect(say("failed", "too-late")).toBe("Claude couldn't answer in time.");
  expect(say("failed", "something new")).toBe("Claude couldn't answer.");
});
