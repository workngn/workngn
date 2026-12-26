import { createElement as make } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { CreateAgent, EditAgent } from "./AgentForm";
import type { AgentProps } from "./AgentsPage";
import { createAgentForms, newAgent } from "./agentForms";

vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
}));

vi.mock("./AgentsPage", () => ({
  useAgents: () => ({
    result: {
      ok: true,
      agents: [
        {
          id: "",
          name: "Scout",
          ownerId: "a",
          archived: true,
          computerId: "2",
        },
      ],
    },
  }),
  useOwnComputers: () => ({
    computers: [{ id: "2", name: "Desk", status: "offline" }],
    disconnected: [{ id: "1", name: "Laptop" }],
  }),
}));

function page() {
  const forms = createAgentForms({ create: vi.fn(), change: vi.fn() }, vi.fn());
  const props = {
    forms,
    accountId: "a",
    base: "/team",
    workspace: {},
  } as AgentProps;
  const draw = (form: typeof CreateAgent) =>
    renderToStaticMarkup(make(MemoryRouter, null, make(form, props)));
  return { forms, draw };
}

test("an archived agent keeps the draft and explains how to save it later", () => {
  const { forms, draw } = page();
  forms.edit("", "instructions", "Check the tests.", "");
  const html = draw(EditAgent);
  expect(html).toContain("Check the tests.");
  expect(html).toMatch(/role="alert".*archived.*Restore/);
  expect(html.match(/role="alert"/g)).toHaveLength(1);
  expect(html).not.toContain('type="submit"');
});

test("the form names the disconnected computer until another is chosen", () => {
  const { forms, draw } = page();
  forms.edit(newAgent, "computerId", "1", "");
  const html = draw(CreateAgent);
  expect(html).toContain("Choose a computer");
  expect(html).toMatch(/role="alert".*Laptop was disconnected/);
  expect(html.match(/role="alert"/g)).toHaveLength(1);
  forms.edit(newAgent, "computerId", "2", "");
  expect(draw(CreateAgent)).not.toContain("disconnected");
});

test("the form says who reads the instructions and that earlier runs keep them", () => {
  const html = page().draw(CreateAgent);
  expect(html).toContain("Everyone here can read this");
  expect(html).toContain("passwords or anything private");
  expect(html).toContain("Earlier runs keep the text they got");
});
