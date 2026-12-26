import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import type { Agent } from "./agents";
import { localFormat } from "./localTime";
import { offlineCard, offlineTicket, offlineWords } from "./offlineAgent";
import { pausedWords } from "./questions";
import { TicketQuestion } from "./StartQuestion";
import type { Preview, Run, Ticket } from "./tickets";

const agent = {
  id: "a",
  name: "Claude",
  ownerName: "Ana",
  computerId: "c",
  computerName: "Laptop",
  status: "offline",
  lastSeenAt: "2026-12-21T09:12:00",
} as Agent;
const preview: Preview = {
  agentName: agent.name,
  ownerName: agent.ownerName,
  computerName: agent.computerName,
  needsFolder: false,
  text: { parts: [], leftOut: 0 },
  start: {
    agentId: "a",
    computerId: "c",
    text: "t",
    minutes: 60,
    cost: 10,
    model: "",
    level: "",
    ticketStatus: "todo",
    ticketAgentId: "",
    ticketRun: 0,
  },
};

test("the start question warns before a yes, even when the board only changes status", () => {
  const show = (one: Agent, agentId?: string) =>
    renderToStaticMarkup(
      createElement(TicketQuestion, {
        name: "PAY-1",
        agents: [one],
        asked: {
          ticketId: "t",
          prompt: { preview, agentId },
          answer: () => {},
        },
      }),
    );
  const since = localFormat("message").format(new Date(agent.lastSeenAt));
  for (const html of [show(agent), show(agent, "a")]) {
    expect(html).toContain("Ana&#x27;s computer has been offline since");
    expect(html).toContain(since);
    expect(html).toContain("This run will wait");
  }
  expect(show({ ...agent, status: "online" })).not.toContain("offline since");
  expect(show({ ...agent, computerId: "other" })).not.toContain(
    "offline since",
  );
});

test("a timed out approval cannot promise to resume while the computer is offline", () => {
  for (const kind of ["command", "action"]) {
    const run = {
      state: "paused",
      question: { kind, until: "2020-01-01T00:00:00Z" },
    } as Run;
    expect(pausedWords(run, agent, "bo")).toMatch(/refused.*online/);
  }
});

test("the board and ticket explain what can still be done without the computer", () => {
  expect(offlineWords(agent)).toContain(
    "Ana's computer has been offline since",
  );
  expect(offlineWords(agent, "todo")).toContain("stop");
  expect(offlineWords(agent, "in_progress")).toContain("answer");
  expect(offlineWords(agent, "in_progress")).toContain("Only Ana can approve");
  expect(offlineWords(agent, "in_review")).toContain("accept");
  expect(offlineWords({ ...agent, status: "online" })).toBe("");
});

test("an interrupted run stays over and the notice follows the assignee", () => {
  const ticket = {
    status: "in_progress",
    assignee: { kind: "agent", id: "a", name: "Claude" },
    needsAttention: true,
  } as Ticket;
  expect(offlineTicket(ticket, [agent])).toContain("won't restart");
  expect(offlineTicket(ticket, [{ ...agent, id: "other" }])).toBe("");
  expect(offlineTicket({ ...ticket, assignee: undefined }, [agent])).toBe("");
  for (const status of ["done", "cancelled"] as const) {
    const settled = { ...ticket, status, needsAttention: undefined };
    expect(offlineTicket(settled as Ticket, [agent])).toBe("");
  }
});

test("a card on the board stays short", () => {
  const ticket = {
    status: "todo",
    assignee: { kind: "agent", id: "a", name: "Claude" },
  } as Ticket;
  const card = (changes: Partial<Ticket>) =>
    offlineCard({ ...ticket, ...changes }, [agent]);
  expect(card({})).toMatch(
    /^Ana's computer has been offline since .+\. New runs wait\.$/,
  );
  expect(card({})).not.toContain("People who");
  expect(card({ status: "in_progress" })).toContain("answered");
  expect(card({ status: "in_review" })).toContain("accepted");
  expect(card({ status: "in_progress", needsAttention: true })).toContain(
    "won't restart",
  );
  expect(card({ status: "done" })).toBe("");
  expect(offlineCard(ticket, [{ ...agent, status: "online" }])).toBe("");
});
