import { readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import type { Agent } from "./agents";
import type { Computer, ToolOnComputer } from "./computers";
import { localFormat } from "./localTime";
import { offlineCard, offlineTicket, offlineWords } from "./offlineAgent";
import { pausedWords } from "./questions";
import { dateRuns } from "./runTime";
import { reach } from "./runWords";
import { TicketQuestion } from "./StartQuestion";
import type { Preview, Run, Ticket } from "./tickets";
import { unsupportedTools } from "./toolsOfAgent";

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
        computers: [],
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

test("the start question promises no tools that the real Claude Code doesn't get yet", () => {
  const tools: Preview["text"]["tools"] = [
    { toolId: "s", name: "Sentry", takenAway: false },
  ];
  const show = (key: ToolOnComputer["key"], more: Partial<Preview> = {}) => {
    const claude = { tool: "claude", state: "ready", version: "2", key };
    const found = { git: "ready", checkedAt: "2027-01-01", tools: [claude] };
    return renderToStaticMarkup(
      createElement(TicketQuestion, {
        name: "PAY-1",
        computers: [{ id: "c", name: "Laptop", tools: found } as Computer],
        asked: {
          ticketId: "t",
          prompt: { preview: { ...preview, ...more } },
          answer: () => {},
        },
      }),
    );
  };
  const start = { ...preview.start, workspace: true };
  const text = { ...preview.text, tools };
  const not =
    "On Laptop, Claude can&#x27;t search the workspace, create tickets or use connected tools yet.";
  for (const more of [{ start }, { text }, { start, text }]) {
    const real = show("there", more);
    expect(real).toContain(not);
    expect(real).not.toContain("public channels");
    expect(real).not.toContain("Sentry");
  }
  expect(show("there")).not.toContain(not);
  const pretend = show("unsupported", { start, text });
  expect(pretend).toContain("all public channels");
  expect(pretend).toContain("the connected tool Sentry");
  expect(pretend).not.toContain(not);
  // Whoever opens the tools for the real one also changes reach in runWords.ts.
  const runner = new URL("../../internal/runner/real.go", import.meta.url);
  expect(readFileSync(runner, "utf8")).toMatch(/triedWorkspace\s*= false/);
});

test("start and continue explain missing tools without promising access", () => {
  const computer = {
    id: "c",
    tools: {
      git: "ready",
      checkedAt: "2027-01-01",
      tools: [{ tool: "claude", state: "ready", version: "2", key: "there" }],
    },
  } as Computer;
  const privateTicket = {
    ...preview,
    text: { ...preview.text, toolsLeftOut: true },
  };
  expect(reach(privateTicket, [computer]).words.join(" ")).toContain(
    "tickets in private channels",
  );
  expect(unsupportedTools("claude", computer)).toContain(
    "Claude Code can't use connected tools",
  );
  const codex = reach(
    {
      ...preview,
      start: { ...preview.start, tool: "codex" },
      text: {
        ...preview.text,
        tools: [{ toolId: "s", name: "Sentry", takenAway: false }],
      },
    },
    [],
  );
  expect(codex.words).toEqual(["Codex can't use connected tools."]);
  expect(codex.text.tools).toBeUndefined();
});

test("a timed out approval cannot promise to resume while the computer is offline", () => {
  for (const kind of ["command", "action"]) {
    const run = {
      state: "paused",
      question: { kind, until: "2020-01-01T00:00:00Z" },
    } as Run;
    dateRuns(
      [run],
      new Response("", { headers: { Date: "Wed, 01 Jan 2020 00:00:00 GMT" } }),
    );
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
