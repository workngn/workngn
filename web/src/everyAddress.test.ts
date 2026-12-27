import { createElement, useEffect } from "react";
import { afterEach, expect, test, vi } from "vitest";
import { useCloseWithBack, watchBack } from "./closeWithBack";
import { answers, draw, skill, workspace } from "./pageRender";
import { SkillPage } from "./SkillPage";
import type { SkillProps } from "./SkillsPage";
import { createSkillForms } from "./skillForms";

test.each([
  ["", "proofread"],
  ["/versions/:number", "proofread, version 1"],
  [
    "/versions/:number/compare/:other",
    "proofread, version 1 compared with version 2",
  ],
])("the tab names the skill at /skills/s%s", (suffix, title) => {
  const api = {} as SkillProps["api"];
  const props = {
    base: "/w",
    workspace,
    api,
    forms: createSkillForms(api, () => {}),
  } as SkillProps;
  answers({ ok: true, skills: [skill] });
  const html = draw(
    createElement(SkillPage, props),
    `/skills/:skillId${suffix}`,
    `/skills/s${suffix.replace(":number", "1").replace(":other", "2")}`,
  );
  expect(html).toContain(`<title>${title} – Studio – Workngn</title>`);
});

// Run just the effects of a window opening and closing, without a browser.
const cleanups = new Set<() => void>();
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return { ...react, useEffect: vi.fn(react.useEffect) };
});

afterEach(() => {
  for (const cleanup of cleanups) cleanup();
  cleanups.clear();
  vi.useRealTimers();
});

function visit(step?: object) {
  vi.useFakeTimers();
  const events = new EventTarget();
  const entries: object[] = [{ key: "channel" }, { key: "inbox" }];
  let index = 1;
  if (step) index = entries.push({ key: "inbox", ...step }) - 1;
  function move(by: number) {
    if (!entries[index + by]) return;
    index += by;
    events.dispatchEvent(new Event("popstate"));
  }
  const history = {
    get state() {
      return entries[index];
    },
    pushState(state: object) {
      entries.splice(++index, Infinity, state);
    },
    replaceState(state: object) {
      entries[index] = state;
    },
    back: () => move(-1),
    forward: () => move(1),
  };
  vi.stubGlobal("window", Object.assign(events, { history }));
  watchBack();
  return history;
}

function Layer({ close }: { close: () => void }) {
  useCloseWithBack(true, close);
  return null;
}

function layer() {
  const closed = vi.fn();
  vi.mocked(useEffect).mockImplementation((effect) => {
    const cleanup = effect();
    if (cleanup) cleanups.add(cleanup);
  });
  draw(createElement(Layer, { close: closed }));
  vi.mocked(useEffect).mockReset();
  return closed;
}

test("Back closes Jump to before the phone menu, then leaves Inbox", () => {
  const history = visit();
  const menu = layer();
  const jump = layer();
  history.back();
  expect(jump).toHaveBeenCalledOnce();
  expect(menu).not.toHaveBeenCalled();
  expect(history.state).toMatchObject({ key: "inbox", overPage: true });
  history.back();
  expect(menu).toHaveBeenCalledOnce();
  expect(jump).toHaveBeenCalledOnce();
  expect(history.state).toEqual({ key: "inbox" });
  history.back();
  expect(history.state).toEqual({ key: "channel" });
});

test.each(["overPage", "largePicture"])(
  "Forward to a closed %s leaves no empty step",
  (flag) => {
    const history = visit();
    history.pushState({ ...history.state, [flag]: true });
    history.back();
    history.forward();
    expect(history.state).toEqual({ key: "inbox" });
    history.back();
    expect(history.state).toEqual({ key: "channel" });
  },
);

test("reloading with a menu open returns to the page below it", () => {
  const history = visit({ overPage: true });
  expect(history.state).toEqual({ key: "inbox" });
  history.back();
  expect(history.state).toEqual({ key: "channel" });
});

test("choosing a page takes the menu's step", () => {
  const history = visit();
  layer();
  history.pushState({ key: "members" });
  for (const cleanup of cleanups) cleanup();
  cleanups.clear();
  vi.runAllTimers();
  expect(history.state).toEqual({ key: "members" });
  history.back();
  expect(history.state).toEqual({ key: "inbox" });
  history.back();
  expect(history.state).toEqual({ key: "channel" });
});

test("a saved skill editor names the skill in the tab", async () => {
  const { EditSkill } = await import("./SkillForm");
  const api = {} as SkillProps["api"];
  const props = {
    base: "/w",
    workspace,
    api,
    forms: createSkillForms(api, () => {}),
  } as SkillProps;
  answers({ ok: true, skills: [skill] });
  const html = draw(
    createElement(EditSkill, props),
    "/skills/:skillId/edit",
    "/skills/s/edit",
  );
  expect(html).toContain("<title>Edit proofread – Studio – Workngn</title>");
});
