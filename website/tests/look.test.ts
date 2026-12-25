import { readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "vitest";
import { designStyles, drawing, logoFile } from "../src/design.ts";
import { makeSite, readContent } from "../src/makeSite.ts";

const own = readFileSync(
  join(import.meta.dirname, "../public/style.css"),
  "utf8",
);
const names = (text: string, pattern: RegExp) =>
  [...new Set([...text.matchAll(pattern)].map((one) => one[1]))].sort();

test("style.css has no colors, fonts or corners of its own", () => {
  const loose = own
    .split(";")
    .filter(
      (line) =>
        /#[0-9a-f]{3,8}\b|rgba?\(|light-dark/.test(line) ||
        (/^\s*font(-weight|-family)?:/m.test(line) && !line.includes("var(")) ||
        (/^\s*border-radius:/m.test(line) && !/var\(|50%/.test(line)),
    );
  expect(loose).toEqual([]);
});

test("every name that style.css uses exists, and its own names are all used", () => {
  const used = names(own, /var\((--[a-z0-9-]+)\)/g);
  const shared = names(designStyles(), /^\s*(--w-[a-z0-9-]+):/gm);
  const site = names(own, /^\s*(--[a-z0-9-]+):/gm);
  expect(site.filter((name) => !name?.startsWith("--site-"))).toEqual([]);
  expect(used.filter((name) => name?.startsWith("--w-"))).toSatisfy(
    (all: string[]) => all.every((name) => shared.includes(name)),
  );
  expect(used.filter((name) => name?.startsWith("--site-"))).toEqual(site);
});

test("amber only shows a question that needs someone, with the words", () => {
  const files = makeSite(readContent());
  expect(own).not.toContain("needs-you");
  for (const [name, body] of files) {
    if (!name.endsWith(".html")) continue;
    const amber = String(body).match(/class="[^"]*needs[^"]*"[^>]*>/g) ?? [];
    const said = String(body).match(/w-label-needs-you">.*?Needs you</g) ?? [];
    // Only the drawing of an agent's question on the home page: its card and its label.
    expect(amber.length, name).toBe(name === "index.html" ? 3 : 0);
    expect(said.length, name).toBe(name === "index.html" ? 1 : 0);
  }
});

test("the site sends the shared fonts with their licenses", () => {
  const files = makeSite(readContent());
  expect([...files.keys()].filter((name) => name.startsWith("fonts/"))).toEqual(
    [
      "fonts/Inter-LICENSE.txt",
      "fonts/InterVariable.woff2",
      "fonts/SourceCodePro-LICENSE.txt",
      "fonts/SourceCodeVF-Upright.ttf.woff2",
    ],
  );
  expect(String(files.get("style.css"))).not.toContain("./fonts/");
});

test("the icon is the shared logo, with real colors", () => {
  expect(drawing("logo").text).toContain("var(--w-brand");
  expect(logoFile()).toContain('fill="#ff6b4a"');
  expect(logoFile()).not.toContain("var(");
});
