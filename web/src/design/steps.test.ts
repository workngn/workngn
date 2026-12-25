import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import { Step, Steps } from "./index";

const html = draw(
  make(
    Steps,
    null,
    make(Step, { name: "Connect a computer", state: "done" }, "secret one"),
    make(Step, { name: "Install Git", state: "next" }, "Type this."),
    make(Step, { name: "Approve a folder", state: "later" }, "secret two"),
  ),
);

test("the steps are a numbered list in their order", () => {
  expect(html).toMatch(/^<ol class="w-steps">/);
  expect(html.match(/data-number="(\d)"/g)).toEqual([
    'data-number="1"',
    'data-number="2"',
    'data-number="3"',
  ]);
});

test("only the next step says what to do, and it is the current one", () => {
  expect(html).toContain("Type this.");
  expect(html).not.toContain("secret");
  expect(html.match(/aria-current="step"/g)).toHaveLength(1);
});

test("each step says its state in words, not only by its look", () => {
  const words = html
    .replace(/<svg.*?<\/svg>|<[^>]*>/g, " ")
    .replace(/\s+/g, " ");
  expect(words).toContain("Done: Connect a computer");
  expect(words).toContain("Next: Install Git");
  expect(words).toContain("Later: Approve a folder");
});
