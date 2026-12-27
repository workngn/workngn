import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { assert, test } from "vitest";
import { useReacting } from "./MessageReactions";
import type { Message } from "./messages";
import { withWishes } from "./reactions";

const bo = { id: "b", name: "Bo" };

const question: Message = {
  id: "m",
  number: 1,
  author: bo,
  text: "Friday or Monday?",
  sentAt: "2026-12-01T10:00:00Z",
  reactions: [{ emoji: "❤️", people: [bo] }],
};

test("a plain heart joins the colored one straight away", () => {
  const shown = withWishes(question, [["❤", true]], "a");
  assert.deepEqual(shown.reactions?.[0]?.people, [
    bo,
    { id: "a", name: "You" },
  ]);
});

test("a choice still on its way is marked until the answer comes", () => {
  const shown = withWishes(question, [["👍", true]], "a");
  assert.propertyVal(shown.reactions?.[1], "pending", true);
  assert.notProperty(shown.reactions?.[0], "pending");
});

type Send = Parameters<typeof useReacting>[0];
type React = ReturnType<typeof useReacting>["react"];

function Row(props: { send: Send; give: (react: React) => void }) {
  props.give(useReacting(props.send).react);
  return null;
}
function choices(send: Send) {
  let choose!: React;
  const give = (react: React) => {
    choose = react;
  };
  renderToStaticMarkup(createElement(Row, { send, give }));
  return choose;
}

test("taking back a heart waits for the other keyboard spelling", async () => {
  const sent: boolean[] = [];
  const choose = choices(async (_, wanted) => {
    sent.push(wanted);
    return { ok: true };
  });
  const add = choose("❤", true);
  const remove = choose("❤️", false);
  assert.deepEqual(sent, [true]);
  await Promise.all([add, remove]);
  assert.deepEqual(sent, [true, false]);
});

test("a refused replacement keeps the previous choice", async () => {
  const sent: string[] = [];
  const choose = choices(async (emoji, wanted) => {
    sent.push(emoji);
    return wanted ? { ok: false, message: "Full" } : { ok: true };
  });
  const add = choose("👀", true);
  const remove = choose("👍", false);
  assert.isFalse(await add);
  assert.isFalse(await remove);
  assert.deepEqual(sent, ["👀"]);
});

test("an unverified typed emoji doesn't leave an empty choice", () => {
  const shown = withWishes(
    question,
    [
      ["🛤", true],
      ["❤️", false],
    ],
    bo.id,
  );
  assert.deepEqual(shown.reactions, question.reactions);
});

test("a switch saves the new choice first", async () => {
  const sent: string[] = [];
  const choose = choices(async (emoji, wanted) => {
    sent.push(wanted ? emoji : `remove ${emoji}`);
    return { ok: true };
  });
  const add = choose("👀", true);
  const remove = choose("👍", false);
  assert.deepEqual(sent, ["👀"]);
  await Promise.all([add, remove]);
  assert.deepEqual(sent, ["👀", "remove 👍"]);
});
