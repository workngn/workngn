import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { keepRunTexts } from "./keptRunTexts";
import { RunQuestion } from "./RunQuestion";
import { RunTextsContext } from "./RunTalk";
import type { Run, Tickets } from "./tickets";

test("a finished run shows the phone's answer beside the unused laptop draft", () => {
  const owner = { accountId: "ana", workspaceId: "w" };
  const texts = keepRunTexts(owner, () => false);
  texts.of("r", "answers").set("1", "Keep both");
  const run = {
    id: "r",
    state: "finished",
    agent: { id: "a", name: "Finch" },
    question: {
      number: 1,
      kind: "question",
      text: "Which?",
      choices: [] as string[],
      askedAt: "2026-12-25T10:00:00Z",
      answer: {
        author: "Ana",
        text: "The older one",
        answeredAt: "2026-12-25T10:01:00Z",
      },
    },
  } as Run;
  const form = createElement(RunQuestion, {
    accountId: "ana",
    agents: [],
    run,
    api: {} as Tickets,
    address: "",
    onChange: () => {},
  });
  const html = renderToStaticMarkup(
    createElement(RunTextsContext, { value: texts.of }, form),
  );
  expect(html).toContain("Keep both");
  expect(html).not.toContain("<textarea");
  expect(html).toContain("Ana answered");
  expect(html).toContain("The older one");
});
