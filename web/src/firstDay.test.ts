import { createElement as el, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { AgentFolders } from "./AgentFolders";
import { type AgentProps, AgentsPage } from "./AgentsPage";
import type { Agent } from "./agents";
import { ExamplePage } from "./ExamplePage";
import { useAnswer } from "./useAnswer";
import type { Workspaces } from "./workspaces";

vi.mock("./useAnswer", () => ({ useAnswer: vi.fn() }));
const answer = (value: unknown) =>
  vi
    .mocked(useAnswer)
    .mockReturnValueOnce([value, vi.fn(), vi.fn(), undefined, undefined]);
const pageOf = (child: ReactNode) =>
  renderToStaticMarkup(el(MemoryRouter, null, child));

const props = {
  accountId: "a",
  base: "/w/shop",
  workspace: { id: "shop", name: "Shop" },
  api: {},
  projects: [{ id: "p", prefix: "PAY", name: "Checkout" }],
} as AgentProps;

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetAllMocks();
});

test("returning to the example leads back to existing projects", () => {
  const page = (noProjects: boolean) =>
    pageOf(
      el(ExamplePage, {
        ...props,
        api: {} as Workspaces,
        state: "accepted",
        noProjects,
        onSaved: vi.fn(),
        onStale: vi.fn(),
      }),
    );
  expect(page(true)).toContain("Create project");
  expect(page(false)).toMatch(
    /href="\/w\/shop\/projects"[^>]*>Open your projects/,
  );
  expect(page(false)).not.toContain("Create project");
});

test("an empty agent list waits for the computer list", () => {
  vi.stubGlobal("window", { location: { origin: "http://localhost" } });
  const page = (computers: unknown) => {
    answer({ ok: true, agents: [] });
    answer(computers);
    return pageOf(el(AgentsPage, props));
  };
  expect(page(undefined)).not.toContain("Create an agent");
  expect(page({ ok: false, message: "Computers unavailable" })).toContain(
    "Computers unavailable",
  );
  expect(page({ ok: true, computers: [] })).toContain("Connect a computer");
  const computer = { ownerId: "a", status: "online" };
  expect(page({ ok: true, computers: [computer] })).toContain(
    "Create an agent",
  );
});

test("only a current approval leads the owner to the project's tickets", () => {
  vi.stubGlobal("window", { location: { origin: "http://localhost" } });
  const page = (removed: boolean) => {
    const folder = {
      projectId: "p",
      prefix: "PAY",
      projectName: "Checkout",
      name: "shop",
      removed,
    };
    answer({ ok: true, folders: [folder] });
    const agent = {
      ownerId: "a",
      computerId: "c",
      name: "Finch",
      status: "online",
    } as Agent;
    return pageOf(el(AgentFolders, { ...props, agent, computer: undefined }));
  };
  expect(page(false)).toMatch(/href="\/w\/shop\/p\/p"[^>]*>Open PAY tickets/);
  expect(page(true)).not.toContain("Open PAY tickets");
});
