import { deepStrictEqual as equal, match, ok } from "node:assert";
import { test } from "vitest";
import { pretendDesktop } from "./pretendDesktop";

function menu() {
  const app = pretendDesktop();
  equal(app.calls.shift()?.request, "own_view");
  return app;
}

const shortcut = { page: "shortcut", shortcut: "Alt+Super+KeyA" };
test("a shortcut is sent only once while the app is deciding", () => {
  const { show, press, calls } = menu();
  show(shortcut);
  press("Save");
  press("Save");
  press("off");
  equal(calls.length, 1);
  equal(calls[0]?.content, { keys: shortcut.shortcut });
});

const strange = `<&> שלום ${"x".repeat(100)}`;
const backup = {
  name: strange,
  made: new Date(2025, 1, 15, 12).getTime(),
  why: "saved",
  opens: true,
  files: 1,
  size: 1,
  missing: 1,
};
const backups = (extra = {}) => ({
  page: "backups",
  backups: { runs: true, kept: 3, ...extra },
});

test("backups distinguish waiting, none, saving, a refusal and a saved copy", async () => {
  const { show, press, calls, one, wait } = menu();
  show(backups({ runs: false }));
  press("b-save");
  match(one("b-result").text, /Open it first/);
  show(backups());
  wait();
  ok(one("b-loading").visible);
  equal(one("b-file").visible, false);
  show(backups({ list: [] }));
  match(one("b-mine").text, /Saved by youNone yet/);
  equal(one("b-others").visible, false);
  show(backups({ saving: true }));
  equal(one("b-save").text, "Saving…");
  press("b-save");
  equal(calls.length, 0);
  show(backups({ reason: "diskFull", text: "Free space." }));
  match(one("b-result").text, /No backup was saved.*enough space.*Free space/);
  show(backups({ saved: { ...backup, path: strange } }));
  ok(one("b-result").text.endsWith(strange));
  match(one("b-result").text, /An older backup may still have it/);
  press("b-file");
  equal(calls.shift()?.content, { what: "file" });
  press("b-save");
  press("b-save");
  equal(calls.length, 1);
  equal(calls[0]?.content, { what: "save" });
  show(backups({ saved: { ...backup, path: strange, missing: 0 } }));
  calls[0]?.fail("Old error");
  await Promise.resolve();
  match(one("b-result").text, /^Backup saved/);
});

test("backup facts distinguish sizes, file counts, days and unreadable copies", () => {
  const { show, one } = menu();
  const yesterday = {
    ...backup,
    why: "back",
    made: backup.made - 86400000,
    size: 2500000,
    files: 2,
    missing: 2,
  };
  const list = [
    backup,
    { ...backup, why: "update", size: 3.2e9, files: 0, missing: 0 },
    yesterday,
    { ...backup, why: "opening", opens: false, newer: true },
    { ...backup, why: "opening", opens: false },
  ];
  show(backups({ list }));
  const mine = one("b-mine").text;
  match(mine, /Feb 15, 2025/);
  match(mine, /1 kB, 1 uploaded file1 uploaded file isn't in it/);
  const others = one("b-others");
  match(others.text, /newest 3 from before an update/);
  match(others.text, /Before an update3.2 GB, 0 uploaded files/);
  match(others.text, /Feb 14, 2025.*Before you went back to an older version/);
  match(others.text, /2.5 MB, 2 uploaded files2 uploaded files aren't in it/);
  match(others.text, /Before you opened another backupOnly a newer version/);
  match(others.text, /damaged and can't be opened/);
  equal(others.find("button").length, 2);
  show(backups({ saved: { ...backup, size: 1200, path: strange } }));
  match(one("b-result").text, /Backup saved: 2 kB, 1 uploaded file/);
});

function safe(app: ReturnType<typeof menu>, id: string) {
  const buttons = app.parts.filter((p) => p.visible && p.tag === "button");
  equal(buttons.at(-1)?.id, id);
  equal(app.active()?.id, id);
}

test("two backups made in the same minute stay distinct through a refresh", async () => {
  const app = menu();
  const { show, one, press, wait, calls } = app;
  const other = { ...backup, name: "other", made: backup.made + 7000 };
  show(backups({ list: [other, backup] }));
  const open = one("b-mine").find("button")[1];
  if (!open) throw Error("The second backup has no Open button");
  match(open.getAttribute("aria-label") ?? "", /12:00:00/);
  match(one("b-mine").text, /12:00:07/);
  open.fire("click");
  show(backups({ list: [other] }));
  match(one("restore-text").text, /12:00:00/);
  match(one("restore-text").text, /Everything written since then is gone/);
  safe(app, "restore-no");
  press("restore-yes");
  equal(calls.length, 0);
  wait();
  press("restore-yes");
  press("restore-yes");
  equal(calls.length, 1);
  equal(calls[0]?.request, "own_open_backup");
  equal(calls[0]?.content, { name: strange });
  calls[0]?.fail("Busy");
  await Promise.resolve();
  equal(one("restore-problem").text, "Busy");
  press("restore-no");
  equal(app.active()?.page, "backups");
  equal(one("b-mine").find("button").length, 1);
});

test("shortcut capture leaves Tab alone and ignores a refusal for an old choice", async () => {
  const { show, one, active, press, calls } = menu();
  show({ page: "shortcut", shortcut: null });
  equal(active()?.id, "keys");
  equal(one("off").visible, false);
  press("Save");
  equal(calls.length, 0);
  match(one("keys-problem").text, /Press the keys/);
  show(shortcut);
  const field = one("keys");
  equal(field.value, "Option + Command + A");
  equal(field.fire("keydown", { key: "Tab", shiftKey: true }), false);
  equal(field.fire("keydown", { key: "Enter" }), false);
  press("Save");
  const held = { ctrlKey: true, metaKey: true };
  equal(field.fire("keydown", { ...held, code: "ArrowDown" }), true);
  calls.shift()?.fail("Already used");
  await Promise.resolve();
  equal(field.value, "Control + Command + Down");
  equal(field.getAttribute("aria-invalid"), "false");
  press("Save");
  equal(calls[0]?.content, { keys: "Control+Super+ArrowDown" });
  calls.shift()?.fail("Taken");
  await Promise.resolve();
  equal(one("keys-problem").text, "Taken");
  press("off");
  equal(calls[0]?.content, { keys: null });
  show({ page: "shortcut", shortcut: strange });
  calls.shift()?.fail("Too late");
  await Promise.resolve();
  equal(field.value, strange);
  equal(one("keys-problem").text, "");
});

test("a refused daily check returns to its old setting only on this visit", async () => {
  const { show, press, one, calls } = menu();
  const updates = {
    page: "updates",
    updates: { state: "idle", now: strange, byItself: false },
  };
  show(updates);
  equal(one("v-title").text, `Workngn ${strange}`);
  match(one("v-switch").text, /once a day/);
  press("v-self");
  press("v-self");
  equal(calls.length, 1);
  calls.shift()?.fail("Can't save");
  await Promise.resolve();
  equal(one("v-self").checked, false);
  equal(one("menu-problem").text, "Can't save");
  press("v-self");
  show(shortcut);
  show({
    page: "updates",
    updates: { state: "looking", now: "2", byItself: true },
  });
  calls.shift()?.fail("Old refusal");
  await Promise.resolve();
  equal(one("v-self").checked, true);
  equal(one("v-text").text, "You have 2.");
  equal(one("menu-problem").visible, false);
});

const program = {
  name: strange,
  good: false,
  text: "Missing",
  can: [],
  help: "git",
};
test("Check programs offers help and Back even when a check stalls", async () => {
  const { show, one, press, calls, wait } = menu();
  show({ page: "setup" });
  press("s-again");
  equal(calls.length, 0);
  match(one("s-text").text, /Looking for Git and Claude Code/);
  const setup = { state: "done", lines: [program], tools: true };
  show({ page: "setup", setup });
  const lines = one("s-lines");
  ok(lines.text.includes(`${strange}Not readyMissing`));
  const help = lines.find("button")[0];
  equal(help?.getAttribute("aria-label"), `Open instructions for ${strange}`);
  help?.fire("click");
  equal(calls.shift()?.content, { what: "git" });
  const git = { ...program, name: "Git", good: true, text: "2", help: "" };
  show({ page: "setup", setup: { ...setup, lines: [program, git] } });
  match(lines.text, /GitReady2/);
  show({
    page: "setup",
    setup: { state: "failed", text: "Not allowed", lines: [] },
  });
  equal(lines.text, "");
  equal(one("s-text").text, "Not allowed");
  press("s-again");
  wait();
  press("s-again");
  press("s-back");
  equal(
    calls.map((c) => c.request),
    ["own_setup", "own_folders"],
  );
  equal(calls[1]?.content, { open: false });
  show({ page: "setup", setup: { ...setup, good: true, lines: [] } });
  calls[0]?.fail("Old check");
  await Promise.resolve();
  match(one("s-text").text, /has the programs/);
  press("s-coding");
  equal(calls.at(-1)?.request, "own_coding");
});

const tool = { tool: "one", name: strange, ready: true, version: "1" };
const other = { ...tool, tool: "two", name: "Another" };
const coding = (list: object[], extra = {}) => ({
  page: "coding",
  coding: { state: "done", list, others: [], ...extra },
});

test("only available tools can connect, and Back leaves an unanswered request behind", async () => {
  const { show, one, press, calls, wait } = menu();
  show({ page: "coding" });
  press("o-again");
  equal(calls.length, 0);
  match(one("o-text").text, /Looking for AI programs/);
  show(coding([], { text: "None found" }));
  equal(one("o-list").visible, false);
  equal(one("o-text").text, "None found");
  show(coding([tool]));
  equal(one("o-all").visible, false);
  const list = one("o-list");
  ok(list.text.includes(`${strange}Not connectedVersion 1`));
  list.find("button")[0]?.fire("click");
  equal(calls[0]?.content, { tool: "one" });
  calls.shift()?.fail("Unavailable");
  await Promise.resolve();
  equal(one("o-text").text, "Unavailable");
  const third = { name: "Third", problem: "Too old" };
  show(coding([tool, other, third], { others: [strange] }));
  equal(one("o-others").text, `Other AI programs here${strange}`);
  match(list.text, /ThirdNot connectedToo old/);
  equal(list.find("button").length, 2);
  press("o-all");
  wait();
  press("o-all");
  press("o-back");
  equal(
    calls.map((c) => c.request),
    ["own_connect_tool", "own_setup"],
  );
  equal(calls[0]?.content, { tool: null });
  show({ page: "setup" });
  calls[0]?.fail("Late");
  await Promise.resolve();
  equal(one("coding").visible, false);
});

test("disconnect keeps the original name and choice while the list changes", async () => {
  const app = menu();
  const { show, one, press, calls, wait } = app;
  const list = one("o-list");
  show(coding([{ ...tool, connected: true }]));
  list.find("button")[0]?.fire("click");
  equal(app.active()?.id, "e-title");
  show(coding([{ ...other, connected: true }]));
  ok(one("untool").visible);
  equal(one("e-title").text, `Disconnect ${strange}?`);
  press("e-yes");
  equal(calls.length, 0);
  wait();
  press("e-yes");
  press("e-yes");
  equal(calls.length, 1);
  equal(calls[0]?.content, { tool: "one" });
  calls.shift()?.fail("Can't disconnect");
  await Promise.resolve();
  equal(one("o-text").text, "Can't disconnect");
  list.find("button")[0]?.fire("click");
  equal(one("e-title").text, "Disconnect Another?");
  show(coding([], { text: "No programs found." }));
  press("e-no");
  equal(app.active()?.page, "coding");
  equal(one("o-text").text, "No programs found.");
  ok(one("o-text").visible);
  equal(calls.length, 0);
});

const codex = {
  tool: "codex",
  name: "Codex",
  connected: true,
  ready: true,
  codexApproval: true,
};

test("only a connected Codex offering approvals shows the ticket controls", () => {
  const { show, one, calls, press } = menu();
  const list = (changes = {}) =>
    coding([{ ...codex, ...changes }], { state: "list" });
  for (const view of [
    list({ tool: "other" }),
    list({ connected: false }),
    list({ codexApproval: undefined }),
    coding([codex], { state: "looking" }),
  ]) {
    show(view);
    equal(one("o-codex").visible, false);
  }
  show(list());
  const field = one("o-ticket");
  for (const ticket of [
    "",
    "APP-0",
    "APP-01",
    "APP-1 ",
    "app-1",
    "2A-1",
    "APP-1-2",
    `${"A".repeat(21)}-1`,
    `APP-${"1".repeat(20)}`,
  ]) {
    field.value = ticket;
    press("o-approve");
    equal(field.getAttribute("aria-invalid"), "true");
    ok(one("o-ticket-problem").text);
  }
  field.value = "APP2-42";
  field.fire("input");
  equal(one("o-ticket-problem").text, "");
  show(list());
  equal(field.value, "APP2-42");
  press("o-approve");
  press("o-approve");
  press("o-forget");
  equal(calls.length, 1);
  equal(calls[0]?.request, "own_codex");
  equal(calls[0]?.content, { action: "approve", ticket: "APP2-42" });
  show(coding([], { state: "working", action: "approve", ticket: "APP2-42" }));
  match(one("working").text, /APP2-42.*ChatGPT/);
  show(list({ ready: false }));
  equal(field.visible, false);
  equal(field.value, "");
  press("o-forget");
  equal(calls[1]?.request, "own_codex");
  equal(calls[1]?.content, { action: "forget", ticket: "" });
  show(coding([], { state: "working", action: "forget", ticket: "" }));
  match(one("working-title").text, /Forgetting/);
  show({
    page: "service",
    service: { state: "working" },
    coding: { state: "working", action: "approve", ticket: "APP-1" },
  });
  equal(one("working-title").text, "One moment…");
  equal(one("working-hint").visible, false);
  show({ page: "key", key: { state: "working" }, coding: null });
  equal(one("working-title").text, "One moment…");
  equal(one("working-hint").visible, false);
});

test("the owner confirms the exact Codex action after reading the runner's warnings", () => {
  const { show, one, press, calls, wait } = menu();
  const question = { state: "question", question: codex, risks: [strange] };
  show(
    coding([], { ...question, number: 8, action: "approve", ticket: "APP-1" }),
  );
  match(one("m-title").text, /APP-1.*Codex/);
  equal(one("m-yes").text, "Approve APP-1");
  equal(one("m-risks").text, strange);
  press("m-yes");
  equal(calls.length, 0);
  wait();
  press("m-yes");
  press("m-yes");
  show(coding([], { ...question, number: 9, action: "forget", ticket: "" }));
  match(one("m-title").text, /Forget.*Codex/);
  equal(one("m-yes").text, "Forget sign-in");
  press("m-no");
  equal(
    calls.map((c) => c.content),
    [
      { number: 8, yes: true },
      { number: 9, yes: false },
    ],
  );
  show(coding([], { ...question, number: 10 }));
  equal(one("m-no").text, "Don't connect");
  equal(one("m-yes").text, "Connect Codex");
});

test("a mismatched Codex question can only be cancelled", () => {
  const { show, one, wait, calls } = menu();
  const question = {
    state: "question",
    question: codex,
    number: 1,
    action: "approve",
    ticket: "APP-1",
    risks: ["Details"],
  };
  for (const wrong of [
    { action: "forget" },
    { ticket: "APP-01" },
    { action: "other" },
    { question: other },
  ]) {
    show(coding([], { ...question, ...wrong }));
    equal(one("m-yes").visible, false);
    wait();
    one("m-yes").fire("click");
    equal(one("m-no").text, "Cancel");
  }
  equal(calls.length, 0);
});

test("each tool has its own warnings and accepts only one answer", () => {
  const app = menu();
  const { show, one, press, calls, wait } = app;
  const question = {
    state: "question",
    number: 7,
    question: tool,
    risks: ["Company", "Cost"],
  };
  show(coding([], question));
  equal(app.active()?.id, "m-title");
  equal(one("m-title").text, `May agents on this computer use ${strange}?`);
  equal(one("m-version").text, "Version 1");
  const risks = one("m-risks").find("li");
  equal(
    risks.map((p) => p.text),
    ["Company", "Cost"],
  );
  press("m-yes");
  equal(calls.length, 0);
  wait();
  press("m-yes");
  press("m-yes");
  const next = { name: "Another", problem: "Check first" };
  show(coding([], { ...question, number: 8, question: next, risks: [] }));
  equal(one("m-version").visible, false);
  equal(one("m-problem").text, "Check first");
  equal(one("m-risks").text, "");
  press("m-no");
  press("m-no");
  equal(
    calls.map((c) => c.content),
    [
      { number: 7, yes: true },
      { number: 8, yes: false },
    ],
  );
});

test("a refusal leaves the warning and the current question intact", async () => {
  const { show, one, press, calls, wait } = menu();
  const question = { ...tool, problem: "Check the account first." };
  show(coding([], { state: "question", number: 3, question, risks: ["Cost"] }));
  wait();
  press("m-yes");
  calls.shift()?.fail("Not available");
  await Promise.resolve();
  equal(one("m-problem").text, question.problem);
  equal(one("menu-problem").text, "Not available");
  press("m-yes");
  calls.shift()?.fail("not possible now");
  await Promise.resolve();
  equal(one("menu-problem").text, "One moment. Then try it again.");
  press("m-no");
  equal(calls[0]?.content, { number: 3, yes: false });
  show(coding([]));
  equal(one("menu-problem").visible, false);
});

test("a late refusal cannot enter a second restore question", async () => {
  const { show, one, press, calls, wait } = menu();
  show(backups({ list: [backup, { ...backup, name: "second" }] }));
  const buttons = one("b-mine").find("button");
  buttons[0]?.fire("click");
  wait();
  press("restore-yes");
  press("restore-no");
  buttons[1]?.fire("click");
  calls.shift()?.fail("Previous backup");
  await Promise.resolve();
  equal(one("restore-problem").text, "");
  wait();
  press("restore-yes");
  equal(calls[0]?.content, { name: "second" });
});

test("waiting for another runner is distinct from losing the server", () => {
  const { show, one } = menu();
  show({ page: "computer", computer: { state: "offline", work: [] } });
  equal(one("c-state").text, "No connection to the server");
  show({ page: "computer", computer: { state: "waiting", work: [] } });
  equal(one("c-state").text, "Waiting for the other runner");
  match(one("c-text").text, /The app keeps trying/);
});
