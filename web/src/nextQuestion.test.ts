import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import { keepRunTexts } from "./keptRunTexts";
import type { Message } from "./messages";
import { RunQuestion } from "./RunQuestion";
import { RunTextsContext } from "./RunTalk";
import {
  AddAsComment,
  SendToAgent,
  ThreadAnswersContext,
  UseQuestion,
} from "./ThreadAnswers";
import type { Run, Tickets } from "./tickets";

vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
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
  status: "in_review" as const,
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
  const answers = keepRunTexts(
    { accountId: "sam", workspaceId: "shop" },
    () => false,
  ).of("run", "answers");
  answers.set("1", "Half an answer");
  const html = renderToStaticMarkup(
    createElement(
      RunTextsContext.Provider,
      { value: () => answers },
      createElement(RunQuestion, { ...props, run: run(2) }),
    ),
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

test("a late message can become a comment only while the agent can still get it", () => {
  const ended = {
    ...run(1),
    state: "finished",
    question: undefined,
    computerName: "Laptop",
    endedAt: "2026-12-25T10:00:00Z",
    work: { saved: true, files: 1 },
  } as unknown as Run;
  const message = {
    threadId: "thread",
    text: "Please try only twice.",
    author: { id: "bo", name: "Bo" },
    sentAt: "2026-12-25T10:01:00Z",
    mentions: [],
  } as unknown as Message;
  const offers = (changes: object, late = message) =>
    renderToStaticMarkup(
      createElement(
        ThreadAnswersContext.Provider,
        { value: { ...props, runs: [ended], ...changes } },
        createElement(AddAsComment, { message: late, onOpen: vi.fn() }),
      ),
    ) !== "";
  const at = (computerName: string) =>
    [{ ...agent, status: "online", computerName }] as Agent[];
  expect(offers({ agents: at("Laptop") })).toBe(true);
  expect(offers({ agents: at("Server") })).toBe(false); // the work stayed on the laptop
  expect(offers({ agents: [{ ...agent, archived: true }] })).toBe(false);
  expect(offers({ agents: [] })).toBe(false); // the project is archived
  expect(offers({ status: "done" })).toBe(false);
  expect(offers({ runs: [{ ...ended, accepted: {} }] })).toBe(false);
  expect(
    offers({}, { ...message, sentAt: "2026-12-25T09:59:00Z" } as Message),
  ).toBe(false);
});
