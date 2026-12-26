import { readFileSync } from "node:fs";
import { createElement as h } from "react";
import { expect, test, vi } from "vitest";
import { otherPages, workspacePages } from "../e2e/addressCases";
import { cleanAddress, createLinks } from "./links";
import { LinksContext, TextLink } from "./PlaceLink";
import { answers, draw } from "./pageRender";
import { createUnsaved } from "./unsaved";

vi.mock("react-router", async (original) => ({
  ...(await original<typeof import("react-router")>()),
  Navigate: ({ state }: { state: { from: string } }) => state.from,
}));

const base = "/w/one";
const origin = "https://example.com";
const context = {
  base,
  links: createLinks(vi.fn()),
  channels: [],
  projects: [],
  conversations: [],
};

function anchor(address: string) {
  return draw(
    h(
      LinksContext.Provider,
      { value: context },
      h(
        TextLink,
        { address, bare: true } as Parameters<typeof TextLink>[0],
        address,
      ),
    ),
  );
}

test("workspace links keep the tab, query and run without a preview", () => {
  for (const path of [
    base,
    `${base}/members`,
    `${base}/p/a/board?priority=high`,
    `${base}/p/a/t/b#run-1`,
  ]) {
    const html = anchor(origin + path);
    expect(html).toContain(`href="${path}"`);
    expect(html).not.toContain("target=");
  }
  for (const other of [
    `${origin}/w/one-more/members`,
    `https://other.example.com${base}`,
    `https://a@example.com${base}`,
    `${origin}/account/name`,
  ]) {
    expect(anchor(other)).toContain('target="_blank"');
  }
});

test("mail punctuation is outside the address", () => {
  for (const path of [
    ...workspacePages.map(([path]) => `${base}/${path}`),
    ...otherPages.map(([path]) => path).filter((path) => path !== "*"),
    base,
    `${base}/p/a/t/b#run-1`,
    `${base}/agents/a#who-may-use-it`,
    `${base}/c/a?message=b`,
    `${base}/p/a?status=done`,
  ]) {
    for (const mark of [".", ")", "]", ")."])
      expect(cleanAddress(path + mark)).toBe(path);
  }
  for (const path of [
    "/join#abc.",
    "//other.example.com.",
    `${base}/search?source=(mail)`,
    `${base}/members?more=x.`,
  ])
    expect(cleanAddress(path)).toBe(path);
});

test("the return address keeps filters and the selected section", async () => {
  const { App } = await import("./App");
  for (const path of [
    `${base}/p/a/t/b?source=mail#run-1`,
    `${base}/p/a?priority=high`,
    `${base}/agents/a?source=mail#who-may-use-it`,
    "/?source=mail",
    "/account/name?source=mail",
    "/password",
    "/account/delete",
  ]) {
    answers({ kind: "signed-out" });
    expect(draw(h(App, { unsaved: createUnsaved() }), "*", path)).toBe(path);
  }
});

// Nested Route elements add their parent's path. Count declarations too,
// so a new way of spelling a route cannot silently escape the table.
function routes(file: string, index: string) {
  const source = readFileSync(`src/${file}.tsx`, "utf8");
  const paths: string[] = [];
  const parents = new Map<number, string>();
  const tag = /^( *)<Route\s+(?:path="([^"]+)"|index\b)/gm;
  for (const [, spaces, path] of source.matchAll(tag)) {
    const depth = spaces?.length ?? 0;
    for (const level of parents.keys())
      if (level >= depth) parents.delete(level);
    const full = [...parents.values(), path ?? index].join("/");
    paths.push(full);
    parents.set(depth, path ?? index);
  }
  expect(paths).toHaveLength(source.match(/<Route\b/g)?.length ?? 0);
  return paths;
}

test("every page has a shared address case", () => {
  expect(routes("WorkspaceArea", "").sort()).toEqual(
    workspacePages.map(([path]) => path).sort(),
  );
  const app = readFileSync("src/App.tsx", "utf8");
  const pages = new Set([...routes("App", "/"), ...routes("SignedIn", "/")]);
  for (const [, path] of app.matchAll(/useMatch\("([^"]+)"\)/g))
    if (path) pages.add(path);
  expect([...pages].sort()).toEqual(
    ["/w/:workspaceId/*", ...otherPages.map(([path]) => path)].sort(),
  );
});
