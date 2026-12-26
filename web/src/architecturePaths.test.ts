import { existsSync, readdirSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";

const page = readFileSync("../docs/architecture.md", "utf8");

test("architecture links and source paths exist", () => {
  const paths = new Set<string>();
  for (const [, path] of page.matchAll(/\]\((?!https?:)([^)#]+).*?\)/g))
    paths.add(`../docs/${path}`);
  for (const [, path] of page.matchAll(
    /`((?:\.github|api|cmd|deploy|desktop|docs|internal|scripts|web)\/[\w./-]*)`/g,
  ))
    if (path !== "web/dist") paths.add(`../${path}`); // Created by the build.
  expect([...paths].filter((path) => !existsSync(path))).toEqual([]);
});

test("Where do I put lists every internal folder", () => {
  const guide = page.split("## Where do I put...?")[1]?.split("\n##")[0];
  const folders = new Set<string>();
  for (const file of readdirSync("../internal", {
    recursive: true,
    encoding: "utf8",
  })) {
    const end = file.lastIndexOf("/");
    if (end > 0) folders.add(`internal/${file.slice(0, end)}/`);
  }
  expect(
    [...folders].filter((path) => !guide?.includes(`\`${path}\``)),
  ).toEqual([]);
});
