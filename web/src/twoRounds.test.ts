import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import type { Live } from "./live";
import type { Message } from "./messages";
import type { Project } from "./projects";
import { QuestionInThread, ThreadAnswersContext } from "./ThreadAnswers";
import { ProjectTickets } from "./TicketPages";
import { stateNews } from "./TicketRuns";
import { noticeFor } from "./teller";
import type { Run, Ticket, Tickets } from "./tickets";

const agent = { id: "a", name: "Finch", ownerId: "ana" } as Agent;
const question = {
  number: 2,
  kind: "command" as const,
  text: "make",
  choices: [] as string[],
  askedAt: "2026-12-26T10:00:00Z",
};
const run = {
  number: 1,
  agent: { id: agent.id, name: agent.name },
  state: "paused",
  computerOwner: { id: "ana", name: "Ana" },
  question,
} as Run;
const api = { myRuns: vi.fn() } as unknown as Tickets;

test("only the new notice in a run shows the open command", () => {
  const value = {
    runs: [run],
    agents: [agent],
    accountId: "ana",
    status: "in_progress" as const,
    address: "",
    api,
    onChange: vi.fn(),
  };
  function line(sentAt: string) {
    const message = {
      run: { number: 1 },
      notice: true,
      text: "Finch has a question on PAY-1",
      sentAt,
    } as Message;
    return renderToStaticMarkup(
      createElement(
        ThreadAnswersContext.Provider,
        { value },
        createElement(QuestionInThread, { message }),
      ),
    );
  }
  const before = line("2026-12-26T09:00:00Z");
  expect(before).toContain("This question is closed.");
  expect(before).not.toContain("make");
  expect(line("2026-12-26T10:00:01Z")).toContain("make");
});

test("a notification opens the current run even after a send back", () => {
  const item = { about: "p/t/1", id: "n", createdAt: "", text: "Finch" };
  for (const kind of ["run_asks", "run_ended"])
    expect(noticeFor({ ...item, kind }, "/w/w", [], []).page).toBe(
      "/w/w/p/p/t/t#current-run",
    );
});

test("the spoken state changes when the owner decides before work resumes", () => {
  expect(stateNews(run, false, [agent], "ana")).toContain("Needs you");
  expect(stateNews(run, false, [agent], "bo")).toContain("Waiting");
  const answer = {
    author: "Ana",
    decision: "once" as const,
    answeredAt: "",
    text: "",
  };
  const decided = { ...run, question: { ...question, answer } };
  expect(stateNews(decided, false, [agent], "ana")).toContain("Waiting");
});

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));
const ask = vi.hoisted(() => vi.fn());
vi.mock("./useAnswer", () => ({ useAnswer: ask }));
test("the project list shows the same question and review marks as the board", () => {
  const ticket = {
    id: "t",
    number: 1,
    title: "Pay",
    priority: "none",
    projectId: "p",
    assignee: { kind: "agent", id: agent.id, name: agent.name },
    status: "in_progress",
  } as Ticket;
  function list(one: Ticket, question?: string) {
    const runs = question ? [{ ticket: one, number: 2, question }] : [];
    ask.mockImplementation((load: unknown) => [
      load === api.myRuns
        ? { ok: true, runs }
        : { ok: true, tickets: [one], labels: [] },
    ]);
    return renderToStaticMarkup(
      createElement(
        MemoryRouter,
        null,
        createElement(ProjectTickets, {
          project: { id: "p", prefix: "PAY" } as Project,
          base: "/w/w",
          api,
          accountId: "ana",
          workspaceId: "w",
          live: {} as Live,
        }),
      ),
    );
  }
  expect(list(ticket, "Which?")).toContain("Needs you");
  expect(list(ticket)).not.toContain("Needs you");
  expect(
    list({ ...ticket, status: "in_review", awaitingDecision: true }),
  ).toContain("Waits for a decision");
  expect(list({ ...ticket, status: "done" })).not.toContain(
    "Waits for a decision",
  );
});
