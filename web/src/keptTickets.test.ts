import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { memory } from "./pretendStorage";
import { remembered } from "./remembered";
import type { Unfinished } from "./threadDrafts";
import { hasOtherTitle, inConflict } from "./ticketEdits";
import type { Ticket } from "./tickets";
import { createUnsaved } from "./unsaved";

const never = () => new Promise<never>(() => {});
const ticket = {
  id: "one",
  title: "Old",
  description: "Old",
  descriptionVersion: 2,
} as Ticket;

beforeEach(() => {
  vi.stubGlobal("window", { localStorage: memory(), sessionStorage: memory() });
});
afterEach(() => {
  vi.unstubAllGlobals();
});

function page(account = "bo", workspace = "shop") {
  const all = createUnsaved();
  const own = all.of(account);
  own.arrive();
  const forms = own.newTickets(workspace, never);
  const edits = own.ticketEdits(workspace, never);
  const threads = own.threadDrafts(workspace, never);
  return { all, own, forms, edits, threads };
}

function write() {
  const p = page();
  p.forms.edit("pay", "title", "New");
  p.forms.edit("pay", "description", "More");
  p.edits.type(ticket, "title", "Mine");
  p.edits.type(ticket, "description", "");
  p.threads.keep("post", {
    id: "two",
    projectId: "pay",
    title: "From thread",
    ownTitle: true,
  });
  return p;
}

function expectEmpty(p = page()) {
  expect(p.forms.drafts()).toEqual([]);
  expect(p.edits.isEmpty()).toBe(true);
  expect(p.threads.ticket("post")).toBeUndefined();
}

test("a reload keeps the ticket ID, both starting points for conflicts and the thread form", () => {
  const p = write();
  void p.forms.send("pay");
  void p.edits.save("one");
  const again = page();
  expect(again.forms.read("pay")).toEqual({
    draft: p.forms.read("pay").draft,
    busy: false,
    problems: {},
  });
  const edit = again.edits.read("one");
  expect(edit).toMatchObject({ title: "Mine", description: "", busy: false });
  const newer = { ...ticket, title: "Theirs", descriptionVersion: 3 };
  expect(hasOtherTitle(edit, newer)).toBe(true);
  expect(inConflict(edit, newer)).toBe(true);
  expect(again.threads.ticket("post")).toEqual(p.threads.ticket("post"));
  again.edits.takeTheirTitle("one");
  again.edits.keepMine(newer);
  expect(inConflict(page().edits.read("one"), newer)).toBe(false);
  again.edits.discard("one");
  again.threads.forget("post");
  again.forms.edit("pay", "title", "");
  again.forms.edit("pay", "description", "");
  expectEmpty();
});

test("another person in this tab and another workspace see no tickets", () => {
  write();
  expectEmpty(page("cy"));
  expectEmpty(page("bo", "elsewhere"));
  expect(page().forms.drafts()).toContain("New");
});

test("signing out clears all three forms", () => {
  write().all.forget("bo");
  expectEmpty();
});

test("ending the session clears stored tickets and late changes stay out", () => {
  const p = write();
  p.own.leave([]);
  remembered.forget(({ accountId }) => accountId === "bo");
  p.forms.edit("pay", "title", "Late");
  expectEmpty();
});

test("losing a workspace clears its tickets even if a late answer comes", () => {
  const p = write();
  p.own.storeOnly(new Set());
  remembered.forget(({ workspaceId }) => workspaceId === "shop");
  p.threads.keep("post", { id: "two", projectId: "pay", title: "Late" });
  expectEmpty();
});

test("closing the tab leaves no tickets in lasting storage", () => {
  write();
  expect(window.sessionStorage.length).toBeGreaterThan(0);
  expect(window.localStorage.length).toBe(0);
  window.sessionStorage.clear();
  expectEmpty();
});

test("a board column keeps its own text through a reload", () => {
  const own = createUnsaved().of("bo");
  own.arrive();
  own.newTickets("shop", never).edit("pay backlog", "title", "Later");
  const forms = createUnsaved().of("bo").newTickets("shop", never);
  expect(forms.read("pay backlog").draft.title).toBe("Later");
  expect(forms.read("pay").draft.title).toBe("");
});

test("a thread keeps changes to a suggested description and warns about missed replies", () => {
  const p = page();
  const draft: Unfinished = {
    id: "two",
    title: "Cards",
    projectId: "pay",
    drafted: {
      description: "More details",
      priority: "high",
      labelIds: ["bug"],
      from: { service: "Example", model: "One", messages: 2, sentMessages: 2 },
    },
  };
  p.threads.keep("post", draft);
  const again = page();
  expect(again.threads.ticket("post")).toEqual(draft);
  expect(again.threads.warning("post")).toContain("may have changed");
});

test("a late suggestion cannot replace a newer title after reopening the workspace", async () => {
  const { own, threads } = page();
  const old = own.threadDrafts("shop", async () => ({
    ok: true,
    draft: {
      title: "Suggestion",
      description: "",
      priority: "none",
      labelIds: [],
      service: "Example",
      model: "One",
      messages: 1,
      sentMessages: 1,
      messageIds: ["post"],
      outdated: false,
    },
  }));
  const start = { id: "two", title: "Cards", projectId: "pay" };
  const waiting = old.ask(
    { channelId: "general", messageId: "post" },
    start,
    { serviceId: "one", service: "Example", model: "One" },
    "1 message",
    [],
  );
  threads.keep("post", { ...start, title: "Mine", ownTitle: true });
  await waiting;
  expect(page().threads.ticket("post")?.title).toBe("Mine");
});

test("a new ticket keeps its choices until sign-out", () => {
  const p = write();
  const choices = {
    assigneeId: "a",
    priority: "urgent" as const,
    labelIds: ["bug"],
  };
  p.forms.choose("pay", choices);
  expect(page().forms.read("pay").draft).toMatchObject(choices);
  p.all.forget("bo");
  expect(page().forms.read("pay").draft.assigneeId).toBeUndefined();
});

test("a thread keeps its choices alongside older forms without choices", () => {
  const p = write();
  const draft: Unfinished = {
    id: "new",
    title: "Cards",
    projectId: "pay",
    assigneeId: "bo",
    priority: "urgent",
    labelIds: ["bug"],
  };
  p.threads.keep("another", draft);
  const again = page();
  expect(again.threads.ticket("another")).toEqual(draft);
  expect(again.threads.ticket("post")).toEqual(p.threads.ticket("post"));
});
