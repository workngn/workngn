import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import type { Message } from "./messages";
import { RunQuestion } from "./RunQuestion";
import {
  SendToAgent,
  ThreadAnswersContext,
  UseQuestion,
} from "./ThreadAnswers";
import type { Run, Tickets } from "./tickets";

// Start the ticket with a draft for the first question.
const draft = vi.hoisted(() => vi.fn());
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useState: (initial: unknown) => react.useState(draft() ?? initial),
    useEffect: (effect: () => void) => effect(),
  };
});

const agent = {
  id: "a",
  name: "Finch",
  ownerId: "sam",
  users: [{ id: "bo", name: "Bo" }],
} as Agent;
const props = {
  accountId: "sam",
  agents: [agent],
  address: "",
  api: {} as Tickets,
  onChange: vi.fn(),
};
function run(number: number, id = "run") {
  return {
    id,
    agent: { id: agent.id, name: agent.name },
    state: "paused",
    question: {
      number,
      kind: "question",
      text: "Which?",
      choices: [] as string[],
      askedAt: "2026-12-25T10:00:00Z",
    },
  } as Run;
}

test("an unused answer stays beside the next empty box", () => {
  draft.mockReturnValueOnce({ 1: "Half an answer" });
  const html = renderToStaticMarkup(
    createElement(RunQuestion, { ...props, run: run(2) }),
  );
  expect(html).toContain("“Half an answer”");
  expect(html).toMatch(/Copy<span[^>]*> the text/);
  expect(html).toMatch(/<textarea[^>]*><\/textarea>/);
});

test.each([
  ["answered", { ...run(1), state: "working" } as Run],
  ["another question", run(2)],
  ["another run", run(1, "other")],
] as const)("a reply confirmation closes for %s", (_, current) => {
  const onExpired = vi.fn();
  const confirmation = {
    message: {
      threadId: "t",
      text: "Either",
      author: { name: "Bo" },
    } as Message,
    target: { runId: "run", number: 1 },
    onClose: vi.fn(),
    onExpired,
  };
  const html = renderToStaticMarkup(
    createElement(
      ThreadAnswersContext.Provider,
      { value: { ...props, runs: [current] } },
      createElement(UseQuestion, confirmation),
    ),
  );
  expect(html).not.toContain("Give this reply");
  expect(onExpired).toHaveBeenCalledOnce();
});

test("a corrected reply can be sent again only until the run has that version", () => {
  const message = { id: "m", threadId: "t", text: "Use green" } as Message;
  const current = run(1);
  const sent = {
    number: 1,
    messageId: message.id,
    author: "Bo",
    sentAt: "2026-12-25T10:01:00Z",
    text: "",
    state: "heard",
    gone: "changed",
  } as const;
  current.messages = [sent];
  const actions = () =>
    renderToStaticMarkup(
      createElement(
        ThreadAnswersContext.Provider,
        { value: { ...props, runs: [current] } },
        createElement(SendToAgent, { message, onOpen: vi.fn() }),
      ),
    );
  expect(actions()).toContain("Send to Finch");
  current.messages.push({
    ...sent,
    number: 2,
    text: message.text,
    gone: undefined,
  });
  expect(actions()).not.toContain("Send to Finch");
});
