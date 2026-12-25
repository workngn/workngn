import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import { RunQuestion } from "./RunQuestion";
import type { Run, Tickets } from "./tickets";

// Render the busy state. The browser test holds the actual request open.
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useState: (initial: unknown) =>
      react.useState(initial === false ? true : initial),
  };
});

function sending(kind: "command" | "question") {
  const agent = {
    id: "a",
    name: "Finch",
    ownerId: "sam",
    users: [{ id: "bo", name: "Bo" }],
  } as Agent;
  return renderToStaticMarkup(
    createElement(RunQuestion, {
      accountId: "sam",
      agents: [agent],
      run: {
        state: "paused",
        agent: { id: agent.id, name: agent.name },
        computerOwner: { id: "sam", name: "Sam" },
        question: {
          number: 1,
          kind,
          text: "Check?",
          choices: [] as string[],
          askedAt: "2026-12-25T10:00:00Z",
          forRunAllowed: true,
        },
      } as Run,
      api: {} as Tickets,
      address: "",
      onChange: () => {},
    }),
  );
}

test("all three decisions are busy together", () => {
  const html = sending("command");
  expect(html).toContain("Sending decision…");
  expect(html.match(/<button[^>]*aria-disabled="true"/g)).toHaveLength(3);
});

test("the answer stays read-only while sending", () => {
  const html = sending("question");
  expect(html).toMatch(/<textarea[^>]*readonly/i);
  expect(html).toContain("Sending…");
});
