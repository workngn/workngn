import { createElement } from "react";
import { expect, test, vi } from "vitest";
import { AgentPage } from "./AgentPage";
import { agent, agentProps, answers, draw, failure } from "./pageRender";

// The editor store and screen width normally only have browser snapshots.
vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
}));
vi.mock("./useNarrow", () => ({ useNarrow: () => false }));

function show(result?: unknown, accountId = "bo") {
  answers({ ok: true, computers: [] }, result);
  const props = agentProps(accountId);
  return draw(createElement(AgentPage, props), "/:agentId", "/a");
}

test("a pending agent still has a way back", () => {
  const html = show();
  expect(html).toContain("See all agents");
  expect(html).not.toContain("This agent doesn't exist");
  expect(html).not.toContain("Edit agent");
});

test("a failed request is distinct from a missing agent", () => {
  const html = show(failure);
  expect(html).toContain("The agents can't be shown");
  expect(html).toContain("Server unavailable. This page keeps trying.");
  expect(show({ ok: true, agents: [] })).toContain("This agent doesn't exist");
});

test("the owner sees the disconnected computer and can edit", () => {
  const html = show({
    ok: true,
    agents: [{ ...agent, status: "needs_computer", instructions: "" }],
  });
  expect(html).toContain("None. Desk was disconnected.");
  expect(html).toContain("None yet");
  expect(html).toContain("Edit agent");
  expect(html).toContain("Archive agent");
});

test("a workspace owner who does not own the agent can only read it", () => {
  const other = { ...agent, id: "b", name: "Swift", instructions: "Skip." };
  const html = show({ ok: true, agents: [other, agent] }, "cy");
  expect(html).toContain("Read the guide.");
  expect(html).not.toContain("Skip.");
  expect(html).toContain("Ask Bo to use it");
  expect(html).not.toContain("Edit agent");
  expect(html).not.toContain("Archive agent");
});

test("only the agent owner can restore it", () => {
  const list = { ok: true, agents: [{ ...agent, archived: true }] };
  const html = show(list);
  expect(html).toContain("Nobody can use it while it's archived.");
  expect(html).toContain("Restore agent");
  expect(html).not.toContain("Edit agent");
  expect(show(list, "cy")).not.toContain("Restore agent");
});
