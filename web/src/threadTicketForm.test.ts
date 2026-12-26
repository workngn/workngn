import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Live } from "./live";
import type { Project } from "./projects";
import { TicketForm } from "./ThreadTicket";
import { inProject, type Unfinished } from "./threadDrafts";
import type { Tickets } from "./tickets";

vi.mock("./useAnswer", () => ({
  useAnswer: () => [
    {
      ok: true,
      members: [{ id: "b", name: "Bo" }],
      labels: [{ id: "bug", name: "Bug" }],
    },
  ],
}));

function form(part: Partial<Unfinished>) {
  return renderToStaticMarkup(
    createElement(TicketForm, {
      typed: { id: "id", title: "Cards", projectId: "p", ...part },
      projects: [{ id: "p", name: "Shop", prefix: "PAY" } as Project],
      api: {} as Tickets,
      live: {} as Live,
      assignees: vi.fn(),
      warning: undefined,
      onType: vi.fn(),
      onCancel: vi.fn(),
      onDiscard: vi.fn(),
      onSave: vi.fn(),
    }),
  );
}

test("a thread shows the saved choices with More closed", () => {
  const html = form({ assigneeId: "b", priority: "urgent", labelIds: ["bug"] });
  expect(html).toContain("More · Bo, Urgent, Bug");
  expect(html).not.toContain("Assignee");
  expect(html).not.toContain("Description");
});

test("a suggested description stays visible with one summary of its choices", () => {
  const html = form({
    drafted: {
      description: "Old cards fail",
      priority: "high",
      labelIds: ["bug"],
      from: {
        service: "Example",
        model: "Small",
        messages: 1,
        sentMessages: 1,
      },
    },
  });
  expect(html).toContain("Old cards fail");
  expect(html).toContain("More · High, Bug");
  expect(html).not.toContain("Priority");
  expect(html).not.toContain("Remove the label");
});

test("changing project drops only the old project's labels", () => {
  const ticket: Unfinished = {
    id: "id",
    title: "Cards",
    projectId: "shop",
    assigneeId: "b",
    priority: "urgent",
    labelIds: ["bug"],
  };
  expect(inProject(ticket, "shop")).toEqual(ticket);
  expect(inProject(ticket, "web")).toEqual({
    ...ticket,
    projectId: "web",
    labelIds: [],
  });
  const drafted = {
    description: "Old cards",
    priority: "high" as const,
    labelIds: ["bug"],
    from: { service: "Example", model: "Small", messages: 1, sentMessages: 1 },
  };
  const start = { id: "id", title: "Cards", projectId: "shop", drafted };
  expect(inProject(start, "web")).toEqual({
    ...start,
    projectId: "web",
    drafted: { ...drafted, labelIds: [] },
  });
});
