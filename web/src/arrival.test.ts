import { expect, test } from "vitest";
import { afterNaming, firstPage, justSignedIn, startPage } from "./arrival";
import type { Workspace } from "./workspaces";

const acme: Workspace = { id: "a", name: "Acme", role: "owner", files: true };
const other: Workspace = {
  id: "b",
  name: "Other",
  role: "member",
  files: true,
};
const opened = { pathname: "/", key: "default", state: null };
const clicked = { pathname: "/", key: "x1", state: null };

test("someone with one workspace starts in it", () => {
  expect(startPage(opened, [acme])).toBe("/w/a");
  expect(startPage({ ...clicked, state: justSignedIn }, [acme])).toBe("/w/a");
  expect(startPage({ ...clicked, pathname: "/sign-in" }, [acme])).toBe("/w/a");
});

test("someone with no workspace or several starts at Home", () => {
  expect(startPage(opened, [])).toBeUndefined();
  expect(startPage(opened, [acme, other])).toBeUndefined();
});

test("Home opens for someone who chose it, and every other address wins", () => {
  expect(startPage(clicked, [acme])).toBeUndefined();
  for (const pathname of ["/join", "/w/b", "/w/a/p/1", "/nowhere"])
    expect(startPage({ ...opened, pathname }, [acme])).toBeUndefined();
});

test("a new workspace opens with its example, and any other with its channels", () => {
  expect(firstPage({ ...acme, example: "open" })).toBe("/w/a/example");
  expect(firstPage({ ...acme, example: "accepted" })).toBe("/w/a");
  expect(firstPage(other)).toBe("/w/b"); // someone who joins has none
});

test("after naming a workspace comes the invite link, unless only this computer could open it", () => {
  const made: Workspace = { ...acme, example: "open" };
  expect(afterNaming(made, "chat.example.com")).toBe("/w/a/invite");
  expect(afterNaming(made, "127.0.0.1")).toBe("/w/a/example");
});
