import { afterEach, expect, test, vi } from "vitest";
import { readView, saveView } from "./changes";
import { openLeftOutboxes } from "./openOutbox";
import { memory } from "./pretendStorage";
import { remembered } from "./remembered";
import { singleKeys } from "./shortcuts";
import { readTheme, saveTheme } from "./theme";
import { createUnsaved } from "./unsaved";
import type { Workspace } from "./workspaces";

const owner = { accountId: "bo", workspaceId: "shop" };
const place = { channelId: "general" };
const draft = { place, text: "Morning", alsoInChannel: false };
const never = () => new Promise<never>(() => {});
afterEach(() => {
  vi.unstubAllGlobals();
});

function browser() {
  const localStorage = memory();
  const sessionStorage = memory();
  const here = {
    localStorage,
    sessionStorage,
    location: { origin: "https://example.com" },
  };
  vi.stubGlobal("window", here);
  return here;
}

for (const mode of ["refused", "noon", "full", "emptied"]) {
  test(`a day with storage ${mode}`, async () => {
    const here = browser();
    const stores = [here.localStorage, here.sessionStorage];
    function refuse() {
      for (const key of ["localStorage", "sessionStorage"])
        Object.defineProperty(here, key, {
          get() {
            throw new DOMException("Blocked", "SecurityError");
          },
        });
    }
    if (mode === "refused") refuse();
    const own = createUnsaved().of("bo");
    own.arrive();
    const send = vi.fn(never);
    const box = own.outbox("shop", send);
    box.keepDraft(place, draft);
    expect(own.canReload()).toBe(mode !== "refused");
    const forms = own.newTickets("shop", never);
    forms.edit("pay", "title", "Morning");
    const answers = own.runTexts("shop", "1", "answers");
    answers.set("question", "Morning");
    saveTheme("dark");
    saveView("beside");
    singleKeys.turn(false);
    expect(singleKeys.on()).toBe(false);
    if (mode === "noon") refuse();
    let full = mode === "full";
    for (const store of stores) {
      const put = store.setItem;
      store.setItem = (key, value) => {
        if (full) throw new DOMException("Full", "QuotaExceededError");
        put(key, value);
      };
    }

    box.keepDraft(place, { ...draft, text: "Evening" });
    expect(singleKeys.on()).toBe(false);
    forms.edit("pay", "title", "Evening");
    answers.set("question", "Evening");
    saveTheme("light");
    saveView("inline");
    const page = remembered.savePage(owner, { row: 2 });
    own.newTickets("other", never).read("elsewhere");
    openLeftOutboxes(own, [{ id: "shop" } as Workspace], "bo", vi.fn());
    await Promise.resolve();
    expect(send).not.toHaveBeenCalled();
    expect(own.outbox("shop", send).draft(place)?.text).toBe("Evening");
    expect(own.newTickets("shop", never).read("pay").draft.title).toBe(
      "Evening",
    );
    expect(own.runTexts("shop", "1", "answers").get("question")).toBe(
      "Evening",
    );
    expect(remembered.page(owner, page)).toEqual({ row: 2 });
    expect(own.canReload()).toBe(false);
    if (mode === "emptied") for (const store of stores) store.clear();
    const back = createUnsaved().of("bo");
    const previous = mode === "full" ? "Morning" : "";
    expect(back.outbox("shop", send).draft(place)?.text ?? "").toBe(previous);
    expect(back.newTickets("shop", never).read("pay").draft.title).toBe(
      previous,
    );
    expect(back.runTexts("shop", "1", "answers").get("question") ?? "").toBe(
      previous,
    );
    expect(readTheme()).toBe(mode === "full" ? "dark" : "system");
    expect(readView()).toBe(mode === "full" ? "beside" : "inline");
    if (mode === "full") {
      full = false;
      own.arrive();
      const again = createUnsaved().of("bo");
      expect(again.outbox("shop", send).draft(place)?.text).toBe("Evening");
      expect(again.newTickets("shop", never).read("pay").draft.title).toBe(
        "Evening",
      );
      expect(again.runTexts("shop", "1", "answers").get("question")).toBe(
        "Evening",
      );
    }
  });
}
