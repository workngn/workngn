import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Live } from "./live";
import { MyWorkPage } from "./MyWorkPage";
import { RunFacts } from "./RunFacts";
import { titleFrom } from "./threadTickets";
import type { MyRun, Tickets } from "./tickets";

// Known failure, see #1060: titleFrom removes mentions before it reads the bold formatting.
test.fails("a bold leading mention stays out of the title", () => {
  expect(
    titleFrom({
      text: "**<@person:a>** Fix checkout",
      mentions: [{ id: "a", name: "Ana" }],
    }),
  ).toBe("Fix checkout");
});

const ticket = (id: string) => ({
  id,
  title: id,
  projectId: "p",
  priority: "none",
  status: "todo",
});

vi.mock("./useAnswer", () => ({
  useAnswer: () => [
    {
      ok: true,
      tickets: [ticket("mine")],
      runs: [
        { ticket: ticket("review"), number: 1 },
        { ticket: ticket("queue"), number: 1, waiting: "folder" },
        { ticket: ticket("failure"), number: 1, ended: "failed" },
        { ticket: ticket("question"), number: 1, question: "Which one?" },
      ],
    },
  ],
}));

test("My work puts all four run groups in order above my tickets", () => {
  const html = renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(MyWorkPage, {
        base: "/w/1",
        projects: undefined,
        api: {} as Tickets,
        live: {} as Live,
      }),
    ),
  );
  const rows = Array.from(
    html.matchAll(/data-list-row="([^"]+)"/g),
    (match) => match[1],
  );
  expect(rows).toEqual([
    "run-question",
    "run-failure",
    "run-queue",
    "run-review",
    "mine",
  ]);
});

// Known failure, see #1060: RunFacts hides the duration until a run has worked for a full minute.
test.fails("My work shows how long a short run worked", () => {
  const run = {
    ticket: ticket("review"),
    number: 1,
    since: "2025-12-25T23:10:00Z",
    workedSeconds: 45,
  } as MyRun;
  const html = renderToStaticMarkup(createElement(RunFacts, { run }));
  expect(html).toContain("less than 1 min");
});

test("My work distinguishes a missing coding tool from a queue", () => {
  const words = (waiting: string) => {
    const run = {
      ticket: ticket("waiting"),
      number: 1,
      since: "2025-12-25T23:10:00Z",
      waiting,
    } as MyRun;
    return renderToStaticMarkup(createElement(RunFacts, { run }));
  };
  expect(words("missing-claude")).toContain("Claude Code is missing");
  expect(words("missing-codex")).toContain("Codex is missing");
  expect(words("turn")).toContain("It waits for its turn.");
});
