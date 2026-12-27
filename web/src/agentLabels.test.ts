import { type ComponentProps, createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { AgentByline } from "./AgentAnswer";
import { BoardPage } from "./BoardPage";
import { LinkSection } from "./LinkSection";
import { remembered } from "./remembered";
import { SearchPage } from "./SearchPage";
import { type InProject, ProjectTickets } from "./TicketPages";

const project = { id: "p", name: "Payments", prefix: "PAY" };
const agent = { kind: "agent", id: "a", name: "Max" };
const ticket = {
  id: "1",
  number: 1,
  projectId: project.id,
  title: "Receipt",
  status: "todo",
  priority: "none",
  assignee: agent,
};

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));
vi.mock("./useAnswer", () => ({
  useAnswer: () => [
    {
      ok: true,
      tickets: [ticket],
      agents: [],
      labels: [],
      runs: [],
      links: [{ kind: "blocks", ticket }],
      members: [],
      results: [
        {
          channelId: "c",
          message: {
            id: "m",
            author: { id: "b", name: "Bo" },
            answer: { agent },
            text: "Receipt",
            sentAt: "2026-01-01T12:00:00Z",
          },
        },
      ],
    },
  ],
}));

afterEach(() => vi.unstubAllGlobals());

function checkAgent(html: string) {
  expect(html).toContain("Max");
  expect(
    html.match(/<span class="w-hidden-text">[^<]*\bAgent\b/g) ?? [],
  ).toHaveLength(1);
}

test("the board identifies the agent on the card", () => {
  const props = {
    api: {},
    agentApi: {},
    base: "",
    channels: [],
    projects: { ok: true, projects: [project] },
    computerApi: {},
    live: {},
    forms: { read: () => ({ draft: { title: "" } }) },
  } as unknown as ComponentProps<typeof BoardPage>;
  checkAgent(
    renderToStaticMarkup(
      createElement(
        MemoryRouter,
        { initialEntries: ["/p/p/board"] },
        createElement(
          Routes,
          null,
          createElement(Route, {
            path: "/p/:projectId/board",
            element: createElement(BoardPage, props),
          }),
        ),
      ),
    ),
  );
});

test("the ticket list identifies the agent", () => {
  const props = { api: {}, base: "", project } as InProject;
  checkAgent(
    renderToStaticMarkup(
      createElement(MemoryRouter, null, createElement(ProjectTickets, props)),
    ),
  );
});

test("linked tickets identify the agent who has the ticket", () => {
  const props = {
    base: "",
    ticket: { id: "2" },
    projects: [project],
    readOnly: true,
  } as ComponentProps<typeof LinkSection>;
  checkAgent(
    renderToStaticMarkup(
      createElement(MemoryRouter, null, createElement(LinkSection, props)),
    ),
  );
});

test("search identifies the agent who answered", () => {
  vi.stubGlobal("window", { location: { origin: "https://example.com" } });
  const props = {
    accountId: "b",
    workspaceId: "w",
    base: "",
    channels: [],
    conversations: [],
    projects: [project],
    members: {},
  } as unknown as ComponentProps<typeof SearchPage>;
  const search = remembered.savePage(props, { words: "Receipt" });
  checkAgent(
    renderToStaticMarkup(
      createElement(
        MemoryRouter,
        { initialEntries: [{ pathname: "/search", state: { search } }] },
        createElement(SearchPage, props),
      ),
    ),
  );
});

test("an answer with a visible Agent label says it only once", () => {
  const html = renderToStaticMarkup(createElement(AgentByline, agent));
  expect(html.match(/\bAgent\b/g)).toEqual(["Agent"]);
});
