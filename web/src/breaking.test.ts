import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { afterBreak, afterTry, describeBreak, whole } from "./breaking";
import { Broken } from "./SafetyNet";

test("a part that breaks again at once can't be tried forever", () => {
  expect(afterBreak(whole, 1000)).toMatchObject({ broken: true, again: false });
  const tried = afterTry(2000);
  expect(tried.broken).toBe(false);
  expect(afterBreak(tried, 2500)).toMatchObject({ broken: true, again: true });
  // It worked for a while, so this is something new.
  expect(afterBreak(tried, 60_000)).toMatchObject({ again: false });
});

const show = (props: Partial<Parameters<typeof Broken>[0]>) =>
  renderToStaticMarkup(
    createElement(Broken, {
      size: "part",
      onlyReload: false,
      unsent: false,
      onTry: () => {},
      ...props,
    }),
  );

test("a broken part says what people can do", () => {
  expect(show({})).toContain("Try again</button>");
  expect(show({})).not.toContain("Reload");
  expect(show({})).not.toContain("sent");
  expect(show({ unsent: true })).toContain("is kept");
  expect(show({ size: "line" })).toContain("Try again</button>");
});

test("before a reload, it says that unsent text will be lost", () => {
  for (const size of ["line", "part", "page"] as const) {
    const calm = show({ size, onlyReload: true });
    expect(calm).toContain("Reload</button>");
    expect(calm).not.toContain("Try again</button>");
    expect(calm).not.toContain("sent");
    expect(show({ size, onlyReload: true, unsent: true })).toContain(
      "Reloading loses",
    );
  }
});

test("the console gets the place, but never what people wrote", () => {
  const error = new SyntaxError(
    "Unexpected token in my secret\nat hidden-place:1:2",
  );
  error.stack = `${error.name}: ${error.message}\n    at draw (breaking.test.ts:1:2)`;
  const text = describeBreak(
    error,
    "a message",
    "\n    at MessageRow (x.js:1:2)",
  );
  expect(text).toContain("Something broke in a message: SyntaxError");
  expect(text).toContain("at draw (breaking.test.ts:1:2)");
  expect(text).toContain("at MessageRow");
  expect(text).not.toMatch(/my secret|hidden-place/);
  // Safari and Firefox have no message in the stack.
  const safari = new Error("my secret");
  safari.stack = "draw@http://x/main.js:1:2\nrun@http://x/main.js:3:4";
  expect(describeBreak(safari)).toContain("draw@http://x/main.js:1:2");
  expect(describeBreak("my secret")).toBe(
    "Something broke in the page: unknown error",
  );
});
