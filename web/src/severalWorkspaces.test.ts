import { expect, test, vi } from "vitest";
import { namedPlace } from "./menuFacts";
import { memory } from "./pretendStorage";
import { createRemembered } from "./remembered";
import { manyNotice, workspaceNotice } from "./teller";
import { createUnsaved } from "./unsaved";

test("the phone and tab distinguish channels with the same name", () => {
  expect(namedPlace("#general", "Acme")).toBe("#general – Acme");
  expect(namedPlace("#general", "Club")).toBe("#general – Club");
  expect(namedPlace("#general")).toBe("#general");
});

test("notices name their source and two workspace summaries can coexist", () => {
  const one = {
    id: "1",
    title: "Bo mentioned you",
    text: "Hi",
    page: "/w/a/c/2",
  };
  expect(workspaceNotice(one, "Acme", false)).toEqual({
    ...one,
    title: "Bo mentioned you – Acme",
  });
  expect(workspaceNotice(one, "Acme", true)).toEqual({
    ...one,
    title: "New message in Workngn",
    text: "",
  });
  const acme = workspaceNotice(manyNotice(4, "/w/a"), "Acme", false);
  const club = workspaceNotice(manyNotice(4, "/w/b"), "Club", false);
  expect(acme.title).toBe("4 new things in your inbox – Acme");
  expect(acme.id).not.toBe(club.id);
  expect(workspaceNotice(manyNotice(4, "/w/a"), "Acme", true).title).toBe(
    "4 new things in your inbox",
  );
});

test("a switch resumes this tab's place and filters only in their own workspace", () => {
  const tab = memory();
  const before = createRemembered(memory, () => tab);
  const a = { accountId: "bo", workspaceId: "a" };
  const b = { ...a, workspaceId: "b" };
  const board = "/w/a/p/42/board?priority=high";
  before.savePlace(a, board);
  before.savePlace(a, "/w/a/example");
  before.savePlace(b, "/w/b/c/2");
  const after = createRemembered(memory, () => tab);
  expect(after.lastPlace(a)?.to).toBe(board);
  expect(after.lastPlace(b)?.to).toBe("/w/b/c/2");
  expect(after.lastPlace({ ...a, accountId: "ana" })).toBeUndefined();
  after.savePlace(a, "/w/a/search", { search: "123" });
  expect(after.lastPlace(a)?.state.search).toBe("123");
  after.savePage(a, { path: "/w/b/c/2" }, "last");
  expect(after.lastPlace(a)).toBeUndefined();
  after.savePage(a, { path: "/w/a/../b/c/2" }, "last");
  expect(after.lastPlace(a)).toBeUndefined();
  after.forget(({ workspaceId }) => workspaceId === "b");
  expect(after.lastPlace(b)).toBeUndefined();
});

test("losing a workspace stops its uploads and a new invitation starts with a clean outbox", () => {
  const bo = createUnsaved().of("bo");
  bo.arrive();
  const never = () => new Promise<never>(() => {});
  const stop = vi.fn();
  const remove = vi.fn();
  const send = vi.fn(never);
  const old = bo.outbox("a", send, {
    upload: () => ({ answer: never(), stop }),
    remove,
    isThere: never,
  });
  const other = bo.outbox("b", never);
  const place = { channelId: "general" };
  old.keepDraft(place, { text: "first", alsoInChannel: false });
  other.keepDraft(place, { text: "second", alsoInChannel: false });
  old.uploads?.add(place, [new File(["a"], "a.txt")]);
  const agents = { create: never, change: never };
  const skills = { create: never, edit: never };
  const oldAgents = bo.agentForms("a", agents);
  const oldSkills = bo.skillForms("a", skills);
  bo.projectChanges("a").edit("web", { name: "Website" });
  bo.projectChanges("b").edit("app", { name: "Phone app" });
  bo.storeOnly(new Set(["b"]));
  bo.storeOnly(new Set(["a", "b"]));
  expect(bo.outbox("a", never).draft(place)).toBeUndefined();
  expect(bo.outbox("b", never).draft(place)?.text).toBe("second");
  expect(bo.agentForms("a", agents)).not.toBe(oldAgents);
  expect(bo.skillForms("a", skills)).not.toBe(oldSkills);
  expect(bo.projectChanges("a").isEmpty()).toBe(true);
  expect(bo.projectChanges("b").isEmpty()).toBe(false);
  expect(stop).toHaveBeenCalled();
  expect(remove).not.toHaveBeenCalled();
  expect(old.uploads?.waiting(place)).toEqual([]);
  old.add(place, "late");
  expect(send).not.toHaveBeenCalled();
});

test("the workspace name is part of the document title", async () => {
  const { createElement } = await import("react");
  const { renderToStaticMarkup } = await import("react-dom/server");
  const { WorkspaceName, WorkspaceTitle } = await import("./WorkspaceTitle");
  const title = createElement(WorkspaceTitle, { children: "#general" });
  expect(
    renderToStaticMarkup(
      createElement(WorkspaceName, { value: "Acme" }, title),
    ),
  ).toBe("<title>#general – Acme – Workngn</title>");
  expect(renderToStaticMarkup(title)).toBe("<title>#general – Workngn</title>");
});
