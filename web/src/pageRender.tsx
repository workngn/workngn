import type { ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, beforeEach, vi } from "vitest";
import type { AgentProps } from "./AgentsPage";
import { createAgentForms } from "./agentForms";
import type { Agent } from "./agents";
import type { Computer } from "./computers";
import type { Live } from "./live";
import type { Skill } from "./skills";
import * as requests from "./useAnswer";
import type { Workspace } from "./workspaces";

const answer = vi.fn();

beforeEach(() => {
  vi.stubGlobal("window", { location: { origin: "https://example.com" } });
  answer.mockReset().mockReturnValue([]);
  vi.spyOn(requests, "useAnswer").mockImplementation(answer);
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

// Supply the first answers for a page and its sections without starting requests.
export function answers(...results: unknown[]) {
  for (const result of results) answer.mockReturnValueOnce([result]);
}

// AgentsPage can redraw while it remembers the list.
export function agentLists(agents: Agent[], computers: Computer[]) {
  const list = vi.fn();
  answer.mockImplementation((ask: unknown) =>
    ask === list ? [{ ok: true, agents }] : [{ ok: true, computers }],
  );
  return { list };
}

export function draw(page: ReactNode, path = "/", address = "/") {
  return renderToStaticMarkup(
    <MemoryRouter initialEntries={[address]}>
      <Routes>
        <Route path={path} element={page} />
      </Routes>
    </MemoryRouter>,
  ).replaceAll("&#x27;", "'");
}

export const failure = { ok: false, message: "Server unavailable." };
export const workspace: Workspace = {
  id: "w",
  name: "Studio",
  role: "owner",
  files: false,
};

// Bo owns the agent. Cy owns the workspace.
export function agentProps(accountId: string, api = {}): AgentProps {
  const agents = api as AgentProps["api"];
  return {
    base: "/w",
    accountId,
    workspace: { ...workspace, role: accountId === "bo" ? "member" : "owner" },
    api: agents,
    forms: createAgentForms(agents, () => {}),
    projects: [],
    live: {} as Live,
    onSessionEnded: () => {},
  };
}

const date = "2026-01-01T00:00:00Z";
export const skill: Skill = {
  id: "s",
  name: "proofread",
  description: "Before publishing",
  authorId: "bo",
  authorName: "Bo",
  version: 2,
  archived: false,
  changedAt: date,
};

export const computer: Computer = {
  id: "c",
  name: "Desk",
  system: "Linux",
  ownerId: "bo",
  ownerName: "Bo",
  status: "online",
  lastSeenAt: date,
};

export const agent: Agent = {
  id: "a",
  name: "Finch",
  ownerId: "bo",
  ownerName: "Bo",
  computerId: computer.id,
  computerName: computer.name,
  status: "online",
  lastSeenAt: date,
  instructions: "Read the guide.",
  tool: "claude",
  model: "",
  level: "",
  archived: false,
  users: [],
};
