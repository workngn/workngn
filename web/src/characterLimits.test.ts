import { createElement as h } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test } from "vitest";
import { limitInput } from "./excess";
import { Welcome } from "./InvitePeople";
import { SearchField } from "./SearchPage";

test("an invitation leaves room for 200 emoji", () => {
  expect(
    renderToStaticMarkup(h(Welcome, { hint: "", readOnly: false })),
  ).not.toMatch(/maxlength="200"/i);
});

test("a search leaves room for 200 emoji", () => {
  const field = renderToStaticMarkup(
    h(
      MemoryRouter,
      {},
      h(SearchField, {
        base: "/w/team",
        workspaceId: "team",
        accountId: "one",
      }),
    ),
  );
  expect(field).not.toMatch(/maxlength="200"/i);
});

test("pasting into the middle keeps the end of the sentence", () => {
  const input = {
    value: `🙂${"b".repeat(200)}end`,
    selectionEnd: 202,
    setRangeText(text: string, start = 202, end = 202) {
      this.value = this.value.slice(0, start) + text + this.value.slice(end);
    },
  };
  limitInput(input, 200);
  expect(input.value).toBe(`🙂${"b".repeat(196)}end`);
});
