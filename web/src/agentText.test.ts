import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { AgentTextView } from "./AgentText";

test("words that nobody could see are written out before a person says yes", () => {
  const hidden = "\u{e0053}\u{e0065}";
  const page = renderToStaticMarkup(
    createElement(AgentTextView, {
      text: {
        leftOut: 0,
        parts: [
          { kind: "message", text: `Looks good${hidden}` },
          {
            kind: "comment",
            text: `Rename it${hidden}`,
            file: "a\u202e.go",
            side: "new",
            line: 1,
            quote: "x\u200b",
          },
        ],
      },
    }),
  );
  expect(page).toContain("Looks good[U+E0053][U+E0065]");
  expect(page).toContain("Rename it[U+E0053][U+E0065]");
  expect(page).toContain("a[U+202E].go");
  expect(page).toContain("x[U+200B]");
});

test("signs that show nothing are visible in every part that an agent gets", () => {
  const kinds = [
    "instructions",
    "project",
    "title",
    "description",
    "linked",
    "message",
    "answer",
    "comment",
    "sent",
  ] as const;
  for (const kind of kinds)
    expect(
      renderToStaticMarkup(
        createElement(AgentTextView, {
          text: { leftOut: 0, parts: [{ kind, text: "Pay\u200b" }] },
        }),
      ),
      kind,
    ).toContain("Pay[U+200B]");
});

test("a linked ticket and the project's file say what they are", () => {
  const view = (asked?: boolean) =>
    renderToStaticMarkup(
      createElement(AgentTextView, {
        asked,
        text: {
          leftOut: 0,
          parts: [
            { kind: "project", file: "CLAUDE.md", text: "Use tabs\u200b" },
            { kind: "linked", ticket: "PAY-2", link: "parent", text: "Paying" },
            { kind: "linked", text: "", gone: "changed" },
          ],
        },
      }),
    );
  expect(view()).toContain("own rules: CLAUDE.md");
  expect(view()).toContain("Use tabs[U+200B]");
  expect(view()).toContain("Linked ticket: PAY-2, the parent of this one");
  expect(view()).toContain("not everyone here can see it any more");
  expect(view()).not.toContain("At the start");
  expect(view(true)).toContain("At the start");
});

test("instructions that the owner took out say who did it and when", () => {
  const page = renderToStaticMarkup(
    createElement(AgentTextView, {
      text: {
        leftOut: 0,
        parts: [
          {
            kind: "instructions",
            text: "",
            gone: "taken_out",
            goneBy: "Bo",
            goneAt: "2026-12-20T12:00:00Z",
          },
          { kind: "title", text: "Paying fails" },
        ],
      },
    }),
  );
  const day = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });
  expect(page).toContain(
    `Bo deleted these instructions from earlier runs on ${day.format(new Date("2026-12-20T12:00:00Z"))}.`,
  );
  expect(page).toContain("Paying fails");
});
