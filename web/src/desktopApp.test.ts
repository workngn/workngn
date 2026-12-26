import { afterEach, expect, test, vi } from "vitest";
import {
  appLinks,
  canConnectHere,
  canSwitchServer,
  codeFromApp,
  createIcon,
  insideApp,
  showInApp,
} from "./desktopApp";

afterEach(() => vi.unstubAllGlobals());

/** Pretends that the page is inside the desktop app, which answers like this. */
function inApp(invoke: (request: string) => unknown) {
  vi.stubGlobal("window", {
    __TAURI_INTERNALS__: { invoke: async (request: string) => invoke(request) },
  });
}
const fails = (reason: unknown) => () => {
  throw reason;
};

test("in a browser there is no app", async () => {
  vi.stubGlobal("window", {});
  expect(insideApp()).toBe(false);
  expect(await canConnectHere()).toBe(false);
});

test("only an app with a list of servers offers to switch", async () => {
  vi.stubGlobal("window", {});
  expect(await canSwitchServer()).toBe(false);
  inApp(() => ({ canSwitch: true }));
  expect(await canSwitchServer()).toBe(true);
  inApp(() => ({ version: "1" }));
  expect(await canSwitchServer()).toBe(false);
  inApp(fails("not allowed"));
  expect(await canSwitchServer()).toBe(false);
});

test("the app says whether it can connect this computer", async () => {
  const about = { version: "1", connected: false, canConnect: true };
  inApp((request) => request === "about" && about);
  expect(insideApp()).toBe(true);
  expect(await canConnectHere()).toBe(true);
  for (const other of [
    { ...about, connected: true },
    { ...about, canConnect: false },
    { version: "1" },
    null,
  ]) {
    inApp(() => other);
    expect(await canConnectHere(), JSON.stringify(other)).toBe(false);
  }
  inApp(fails("unknown request")); // an older app
  expect(await canConnectHere()).toBe(false);
});

test("the app says how its links begin, unless it's an older one", async () => {
  inApp((request) => request === "about" && { links: "workngn-beta" });
  expect(await appLinks()).toBe("workngn-beta");
  for (const other of [{ links: "javascript" }, { version: "1" }, null]) {
    inApp(() => other);
    expect(await appLinks()).toBeUndefined();
  }
  inApp(fails("unknown request"));
  expect(await appLinks()).toBeUndefined();
});

test("a code from the app, or its reason", async () => {
  inApp((request) => request === "connect" && { code: "A", secondsLeft: 9 });
  expect(await codeFromApp()).toEqual({ ok: true, code: "A" });
  inApp(fails("Too many tries. Wait a few minutes."));
  const often = { ok: false, message: "Too many tries. Wait a few minutes." };
  expect(await codeFromApp()).toEqual(often);
  for (const strange of [fails(new Error("x")), () => ({ code: 7 })]) {
    inApp(strange);
    const message = "The app can't connect this computer now. Try again.";
    expect(await codeFromApp()).toEqual({ ok: false, message });
  }
});

/** An app that answers each number only when the test says so. */
function slowIcon() {
  const asked: number[] = [];
  const answers: ((fails?: true) => void)[] = [];
  const icon = createIcon((count) => {
    asked.push(count);
    return new Promise((done, fail) => {
      answers.push((fails) => (fails ? fail("no") : done(null)));
    });
  });
  const answer = async (fails?: true) => {
    answers.shift()?.(fails);
    await new Promise((done) => setTimeout(done));
  };
  return { icon, asked, answer };
}

test("the icon's number goes to the app one after the other, and only the newest", async () => {
  const { icon, asked, answer } = slowIcon();
  icon.show(1);
  icon.show(2);
  icon.show(3);
  expect(asked).toEqual([1]);
  await answer();
  expect(asked).toEqual([1, 3]);
  await answer();
  icon.show(3);
  expect(asked).toEqual([1, 3]); // the app has it already
});

test("clearing sends 0, waits for the answer, and then sends the number again", async () => {
  const { icon, asked, answer } = slowIcon();
  icon.show(4);
  await answer();
  icon.clear();
  expect(asked).toEqual([4, 0]);
  icon.show(2);
  expect(asked).toEqual([4, 0]);
  await answer(true); // an app that can't
  expect(asked).toEqual([4, 0, 2]);
  await answer();

  // Clearing isn't lost while another number is on its way.
  icon.show(5);
  icon.clear();
  await answer();
  expect(asked).toEqual([4, 0, 2, 5, 0]);
  await answer();
  expect(asked).toEqual([4, 0, 2, 5, 0, 5]);
});

test("the app gets only what a notification needs, and may refuse it", async () => {
  const asked: unknown[] = [];
  vi.stubGlobal("window", {
    __TAURI_INTERNALS__: {
      invoke: async (...request: unknown[]) => {
        asked.push(request);
        throw "Notifications are turned off for this app.";
      },
    },
  });
  await showInApp({ id: "7", title: "Ana", text: "Hi", page: "/w/1/inbox" });
  expect(asked).toEqual([
    ["notify", { title: "Ana", text: "Hi", page: "/w/1/inbox" }],
  ]);
});
