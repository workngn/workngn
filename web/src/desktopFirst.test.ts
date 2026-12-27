import { deepStrictEqual as equal } from "node:assert";
import { test } from "vitest";
import { pretendDesktop } from "./pretendDesktop";

const places = { page: "places", here: "yes", address: "" };
const choose = { ...places, page: "choose", back: true };
const local = (step: string, extra = {}) => ({
  page: "local",
  local: { step, ...extra },
});
const updates = (state: string, extra = {}) => ({
  page: "updates",
  updates: { state, now: "1", working: false, ...extra },
});
const quit = (...work: string[]) => ({ page: "quit", computer: { work } });
const address = "https://chat.example.com";

function setup() {
  const app = pretendDesktop();
  const { parts, press, calls } = app;
  const initial = calls.shift();
  equal(initial?.request, "own_view");
  function page(id: string, title: string, buttons: string[]) {
    const visible = parts.filter((p) => p.visible);
    const pages = visible.filter((p) => ["form", "section"].includes(p.tag));
    equal(
      pages.map((p) => p.id),
      [id],
    );
    const heading = visible.find((p) => p.tag === "h1");
    equal(heading?.textContent, title);
    // Where people type something, they can do so at once.
    const field = { name: "n-name", choose: "address" }[id];
    const first = field ? app.one(field) : heading;
    equal(app.active() === first, true, "the keyboard is in the right place");
    const controls = visible.filter((p) => p.tag === "button");
    equal(
      controls.map((p) => p.textContent),
      buttons,
    );
  }
  async function twice(id: string, request: string, content?: unknown) {
    press(id);
    press(id);
    equal(
      calls.map((c) => [c.request, c.content]),
      [[request, content]],
    );
    calls.shift()?.answer();
    await Promise.resolve();
  }
  return { ...app, initial, page, twice };
}

test("a late first answer cannot replace a newer page", async () => {
  const { initial, show, page } = setup();
  show(places);
  initial?.answer(choose);
  await Promise.resolve();
  page("places", where, ["Use it on this computer", team]);
});

test("one choice while the app is answering", async () => {
  const { initial, twice } = setup();
  initial?.answer(places);
  await Promise.resolve();
  await twice("p-here", "own_place", { here: true });
});

test("an old address error cannot appear on a new attempt", async () => {
  const { show, press, calls, one } = setup();
  show(choose);
  press("Continue");
  show(places);
  show({ ...choose, address });
  press("Continue");
  equal(calls.length, 2);
  calls[1]?.fail("New problem");
  await Promise.resolve();
  calls[0]?.fail("Old problem");
  await Promise.resolve();
  equal(one("problem").textContent, "New problem");
});

test("Look now cannot start another check during a search", () => {
  const { show, press, calls } = setup();
  show(updates("looking"));
  press("v-look");
  equal(calls.length, 0);
});

test("progress pages give the keyboard to the heading", () => {
  const { show, page } = setup();
  show(local("starting"));
  page("starting", "Opening your workspace…", []);
  show({ page: "looking", address });
  page("looking", "Looking for your workspace…", []);
});

const where = "Where do you want to use Workngn?";
const team = "Connect to another server";
const here = { here: true };

test("places reflect the computer and last workspace", async () => {
  const { show, page, one, twice, parts } = setup();
  show({ ...places, address, opens: true });
  page("places", where, [
    "Try again",
    "Open your workspace on this computer",
    team,
  ]);
  equal(
    parts.find((p) => p.visible && p.classes.has("address"))?.textContent,
    address,
  );
  await twice("p-again", "own_again");
  await twice("p-here", "own_place", here);
  show({ ...places, apart: "Beta" });
  page("places", where, ["Use it on this computer", team]);
  equal(one("p-what").textContent.includes("Beta keeps its own data"), true);
  show({ ...places, here: "later" });
  page("places", where, [team]);
  equal(one("p-later").visible, true);
  equal(one("p-team").classes.has("w-button-main"), true);
  await twice("p-team", "own_place", { here: false });
  show(places);
  equal(one("p-what").textContent.includes("Beta"), false);
  equal(one("p-later").visible, false);
  equal(one("p-team").classes.has("w-button-main"), false);
});

test("retry a name or go back without a stale error", async () => {
  const { show, page, one, press, calls, twice, active } = setup();
  show(local("name"));
  page("name", "What should we call you?", ["Back", "Start"]);
  const field = one("n-name");
  field.focus();
  field.value = "Sam";
  show(local("name"));
  equal(active() === field, true);
  equal(field.value, "Sam");
  press("Start");
  calls.shift()?.fail("Check the name");
  await Promise.resolve();
  equal(one("n-problem").textContent, "Check the name");
  equal(field.getAttribute("aria-invalid"), "true");
  await twice("Start", "own_name", { name: "Sam" });
  equal(one("n-problem").textContent, "");
  equal(field.getAttribute("aria-invalid"), "false");
  show(local("name", { problem: "Try a shorter name" }));
  equal(one("n-problem").textContent, "Try a shorter name");
  await twice("n-back", "own_places");
  show(places);
  page("places", where, ["Use it on this computer", team]);
  show(local("name"));
  equal(one("n-problem").textContent, "");
});

test("each kind of start replaces the previous explanation", () => {
  const { show, page, one } = setup();
  for (const [flags, title, detail] of [
    [{ first: true }, "Getting your workspace ready…", "half a minute"],
    [{ updating: true }, "Updating your data…", "new way"],
    [{ opening: true }, "Opening the backup…", "saves what is there"],
    [{}, "Opening your workspace…", ""],
  ] as const) {
    show(local("starting", flags));
    page("starting", title, []);
    equal(one("g-text").visible, Boolean(detail));
    equal(one("g-text").textContent.includes(detail), true);
  }
  equal(one("g-text").textContent, "");
});

const faults = [
  ["diskFull", "Not enough space on this computer", "Free some space"],
  ["noRights", "Workngn can't open its folder", "Allow both in Finder"],
  ["portsTaken", "Another program is in the way", "Quit programs"],
  ["agentsWork", "A runner is connected on this computer", "Ctrl+C"],
  ["tooNew", "This app is too old for your data", "Update this app"],
  ["broken", "Workngn can't open your data", "Leave the folder"],
  ["busy", "Workngn is still saving", "Wait a moment"],
  ["signIn", "Your workspace didn't let you in", "opening it for you"],
  ["notOpened", "The backup wasn't opened", "as it was before"],
  ["noAnswer", "Your workspace doesn't answer", "the page didn't open"],
  ["ended", "Your workspace has stopped", "ended by itself"],
  ["error", "Your workspace didn't start", "restart this computer"],
] as const;

test("a busy port explains what to do on a shared Mac", () => {
  const { show, one } = setup();
  show(local("fault", { reason: "portsTaken" }));
  equal(
    one("t-text").textContent.includes(
      "Workngn may be open in another account on this Mac. If so, ask that person to quit Workngn there",
    ),
    true,
  );
});

test("each fault replaces the last fault and its actions", async () => {
  const { show, page, one, twice } = setup();
  for (const text of ["Extra detail", ""]) {
    for (const [reason, title, detail] of faults) {
      const update = reason === "tooNew";
      const backup = reason === "notOpened";
      show(local("fault", { reason, text }));
      const retry = update ? "Look for an update" : "Try again";
      page("fault", title, backup ? ["Open your workspace"] : [retry, "Back"]);
      equal(one("t-text").textContent.includes(detail), true);
      equal(one("t-more").visible, Boolean(text));
      equal(one("t-more").textContent, text);
      if (update) await twice("t-update", "own_updates", { what: "show" });
      else await twice("t-again", "own_place", here);
      if (!backup) await twice("t-back", "own_places");
    }
  }
  show(places);
  page("places", where, ["Use it on this computer", team]);
  await twice("p-here", "own_place", here);
  show(local("starting"));
  page("starting", "Opening your workspace…", []);
});

test("retry, change the address or work locally", async () => {
  const { show, page, one, twice, parts } = setup();
  const failed = {
    ...places,
    page: "unreachable",
    address,
    problem: "Offline",
  };
  const title = "Can't open your workspace";
  const buttons = ["Try again", "Change address"];
  show(failed);
  page("unreachable", title, [...buttons, "Use Workngn on this computer"]);
  equal(one("reason").textContent, "Offline");
  equal(
    parts.find((p) => p.visible && p.classes.has("address"))?.textContent,
    address,
  );
  await twice("use-here", "own_place", here);
  show({ ...failed, opens: true, problem: null });
  page("unreachable", title, [...buttons, "Open the one on this computer"]);
  equal(one("reason").textContent, "");
  await twice("again", "own_again");
  show({ page: "looking", address });
  page("looking", "Looking for your workspace…", []);
  equal(
    parts.find((p) => p.visible && p.classes.has("address"))?.textContent,
    address,
  );
  show({ ...failed, here: "later" });
  page("unreachable", title, buttons);
  await twice("change", "own_change");
  show({ ...choose, address, problem: "Check this address" });
  page("choose", "Where is your workspace?", ["Back", "Continue"]);
  equal(one("address").value, address);
  equal(one("problem").textContent, "Check this address");
  equal(one("address").getAttribute("aria-invalid"), "true");
  await twice("back", "own_places");
  show(places);
  await twice("p-team", "own_place", { here: false });
  show({ ...choose, here: null, back: false });
  page("choose", "Where is your workspace?", ["Continue"]);
  equal(one("address").value, "");
  equal(one("problem").textContent, "");
  equal(one("address").getAttribute("aria-invalid"), "false");
  one("address").value = address;
  await twice("Continue", "own_open", { address });
  show({ page: "looking", address });
  page("looking", "Looking for your workspace…", []);
});

test("quit waits for a yes and names current work", async () => {
  const { show, page, one, press, wait, calls, twice } = setup();
  for (const [work, title, yes, text] of [
    [
      ["A-1", "A-2"],
      "Stop the agents and quit?",
      "Stop agents and quit",
      "Agents are working on A-1, A-2.",
    ],
    [
      ["B-1"],
      "Stop the agent and quit?",
      "Stop agent and quit",
      "An agent is working on B-1.",
    ],
    [[], "Quit Workngn?", "Quit", "No agent is working any more."],
  ] as const) {
    show(quit(...work));
    page("quit", title, [yes, "Don't quit"]);
    const warning =
      " If you quit, the work stops. What is done so far is kept.";
    equal(one("x-text").textContent, text + (work.length ? warning : ""));
    press("x-yes");
    equal(calls.length, 0);
    wait();
    equal(one("x-yes").getAttribute("aria-disabled"), null);
    await twice("x-yes", "own_quit", { yes: true });
    await twice("x-no", "own_quit", { yes: false });
    show(places);
    show(quit(...work));
    page("quit", title, [yes, "Don't quit"]);
  }
});

test("updates offer only the actions available now", async () => {
  const { show, page, one, twice } = setup();
  for (const [state, title, detail, extra] of [
    ["idle", "Workngn 1", "hasn't looked", {}],
    ["looking", "Looking for a new version…", "You have 1.", {}],
    ["newest", "You have the newest version", "It's Workngn 1.", {}],
    ["nonews", "Workngn 1", "no news", {}],
    ["move", "Workngn 2 is there", "Applications folder", { version: "2" }],
    ["byhand", "A new version is there", "Download it", {}],
    ["ready", "Workngn 2 is ready", "Nothing is installed", { version: "2" }],
    ["ready", "A new version is ready", "An agent is", { working: true }],
    ["unreachable", "Couldn't look for a new version", "try again later", {}],
    ["refused", "The new version was refused", "Nothing was installed", {}],
    ["off", "Workngn 1", "doesn't update itself", {}],
  ] as const) {
    show(places);
    show(updates(state, extra));
    const buttons = [];
    if (state === "byhand") buttons.push("Open the download page");
    if (state === "ready" && !("working" in extra))
      buttons.push("Restart and update");
    if (state !== "off" && state !== "ready") buttons.push("Look now");
    page("updates", title, buttons);
    equal(one("v-text").textContent.includes(detail), true);
    equal(one("v-switch").visible, state !== "off");
    equal(
      one("v-look").getAttribute("aria-disabled"),
      String(state === "looking"),
    );
    if (buttons.includes("Look now") && state !== "looking")
      await twice("v-look", "own_updates", { what: "look" });
    if (state === "byhand")
      await twice("v-page", "own_updates", { what: "page" });
    if (buttons.includes("Restart and update"))
      await twice("v-restart", "own_updates", { what: "restart" });
    if (state === "off") continue;
    for (const byItself of [false, true]) {
      show(updates(state, { ...extra, byItself }));
      equal(one("v-self").checked, byItself);
      await twice("v-self", "own_updates", { what: byItself ? "off" : "on" });
      equal(one("v-self").checked, !byItself);
    }
  }
});

test("focus returns to the heading when Look now disappears", async () => {
  const { show, twice, page } = setup();
  show(updates("idle"));
  await twice("v-look", "own_updates", { what: "look" });
  show(updates("looking"));
  show(updates("ready"));
  page("updates", "A new version is ready", ["Restart and update"]);
});

test("the daily check switch waits for an answer", async () => {
  const { show, twice, one } = setup();
  show(updates("idle", { byItself: false }));
  await twice("v-self", "own_updates", { what: "on" });
  equal(one("v-self").checked, true);
});

test("repeating the name page does not allow two starts", () => {
  const { show, press, calls } = setup();
  show(local("name"));
  press("Start");
  show(local("name"));
  press("Start");
  equal(calls.length, 1);
});

test("a late error cannot replace a new address problem", async () => {
  const { show, press, calls, one } = setup();
  show(choose);
  press("Continue");
  show({ ...choose, address, problem: "New problem" });
  calls.shift()?.fail("Old problem");
  await Promise.resolve();
  equal(one("problem").textContent, "New problem");
});
