import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

// The desktop app's own window has all its pages in one file. With an ID twice, a button would do what another one
// should, or nothing.
const read = (file: string) =>
  readFileSync(new URL(`../../desktop/pages/${file}`, import.meta.url), "utf8");
const ids = [...read("index.html").matchAll(/\sid="([^"]*)"/g)].map(
  ([, id]) => id,
);

test("no ID stands twice in the desktop app's pages", () => {
  expect(ids.length).toBeGreaterThan(100);
  expect(ids.filter((id, i) => ids.indexOf(id) !== i)).toEqual([]);
});

test("the desktop app's script finds what it names", () => {
  const named = [...read("own.js").matchAll(/\bone\("([^"]+)"\)/g)];
  expect(named.map(([, id]) => id).filter((id) => !ids.includes(id))).toEqual(
    [],
  );
});
