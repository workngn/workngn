import { type ComponentProps, createElement } from "react";
import { expect, test } from "vitest";
import { ChangesPage } from "./ChangesPage";
import { agent, answers, draw, failure } from "./pageRender";

const projects = {
  ok: true,
  projects: [{ id: "p", prefix: "DOC", homeChannelId: "docs" }],
};
const ticket = {
  ok: true,
  ticket: {
    id: "t",
    projectId: "p",
    number: 7,
    title: "Fix spelling",
    status: "in_review",
  },
};
const run = {
  id: "r",
  number: 2,
  agent: { id: agent.id, name: agent.name },
  state: "finished",
  computerName: "Desk",
  work: { saved: true, hooks: [], unclear: [], leftOut: [], files: 1 },
};
const runs = { ok: true, runs: [run] };

function show(result?: unknown, accountId = "bo", archived = false) {
  const props = {
    projects: result,
    channels: [{ id: "docs", archived }],
    base: "/w",
    workspaceId: "w",
    accountId,
    api: {},
    agentApi: {},
    computerApi: {},
  } as ComponentProps<typeof ChangesPage>;
  return draw(
    createElement(ChangesPage, props),
    "/:projectId/:ticketId/:number",
    "/p/t/2",
  );
}

test("pending projects and runs do not report a missing ticket or run", () => {
  answers(ticket);
  for (const html of [show(), show(projects)]) {
    expect(html).toContain('role="status"');
    expect(html).not.toContain("doesn't exist");
    expect(html).not.toContain("decide at the end");
  }
});

test("a failed run list is different from no runs", () => {
  answers(ticket, failure);
  const html = show(projects);
  expect(html).toContain("The ticket can't be shown");
  expect(html).toContain("Server unavailable. This page keeps trying.");
});

test("an empty list links back to the ticket without a run", () => {
  answers(ticket, { ok: true, runs: [] });
  const html = show(projects);
  expect(html).toContain("DOC-7 Fix spelling");
  expect(html).toContain("DOC-7 has no run with this number.");
});

test("a ticket gone from the project points back to projects", () => {
  answers({ ok: false, missing: true });
  const html = show(projects);
  expect(html).toContain("This ticket doesn't exist");
  expect(html).toContain("See all projects");
  expect(html).not.toContain("Fix spelling");
});

test("only someone who can use the agent gets the decision link", () => {
  for (const accountId of ["bo", "cy"]) {
    answers(ticket, runs, { ok: true, agents: [agent] });
    const html = show(projects, accountId);
    expect(html).toContain("What Finch changed");
    expect(html).toContain("Run 2 on Desk");
    expect(html.includes("decide at the end")).toBe(accountId === "bo");
  }
});

test("nobody decides about a result in an archived project", () => {
  answers(ticket, runs, { ok: true, agents: [agent] });
  const html = show(projects, "bo", true);
  expect(html).toContain("What Finch changed");
  expect(html).not.toContain("decide at the end");
});

test("continued work says where it began even with an archived agent", () => {
  answers(
    ticket,
    {
      ok: true,
      runs: [
        { ...run, continues: 1 },
        { ...run, id: "first", number: 1 },
      ],
    },
    { ok: true, agents: [{ ...agent, archived: true }] },
  );
  const html = show(projects);
  expect(html).toContain("These are all changes since run 1");
  expect(html).not.toContain("decide at the end");
});
