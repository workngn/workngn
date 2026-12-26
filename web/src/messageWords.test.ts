import { createElement as make } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { inWords } from "./arrived";
import { FormattedText } from "./FormattedText";
import { fileNames, inboxPreview, messageStart } from "./inbox";
import type { Message } from "./messages";
import { createOutbox, hiddenReplies } from "./outbox";
import { excerpt } from "./search";
import { noticeFor } from "./teller";
import { titleFrom } from "./threadTickets";

const id = "0190a000-0000-7000-8000-000000000008";
const gone = "<@person:0190a000-0000-7000-8000-000000000009>";
const url = "https://example.com/report";
const file = "*plan*.pdf";
const message = (text: string): Message => ({
  id: "m",
  number: 1,
  author: { id: "a", name: "Ana" },
  sentAt: "2027-01-01T10:00:00Z",
  text,
  mentions: [{ id, name: "Bo" }],
  files: text
    ? []
    : [{ id: "f", name: file, size: 1, type: "application/pdf" }],
});

function inbox(m: Message) {
  if (!m.text) return fileNames(m);
  return renderToStaticMarkup(
    make(MemoryRouter, {}, make(FormattedText, inboxPreview(m))),
  )
    .replace(/<li value="(\d+)"[^>]*>/g, "$1. ")
    .replace(/<\/(?:p|pre|li)>/g, " ")
    .split(/<[^>]+>/)
    .join("")
    .replaceAll("&lt;", "<")
    .replaceAll("&gt;", ">")
    .replace(/\s+/g, " ")
    .trim();
}

const notice = (m: Message) =>
  noticeFor(
    {
      id: "n",
      kind: "mention",
      channelId: "c",
      createdAt: m.sentAt,
      message: m,
    },
    "",
    [],
    [],
  ).text;
const search = (m: Message) =>
  excerpt(m, "")
    .map((p) => p.text)
    .join("") || fileNames(m);

function thread(m: Message) {
  const box = createOutbox(
    async () => ({ ok: false, message: "Offline" }),
    () => false,
  );
  vi.spyOn(box, "entries").mockReturnValue([
    {
      ...m,
      files: m.files?.map((f) => ({
        ...f,
        key: f.id,
        state: "ready" as const,
        done: 1,
      })),
      channelId: "c",
      threadId: "t",
      problem: "Offline",
    },
  ]);
  return hiddenReplies(box, "c", new Set(), undefined)[0]?.text;
}

// Each row gives the words people see or hear, ignoring the inbox's styling.
test.each([
  // typed, inbox, notification, search, title, button, thread
  ["_a **bold** word_", ...same("a bold word")],
  ["Use `**x**`", ...same("Use **x**")],
  ["```\na\nb\n```", ...same("a b", "a")],
  ["~~~\n<@channel>", ...same("<@channel>")],
  ["> outer\n> > inner", ...same("outer inner", "outer")],
  ["3. one\n8. two", ...same("3. one 8. two", "one")],
  ["- one\n  - two", ...same("one two", "one")],
  [`[the plan](${url})`, ...same("the plan")],
  [url, ...same(url)],
  [`Ask <@person:${id}>`, ...same("Ask @Bo")],
  ["<@channel> look", ...same("@channel look", "look")],
  [`Ask ${gone}`, ...same(`Ask ${gone}`, "Ask @someone")],
  ["APP-12", ...same("APP-12")],
  ["👩🏽‍💻", ...same("👩🏽‍💻")],
  ["one\n\ntwo", ...same("one two", "one")],
  ["", ...same(file, "")],
  ["2*3*4 [", ...same("2*3*4 [")],
  [`[short](${url}/${"a".repeat(430)})`, ...same("short")],
])("words of %s", (typed, ...expected) => {
  const m = message(typed);
  expect
    .soft([
      inbox(m),
      notice(m),
      search(m),
      titleFrom(m),
      messageStart(m),
      thread(m),
    ])
    .toEqual(expected);
  expect(inWords([m])).toEqual([`Ana: ${expected[0]}`]);
});

function same(words: string, title = words) {
  return [words, words, words, title, words, words] as const;
}

test("a cut keeps whole signs and the last complete word", () => {
  for (const [length, show] of [
    [60, messageStart],
    [200, notice],
    [200, titleFrom],
  ] as const) {
    const start = "x".repeat(length - 2);
    expect.soft(show(message(`${start}👩🏽‍💻more`))).toBe(`${start}…`);
    const whole = `a ${"b".repeat(length - 3)}`;
    expect.soft(show(message(`${whole} more`))).toBe(`${whole}…`);
    expect.soft(show(message(`See ${url}/${"x".repeat(410)}`))).toBe("See…");
  }
});

test("shortening 10,000 characters of formatting takes less than 20 ms", () => {
  const m = message("**a** `b` ".repeat(1000));
  // The best of five, because a busy computer can hold up any single one.
  const times = [1, 2, 3, 4, 5].map(() => {
    const start = performance.now();
    expect(messageStart(m)).toMatch(/…$/);
    return performance.now() - start;
  });
  expect(Math.min(...times)).toBeLessThan(20);
});

test("search keeps a whole matching address when it fits without the earlier words", () => {
  const address = `${url}/${"x".repeat(230)}`;
  const m = message(`${"before ".repeat(11)}${address} after`);
  const result = excerpt(m, "example")
    .map((piece) => piece.text)
    .join("");
  expect(result).toContain(address);
});

test("a short code label is visible above the code in the conversation", () => {
  const m = message("~~~go\nprint(1)\n~~~");
  expect([inbox(m), notice(m), search(m), messageStart(m), thread(m)]).toEqual(
    Array(5).fill("go print(1)"),
  );
});

test("a long message keeps its look in the inbox, unless the cut goes through formatting", () => {
  const look = (text: string) =>
    renderToStaticMarkup(
      make(MemoryRouter, {}, make(FormattedText, inboxPreview(message(text)))),
    );
  const long = "word ".repeat(100);
  const kept = look(`**Now** see ${url}\n- one\n- two\n\n${long}`);
  expect(kept).toContain("<strong>Now</strong>");
  expect(kept).toContain(`href="${url}"`);
  expect(kept).toContain("<li>");
  const cut = look(`Now **${long.trim()}**`);
  expect(cut).not.toContain("**");
  expect(cut).toContain("Now word");
});
