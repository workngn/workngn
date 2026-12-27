import { createElement } from "react";
import { expect, test } from "vitest";
import { AgentsPage } from "./AgentsPage";
import {
  agent,
  agentLists,
  agentProps,
  answers,
  computer,
  draw,
  failure,
} from "./pageRender";

function show(api = {}, accountId = "bo") {
  const props = agentProps(accountId, api);
  return draw(createElement(AgentsPage, props));
}

test("a pending or failed request never suggests an empty workspace", () => {
  const html = show();
  expect(html).toContain(">Agents<");
  expect(html).not.toContain("No agents yet");
  answers(failure);
  const problem = show();
  expect(problem).toContain("The agents can't be shown");
  expect(problem).toContain("Server unavailable. This page keeps trying.");
});

test("connect your own computer before creating the first agent", () => {
  const html = show(agentLists([], [computer]), "cy");
  expect(html).toContain("No agents yet");
  expect(html).toContain("Connect a computer");
  expect(html).not.toContain("Create an agent");
  expect(show(agentLists([], [computer]))).toContain("Create an agent");
});

test("only the owner can replace a disconnected computer", () => {
  const api = agentLists([{ ...agent, status: "needs_computer" }], []);
  const html = show(api);
  expect(html).toContain("Bo (you)");
  expect(html).toContain("Choose a computer");
  const member = show(api, "cy");
  expect(member).toContain("Ask Bo to use it");
  expect(member).not.toContain("Choose a computer");
});

test("many agents distinguish shared ones from those you own", () => {
  const agents = Array.from({ length: 10 }, (_, i) => ({
    ...agent,
    id: String(i),
    name: `Bird ${i}`,
    users: i === 3 ? [{ id: "cy", name: "Cy" }] : [],
  }));
  const html = show(agentLists(agents, []), "cy");
  expect(html).toContain("Find an agent");
  expect(html).toContain("You can use (1)");
  expect(html).toContain("Yours (0)");
  expect(html).toContain("You can use it");
});

test("an archived agent stays behind the archive button", () => {
  const html = show(agentLists([{ ...agent, archived: true }], []));
  expect(html).toContain("No agents in use");
  expect(html).toContain("Show archived agents (1)");
  expect(html).not.toContain("Finch");
});

test("members can reach their use even after the last agent is archived", () => {
  const html = show(agentLists([{ ...agent, archived: true }], []));
  expect(html).toMatch(/href="\/w\/ai"[^>]*>Your use of agents<\/a>/);
});
