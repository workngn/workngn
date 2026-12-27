import { type ComponentType, createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { AINotice } from "./AINotice";
import { UseSection, useLimit } from "./AIUse";
import { ChangeSignIn } from "./ChangeSignIn";
import { InboxPage } from "./InboxPage";
import { SearchPage } from "./SearchPage";
import { ProjectLabels, TicketLabels } from "./TicketLabels";
import { useProjectTickets } from "./TicketPages";
import { useAgentList, useComputerList } from "./TicketRuns";
import { TicketSuggestions } from "./TicketSuggestions";
import { createWhoToName } from "./whoToName";

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));
const problem = { ok: false, message: "No reply." };
const answer = vi.hoisted(() => vi.fn());
vi.mock("./useAnswer", () => ({ useAnswer: answer }));
beforeEach(() => {
  vi.stubGlobal("window", { location: { origin: "https://example.com" } });
  answer.mockReset().mockReturnValue([problem, vi.fn(), vi.fn()]);
});
afterEach(() => {
  vi.unstubAllGlobals();
});
const props = {
  api: {},
  account: { email: "a@example.com" },
  members: {},
  ticket: {},
  channels: [],
  conversations: [],
  base: "",
  owner: true,
} as never;
function draw(part: ComponentType<never>) {
  return renderToStaticMarkup(
    createElement(MemoryRouter, null, createElement(part, props)),
  ).replaceAll("&#x27;", "'");
}

function Board() {
  const data = useProjectTickets(props, props, props);
  return (
    data.runMark({ id: "t", status: "in_progress" } as never) ?? data.runProblem
  );
}
function Agents() {
  return useAgentList(props, props).agentProblem;
}
function Computers() {
  return useComputerList(props, props).computerProblem;
}
function Limit() {
  return useLimit(props, props).limitProblem;
}

for (const [name, part] of [
  ["Written by", SearchPage],
  ["ticket labels", TicketLabels],
  ["project labels", ProjectLabels],
  ["waiting email", ChangeSignIn],
  ["suggestions", TicketSuggestions],
  ["monthly use", UseSection],
  ["AI notice", AINotice],
  ["monthly limit", Limit],
  ["board questions", Board],
  ["inbox questions", InboxPage],
  ["agents", Agents],
  ["computers", Computers],
] as const) {
  test(`${name} says when the first answer failed`, () => {
    const page = draw(part);
    expect(page).toContain("can't be shown. No reply. This page keeps trying.");
    expect(page).toContain("Try again</button>");
  });
}

test("the warning about stopped AI help can be tried again", () => {
  answer.mockReturnValueOnce([
    {
      ok: true,
      limit: 10,
      month: "2026-11",
      months: ["2026-11"],
      total: { cost: 0, requests: 0 },
      services: [],
      models: [],
    },
  ]);
  expect(draw(UseSection)).toContain("Try again</button>");
});

const run = {
  ticket: { id: "t", projectId: "p" },
  number: 1,
  question: "Which account?",
  since: "2026-11-02T00:00:00Z",
  workedSeconds: 0,
};
const stale = [{ ok: true, runs: [run] }, undefined, vi.fn(), problem];
test("the board keeps the question after a failed refresh", () => {
  answer.mockReturnValueOnce([]).mockReturnValueOnce(stale);
  expect(draw(Board)).toContain("Needs you");
});
test("the inbox keeps the question after a failed refresh", () => {
  const row = {
    id: "1",
    kind: "run_asks",
    about: "p/t/1",
    createdAt: run.since,
    text: "A question",
    done: false,
  };
  answer
    .mockReturnValueOnce(stale)
    .mockReturnValueOnce([{ ok: true, rows: [row], earlier: false }]);
  expect(draw(InboxPage)).toContain(run.question);
});

const channel = {
  id: "c",
  name: "chat",
  private: false,
  joined: true,
  general: false,
  archived: false,
  notify: "mentions" as const,
};
const bo = {
  id: "b",
  name: "Bo",
  role: "member" as const,
  joinedAt: "2026-03-03T12:00:00Z",
};
test("missing agent names stay distinct from a channel with no agents", async () => {
  for (const agents of [undefined, { agents: [], minutes: 0, cost: 0 }]) {
    const names = createWhoToName({
      me: "me",
      channels: [channel],
      members: async () => ({
        ok: true,
        members: [bo],
      }),
      inside: vi.fn(),
      agents: async () => agents,
      allAgents: async () => ({ ok: false, message: "No reply." }),
    });
    const found = await names("c");
    expect(found?.offered[0]?.name).toBe("Bo");
    expect(found?.agentProblem).toBeTruthy();
  }
});

test("a failed agent refresh keeps the last names alongside fresh people", async () => {
  const names = createWhoToName({
    me: "me",
    channels: [channel],
    members: async () => ({ ok: true, members: [bo] }),
    inside: vi.fn(),
    agents: async () => undefined,
  });
  const agent = {
    id: "a",
    name: "Helper",
    ownerName: "Bo",
    computerId: "pc",
    computerName: "PC",
    online: true,
    projects: [],
  };
  const found = await names("c", {
    offered: [],
    outside: [],
    agents: { agents: [agent], minutes: 5, cost: 1 },
  });
  expect(found?.offered.map((one) => one.name)).toEqual([
    "Bo",
    "Helper",
    "channel",
  ]);
  expect(found?.agentProblem).toBe(true);
});
