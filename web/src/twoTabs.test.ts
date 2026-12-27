import { afterEach, expect, test, vi } from "vitest";
import { memory } from "./pretendStorage";
import { createRemembered, remembered } from "./remembered";
import { singleKeys } from "./shortcuts";
import { currentTheme, readTheme, saveTheme, watchTheme } from "./theme";
import { createUnsaved } from "./unsaved";

const owner = { accountId: "one", workspaceId: "team" };
function tab() {
  const page = Object.assign(new EventTarget(), {
    localStorage: memory(),
    sessionStorage: memory(),
  });
  vi.stubGlobal("window", page);
  return page;
}
afterEach(() => {
  vi.unstubAllGlobals();
});

test("colors reach the other tab with its menu closed", () => {
  const page = tab();
  const changed = vi.fn();
  const stop = watchTheme(changed);
  page.localStorage.setItem("theme", "dark");
  page.dispatchEvent(Object.assign(new Event("storage"), { key: "theme" }));
  expect(changed).toHaveBeenLastCalledWith("dark");
  stop();
});

test("a full store keeps the open tab's colors separate from the saved choice", () => {
  const page = tab();
  saveTheme("dark");
  const put = page.localStorage.setItem;
  page.localStorage.setItem = () => {
    throw new Error("full");
  };
  saveTheme("light");
  expect(currentTheme()).toBe("light");
  expect(readTheme()).toBe("dark");
  page.localStorage.setItem = put;
  saveTheme("system");
  expect(currentTheme()).toBe("system");
});

test("plain keys turn off even if storage is readable but full", () => {
  const page = tab();
  page.localStorage.setItem("single-key-shortcuts", "on");
  page.localStorage.setItem = () => {
    throw new Error("full");
  };
  singleKeys.turn(false);
  expect(singleKeys.on()).toBe(false);
});

test("signing out elsewhere clears board choices and blocks late changes", () => {
  const page = tab();
  const all = createRemembered();
  const stop = all.watch(owner.accountId);
  all.saveList("boards", owner, ["project"]);
  expect(all.list("boards", owner)).toEqual(["project"]);
  page.dispatchEvent(
    Object.assign(new Event("storage"), {
      key: "workngn-sign-out",
      newValue: owner.accountId,
    }),
  );
  expect(all.list("boards", owner)).toEqual([]);
  all.saveList("boards", owner, ["another"]);
  expect(all.list("boards", owner)).toEqual([]);
  stop?.();
});

test("a full tab warns once", () => {
  const page = tab();
  const all = createRemembered();
  const warn = vi.fn();
  all.onFailure(warn);
  all.saveUnsent(owner, "first");
  page.sessionStorage.setItem = () => {
    throw new Error("full");
  };
  all.saveUnsent(owner, "second");
  all.saveUnsent(owner, "third");
  expect(warn).toHaveBeenCalledOnce();
});

test("signing out elsewhere stops late saves even without live updates", () => {
  const page = tab();
  const person = createUnsaved().of(owner.accountId);
  person.arrive();
  const signedOut = vi.fn();
  remembered.watch(owner.accountId, signedOut);
  const answers = person.runTexts("team", "run", "answers");
  answers.set("question", "first");
  expect(page.sessionStorage.length).toBe(1);
  page.dispatchEvent(
    Object.assign(new Event("storage"), {
      key: "workngn-sign-out",
      newValue: owner.accountId,
    }),
  );
  expect(signedOut).toHaveBeenCalledOnce();
  answers.set("question", "later");
  remembered.saveList("places", owner, ["general"]);
  remembered.savePage(owner, "search");
  expect(page.sessionStorage.length).toBe(0);
  expect(page.localStorage.length).toBe(0);
  person.leave([]);
  person.arrive();
  expect(answers.get("question")).toBe("later");
  expect(page.sessionStorage.length).toBe(1);
  person.leave([]);
});

test("blocked storage warns once", () => {
  const blocked = () => {
    throw new Error("blocked");
  };
  const all = createRemembered(blocked, blocked);
  const warning = vi.fn();
  all.onFailure(warning);
  all.savePage(owner, "filters");
  all.saveUnsent(owner, "answer", "runs");
  expect(warning).toHaveBeenCalledOnce();
});

test("each tab reloads its own reply, ticket, filter and answer", () => {
  const shared = memory();
  const first = tab();
  const second = tab();
  const place = { channelId: "general", threadId: "one" };
  const never = () => new Promise<never>(() => {});
  function open(page: typeof first) {
    page.localStorage = shared;
    vi.stubGlobal("window", page);
    const person = createUnsaved().of(owner.accountId);
    person.arrive();
    return {
      person,
      outbox: person.outbox("team", never),
      forms: person.newTickets("team", never),
      answers: person.runTexts("team", "run", "answers"),
    };
  }
  const tabs = [
    [first, "First"],
    [second, "Second"],
  ] as const;
  for (const [page, text] of tabs) {
    const { person, outbox, forms, answers } = open(page);
    outbox.keepDraft(place, { text, alsoInChannel: false });
    forms.edit("project", "title", text);
    answers.set("question", text);
    remembered.savePage(owner, text, "filter");
    person.leave([]);
  }
  for (const [page, text] of tabs) {
    const { person, outbox, forms, answers } = open(page);
    expect(outbox.draft(place)?.text).toBe(text);
    expect(forms.read("project").draft.title).toBe(text);
    expect(answers.get("question")).toBe(text);
    expect(remembered.page(owner, "filter")).toBe(text);
    person.leave([]);
  }
  expect(shared.length).toBe(0);
});
