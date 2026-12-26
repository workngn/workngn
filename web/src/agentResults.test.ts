import { createElement as make } from "react";
import { expect, test, vi } from "vitest";
import { EditAgent } from "./AgentForm";
import { AgentPage } from "./AgentPage";
import { AgentSkills } from "./AgentSkills";
import { AgentTextView, TicketRunContext } from "./AgentText";
import { agent, agentProps, answers, computer, draw } from "./pageRender";
import { ReadChanges } from "./ReadChanges";
import type { Run } from "./tickets";

vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
}));
vi.mock("./useNarrow", () => ({ useNarrow: () => false }));

test("the owner knows which runs a save changes", () => {
  answers({ ok: true, agents: [agent] }, { ok: true, computers: [computer] });
  const html = draw(make(EditAgent, agentProps("bo")), "/:agentId", "/a");
  expect(html).toMatch(
    /new runs use these instructions and this model.*continue.*waits.*works.*answer.*Save changes/i,
  );
});

test("the owner knows which runs a skill changes, and what taking it away does", () => {
  answers({ ok: true, skills: [] });
  const html = draw(make(AgentSkills, { ...agentProps("bo"), agent }));
  expect(html).toMatch(
    /new runs use.*continue.*begun or waits.*take a skill away.*no run/i,
  );
});

test("a person who can use the agent knows who can edit it", () => {
  const shared = { ...agent, users: [{ id: "cy", name: "Cy" }] };
  answers({ ok: true, computers: [] }, { ok: true, agents: [shared] });
  const html = draw(make(AgentPage, agentProps("cy")), "/:agentId", "/a");
  expect(html).toContain("Only Bo can edit this agent.");
  expect(html).not.toContain("Edit agent");
});

const run = {
  id: "r",
  number: 2,
  agent: { id: agent.id, name: agent.name },
  takenAt: "2026-01-01",
  model: "haiku",
  level: "",
  usedModel: "actual",
} as Run;

test("a result without changed files links to its agent", () => {
  const html = draw(
    make(ReadChanges, { run, address: "/w/team/t" }),
    "/w/:workspaceId/t",
    "/w/team/t",
  );
  expect(html).toContain('href="/w/team/agents/a"');
});

test("received text shows the model of that run alongside its instructions", () => {
  const html = draw(
    make(
      TicketRunContext,
      { value: [{ ...run, id: "later", usedModel: "newer" }, run] },
      make(AgentTextView, {
        text: {
          runId: "r",
          parts: [{ kind: "instructions", text: "First" }],
          leftOut: 0,
        },
      }),
    ),
  );
  expect(html).toContain("Model: actual (chosen: Haiku)");
  expect(html).not.toContain("newer");
  expect(html).toContain("First");
});
