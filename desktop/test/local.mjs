// Uses Workngn on this computer, with a pretend server that says what the real one says: see pretend/main.go.
// The page comes from this test. Usage: desktop/check.sh
import assert from "node:assert/strict";
import {
  existsSync,
  mkdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { join } from "node:path";
import { after, before, test } from "node:test";
import {
  act,
  finish,
  folder,
  follow,
  health,
  locked,
  open,
  pause,
  prepare,
  serve,
  settings,
  stop,
  windows,
} from "./app.mjs";

before(prepare);
after(finish);

const read = (file) => {
  try {
    return readFileSync(join(folder, file), "utf8").trim().split("\n");
  } catch {
    return [];
  }
};
const log = () => read("local.log");
async function until(what, check) {
  for (const end = Date.now() + 45_000; Date.now() < end; await pause(50))
    if (check()) return;
  assert.fail(`never happened: ${what}. The log: ${log().join(" | ")}`);
}
const started = "[local --app]";
const site = (slow) =>
  serve(async (path) => {
    if (path === slow) await pause(1500);
    return path === "/api/v1/health"
      ? health
      : {
          body: `<p>Here<script>
const tell = () => fetch("/seen" + location.pathname + encodeURIComponent(location.hash));
// Like the real page, it reads the code of a link only after it has loaded, and then leaves that address.
const read = () => { tell(); if (location.pathname === "/open") history.replaceState(null, "", "/"); };
addEventListener("load", () => setTimeout(read, 300)); addEventListener("popstate", tell);
setInterval(() => fetch("/alive"), 100);
</script>`,
        };
  });
/** Opens the app with these steps for the server on this computer. */
async function begin(plan, { server, runner, slow, person, ...more } = {}) {
  await stop();
  mkdirSync(folder, { recursive: true });
  for (const file of ["local.log", "local.end", "runner.log", "person"])
    rmSync(join(folder, file), { force: true });
  writeFileSync(join(folder, "local.json"), JSON.stringify(plan));
  writeFileSync(
    join(folder, "runner.json"),
    JSON.stringify(
      runner ?? { status: [{ kind: "status", connected: false }] },
    ),
  );
  if (person) writeFileSync(join(folder, "person"), person); // the name of the Mac's account
  if (slow) writeFileSync(join(folder, "slow"), ""); // see src/quiet.rs
  await open(server, more);
}
const kept = () => JSON.parse(readFileSync(settings, "utf8"));

const signsIn = (page, code) => [
  { kind: "ready", address: page.address, account: "none" },
  "hear",
  { kind: "signIn", link: `${page.address}/open#${code}` },
  "stay",
];

test("one click is enough: the name comes from the Mac's account", async () => {
  const page = await site();
  await begin({ local: signsIn(page, "CLICK") }, { person: "Bo Ángel\n" });
  await page.wait("/seen/open%23CLICK");
  assert.deepEqual(log(), [started, '{"kind":"signIn","name":"Bo Ángel"}']);
});

test("a name of the account that can't be used is asked for", async () => {
  const page = await site();
  await begin({ local: signsIn(page, "LONG") }, { person: "x".repeat(81) });
  await page.wait("/seen/open%23LONG");
  assert.deepEqual(log(), [started, '{"kind":"signIn","name":"Ana"}']);
});

test("a workspace that is gone from this computer isn't replaced without a question", async () => {
  const page = await site();
  await begin(
    { local: signsIn(page, "GONE") },
    { person: "Bo", here: true, told: ["here"], server: `${page.address}/` },
  );
  await page.wait("/seen/open%23GONE");
  assert.deepEqual(log(), [started, '{"kind":"signIn","name":"Ana"}']);
});

test("an address of this computer where nothing answers leads to the first screen, and nothing starts by itself", async () => {
  const page = await site();
  await begin(
    { local: signsIn(page, "NOBODY") },
    { server: "http://127.0.0.2:9/", told: ["here"] }, // see clicks.js
  );
  await until("the first screen", () => windows() === 1);
  await pause(4000);
  assert.deepEqual(log(), []);
  assert.deepEqual(page.visits, []);
  assert.equal(kept().server, "http://127.0.0.2:9/"); // the next start looks there again
});

test("the first screen can try the old address again", async () => {
  let asked = 0;
  const team = await serve((path) =>
    path !== "/api/v1/health"
      ? { body: `<script>fetch("/seen" + location.pathname)</script>` }
      : ++asked > 1
        ? health
        : { status: 503 },
  );
  await begin({ local: ["stay"] }, { server: `${team.address}/` }); // see clicks.js
  await team.wait("/seen/");
  assert.deepEqual(log(), []);
});

test("a team's server that can't be reached stays, until a click on this computer", async () => {
  const page = await site();
  await begin(
    { local: signsIn(page, "NEVER") },
    { person: "Bo", server: "https://stay.invalid/" },
  );
  await until("the page about it", () => windows() === 1);
  await pause(4000);
  assert.deepEqual(log(), []);
  assert.equal(kept().server, "https://stay.invalid/");
  await begin(
    { local: signsIn(page, "SWITCH") },
    { person: "Bo", server: "https://switch.invalid/" },
  );
  await page.wait("/seen/open%23SWITCH");
  assert.equal(kept().here, true);
});

test("somebody switches to a server of the list, and takes another one out of it", async () => {
  const [from, to] = [await site(), await site()];
  const next = to.address.replace("127.0.0.1", "localhost");
  await begin(
    { local: ["stay"] },
    {
      server: `${from.address}/`,
      servers: ["https://old.invalid/", `${next}/`, "file:///etc/hosts"],
    },
  );
  await from.wait("/alive");
  act("switch");
  await to.wait("/seen/");
  const { server, servers, here } = kept();
  assert.deepEqual([server, here], [`${next}/`, false]);
  // The one from before comes first. What isn't an address was never offered, and does nothing.
  assert.deepEqual(servers, [`${from.address}/`, "file:///etc/hosts"]);
  assert.deepEqual(log(), []);
});

test("a page can open the list and learns nothing of it, and this computer is one click away", async () => {
  const page = await site();
  const team = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : {
          body: `<script>setTimeout(() => window.__TAURI_INTERNALS__.invoke("switch_server").then((answer) => fetch("/answer/" + answer), (no) => fetch("/no/" + no)), 1000)</script>`,
        },
  );
  await begin(
    { local: signsIn(page, "LIST") },
    {
      person: "Bo",
      server: `${team.address}/`,
      servers: ["https://here.invalid/"],
    },
  );
  await team.wait("/answer/null");
  await page.wait("/seen/open%23LIST");
  assert.equal(kept().here, true);
  assert.deepEqual(kept().servers, [
    `${team.address}/`,
    "https://here.invalid/",
  ]);
});

test("a name is enough, and quitting stops the server in order", async () => {
  const page = await site();
  await begin({
    local: [
      { kind: "starting" },
      { kind: "ready", address: page.address, account: "none" },
      "hear",
      { kind: "signIn", link: `${page.address}/open#SECRET` },
      "stay",
    ],
  });
  await page.wait("/seen/open%23SECRET");
  assert.deepEqual(log(), [started, '{"kind":"signIn","name":"Ana"}']);
  assert.equal(kept().here, true);
  assert.equal(kept().server, `${page.address}/`);
  await stop();
  assert.deepEqual(log().slice(2), ['{"kind":"stop"}', "stopped in order"]);
  for (const file of ["settings.json", "app.log"])
    assert.ok(!read(file).join().includes("SECRET"), file);
});

test("the next start needs no name, and opens the way back in", async () => {
  const page = await site();
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "name" },
        "hear",
        { kind: "signIn", link: `${page.address}/open#BACK` },
        "stay",
      ],
    },
    { server: "http://127.0.0.1:9/", here: true, told: ["here"] },
  );
  await page.wait("/seen/open%23BACK");
  assert.deepEqual(log(), [started, '{"kind":"signIn"}']);
  assert.equal(kept().server, `${page.address}/`); // it has moved
});

test("a long update of the data is shown, and the app waits for it", async () => {
  const page = await site();
  await begin(
    {
      local: [
        { kind: "starting" },
        { kind: "updating" },
        "until the link",
        { kind: "ready", address: page.address, account: "password" },
        "stay",
      ],
    },
    { server: `${page.address}/`, here: true, told: ["here"] },
  );
  await until("the window about it", () => windows() === 1);
  assert.deepEqual(page.visits, []);
  writeFileSync(join(folder, "local.end"), "");
  await page.wait("/alive");
  assert.deepEqual(log(), [started]);
});

test("a name that isn't possible is asked again", async () => {
  const page = await site();
  await begin({
    local: [
      { kind: "ready", address: page.address, account: "none" },
      "hear",
      { kind: "nameAgain", text: "Take another one." },
      "hear",
      { kind: "signIn", link: `${page.address}/second` },
      "stay",
    ],
  });
  await page.wait("/second");
  assert.equal(log().filter((line) => line.includes('"name"')).length, 2);
});

test("after a fault, another try goes on with the same name", async () => {
  const page = await site();
  await begin({
    "local 1": [
      { kind: "starting" },
      { kind: "ended", reason: "diskFull", text: "AGAIN" },
    ],
    "local 2": [
      { kind: "ready", address: page.address, account: "none" },
      "hear",
      { kind: "signInFailed", text: "AGAIN" },
      "hear",
      { kind: "signIn", link: `${page.address}/then` },
      "stay",
    ],
  });
  await page.wait("/then");
  assert.equal(log().filter((line) => line === started).length, 2);
  assert.equal(log().filter((line) => line.includes('"Ana"')).length, 2);
});

test("if the server ends by itself, the app says so and starts it only when asked", async () => {
  const page = await site();
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "password" },
        "until the end",
      ],
    },
    { server: `${page.address}/`, here: true, told: ["here"] },
  );
  await page.wait("/alive");
  await pause(1000);
  // Its window goes away with it, because another program could answer there next.
  writeFileSync(join(folder, "local.end"), "");
  await until("the end", () => log().includes("ended"));
  await pause(500);
  const before = page.visits.length;
  await pause(3000);
  assert.equal(page.visits.length, before, "the page went on asking");
  if (!locked()) assert.equal(windows(), 1); // the one that says so
  assert.deepEqual(log(), [started, "ended"]);
});

test("a server that stops slowly has no window any more", async () => {
  const page = await site();
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "password" },
        "until the link",
        { kind: "stopping" },
        "stay",
      ],
    },
    { server: `${page.address}/`, here: true, told: ["here"] },
  );
  await page.wait("/alive");
  writeFileSync(join(folder, "local.end"), "");
  await pause(1500);
  const before = page.visits.length;
  await pause(3000);
  assert.equal(page.visits.length, before, "the page went on asking");
  assert.deepEqual(log(), [started]); // its output is still open
});

test("a link that comes before signing in is opened after it", async () => {
  const page = await site();
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "name" },
        "hear",
        "until the link",
        { kind: "signIn", link: `${page.address}/open#LINK` },
        "stay",
      ],
    },
    { server: `${page.address}/`, here: true, told: ["here"] },
  );
  await until("the question for a link", () => log().length > 1);
  follow(`${page.address.replace("http:", "workngn:")}/w/1/c/2`);
  await pause(1000);
  writeFileSync(join(folder, "local.end"), "");
  await page.wait("/seen/w/1/c/2");
  assert.ok(page.visits.some((visit) => visit.path === "/seen/open%23LINK"));
});

test("a link that comes while the page signs in waits for it", async () => {
  for (const slow of ["/api/v1/health", "/open"]) {
    const page = await site(slow);
    await begin(
      {
        local: [
          { kind: "ready", address: page.address, account: "name" },
          "hear",
          { kind: "signIn", link: `${page.address}/open#SLOW` },
          "stay",
        ],
      },
      { server: `${page.address}/`, here: true, told: ["here"] },
    );
    await page.wait(slow);
    await pause(300);
    follow(`${page.address.replace("http:", "workngn:")}/w/1/c/2`);
    await page.wait("/seen/w/1/c/2");
    const seen = page.visits.map((v) => v.path).filter((v) => /seen/.test(v));
    assert.equal(seen[0], "/seen/open%23SLOW", slow);
  }
});

test("one that somebody else has started is only opened", async () => {
  const page = await site();
  await begin(
    {
      local: [{ kind: "running", address: page.address }],
    },
    { here: true, told: ["here"], server: "http://127.0.0.1:9/" },
  );
  await page.wait("/");
  await pause(1500);
  assert.deepEqual(log(), [started]);
});

test("nothing but this computer is opened, whatever the server says", async () => {
  const page = await site();
  const other = page.address.replace("127.0.0.1", "localhost");
  await begin(
    {
      local: [
        { kind: "ready", address: other },
        { kind: "ready", address: page.address, account: "name" },
        "hear",
        { kind: "signIn", link: `${other}/elsewhere` },
        "stay",
      ],
    },
    { here: true, told: ["here"], server: `${other}/` },
  );
  await until("the question for a link", () => log().length > 1);
  await pause(3000);
  assert.deepEqual(page.visits, []);
});

test("somebody who chooses a team meanwhile brings nothing of their own server there", async () => {
  const page = await site();
  const seen = `<script>fetch("/seen" + location.pathname + encodeURIComponent(location.hash))</script>`;
  const team = await serve(async (path) => {
    if (path !== "/api/v1/health") return { body: seen };
    await pause(3000);
    return health;
  });
  await begin({
    local: [
      { kind: "ready", address: page.address, account: "none" },
      "hear",
      { kind: "nameAgain", text: `TEAM ${team.address}` },
      "until the link",
      { kind: "signIn", link: `${page.address}/open#MINE` },
      "stay",
    ],
  });
  await team.wait("/api/v1/health");
  await pause(500);
  writeFileSync(join(folder, "local.end"), "");
  await team.wait("/seen/");
  await pause(1000);
  assert.ok(!team.visits.some((visit) => /open|MINE/.test(visit.path)));
  assert.equal(kept().server, `${team.address}/`);
});

test("somebody who goes back to their team meanwhile stays there", async () => {
  const page = await site();
  let asked = 0;
  const team = await serve((path) => {
    if (path !== "/api/v1/health")
      return {
        body: `<script>fetch("/seen" + location.pathname)</script>`,
      };
    return ++asked > 2 ? health : { status: 503 }; // so that they look for another place, see clicks.js
  });
  const address = team.address.replace("127.0.0.1", "localhost");
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "none" },
        "hear",
        { kind: "nameAgain", text: `TEAM ${address}` },
        "until the link",
        { kind: "signIn", link: `${page.address}/open#MINE` },
        "stay",
      ],
    },
    { server: `${address}/` },
  );
  await team.wait("/seen/join");
  writeFileSync(join(folder, "local.end"), "");
  await pause(3000);
  assert.ok(!page.visits.some((visit) => visit.path.startsWith("/open")));
  assert.equal(kept().server, `${address}/`);
});

test("a server that ends while its window is being made leaves no window", async () => {
  const page = await site();
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "password" },
        "until the end",
      ],
    },
    { server: `${page.address}/`, here: true, told: ["here"], slow: true },
  );
  await page.wait("/api/v1/health");
  await pause(700);
  writeFileSync(join(folder, "local.end"), "");
  await until("the end", () => log().includes("ended"));
  assert.ok(!existsSync(join(folder, "slow")), "the window wasn't late");
  await pause(2500);
  const before = page.visits.length;
  await pause(2000);
  assert.equal(page.visits.length, before, "the page went on asking");
});

test("our own runner rests during the first start, if no agent works", async () => {
  const page = await site();
  const team = await site();
  const runner = {
    status: [
      {
        kind: "status",
        connected: true,
        server: team.address,
        computer: "Mac",
        workspace: "Acme",
      },
    ],
    run: [{ kind: "online" }, "stay"],
  };
  const ended = { kind: "ended", reason: "agentsWork", text: "Wait. AGAIN" };
  await begin(
    {
      "local 1": [ended],
      "local 2": [ended],
      local: [{ kind: "ready", address: page.address }, "stay"],
    },
    { runner },
  );
  await page.wait("/");
  await until(
    "the runner again",
    () => read("runner.log").filter((l) => l.startsWith("[run ")).length > 1,
  );
  assert.ok(read("runner.log").includes("stopped in order"));
});

test("an agent that works is never stopped for it", async () => {
  const runner = {
    status: [
      { kind: "status", connected: true, server: "https://chat.example.com" },
    ],
    run: [{ kind: "online" }, { kind: "work", tickets: ["YES-1"] }, "stay"],
  };
  await begin(
    { local: [{ kind: "ended", reason: "agentsWork", text: "Wait." }] },
    { runner },
  );
  await until("the first try", () => log().includes(started));
  await pause(3000);
  assert.deepEqual(log(), [started]);
  assert.ok(!read("runner.log").includes("stopped in order"));
});

const backup = (more) => ({
  name: "saved-1.tar",
  path: "/nowhere/saved-1.tar",
  why: "saved",
  made: Date.UTC(2026, 11, 24, 18),
  size: 1_100_000,
  files: 2,
  missing: 3,
  opens: true,
  ...more,
});
const list = (...backups) => ({ kind: "backups", kept: 3, backups });
const alone = (page) => ({
  server: `${page.address}/`,
  here: true,
  told: ["here"],
});

test("a backup is saved while Workngn runs, and opened after a question, once", async () => {
  const page = await site();
  const ready = { kind: "ready", address: page.address, account: "password" };
  await begin(
    {
      "local 1": [
        ready,
        "hear",
        list(),
        "hear",
        { kind: "backupSaved", backup: backup() },
        list(backup()),
        "stay",
      ],
      "local 2": [
        { kind: "opening" },
        "until the link",
        { kind: "ended", reason: "error", text: "AGAIN" },
      ],
      "local 3": [ready, "stay"],
    },
    alone(page),
  );
  await page.wait("/alive");
  assert.deepEqual(log(), [started]);
  act("backups");
  const opening = "[local --app --open-backup saved-1.tar]";
  await until("the start with the backup", () => log().includes(opening));
  assert.deepEqual(log(), [
    started,
    '{"kind":"backups"}',
    '{"kind":"saveBackup"}',
    '{"kind":"stop"}',
    "stopped in order",
    opening,
  ]);
  await pause(500);
  const before = page.visits.length;
  await pause(1500);
  assert.equal(page.visits.length, before, "the page went on asking");
  writeFileSync(join(folder, "local.end"), "");
  await until("a usual start", () => log().at(-1) === started);
  await page.wait("/alive");
});

test("if a backup isn't opened, the person reads why before the workspace opens as it was", async () => {
  const page = await site();
  const ready = { kind: "ready", address: page.address, account: "name" };
  await begin(
    {
      "local 1": [
        ready,
        "hear",
        { kind: "passwordNeeded" },
        "hear",
        list(backup()),
        "stay",
      ],
      "local 2": [
        { kind: "opening" },
        { kind: "backupNotOpened", reason: "error", text: "Damaged. AGAIN" },
        ready,
        "hear",
        { kind: "signIn", link: `${page.address}/open#AFTER` },
        "stay",
      ],
    },
    alone(page),
  );
  await page.wait("/alive");
  act("backups");
  await page.wait("/seen/open%23AFTER");
  assert.equal(log().at(-1), '{"kind":"signIn"}');
});

test("no backup is opened while an agent works here", async () => {
  const page = await site();
  const runner = {
    status: [{ kind: "status", connected: true, server: page.address }],
    run: [{ kind: "online" }, { kind: "work", tickets: ["YES-1"] }, "stay"],
  };
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "password" },
        "hear",
        list(backup()),
        "stay",
      ],
    },
    { runner, ...alone(page) },
  );
  await page.wait("/alive");
  await until("the runner", () =>
    read("runner.log").some((l) => l.startsWith("[run ")),
  );
  await pause(500);
  act("backups");
  await until("the question for the list", () => log().length > 1);
  await pause(4000);
  assert.deepEqual(log(), [started, '{"kind":"backups"}']);
});

test("a team's server has no page about backups", async () => {
  const page = await site();
  await begin({ local: ["stay"] }, { server: `${page.address}/` });
  await page.wait("/alive");
  const before = windows();
  act("backups");
  await pause(1500);
  if (!locked()) assert.equal(windows(), before);
  assert.deepEqual(log(), []);
});

test("after a forgotten password, a click opens the account, and another one leads to a new password", async () => {
  const page = await site();
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "password" },
        "hear",
        { kind: "forgotten", link: `${page.address}/open#BY-CLICK` },
        "hear",
        { kind: "notForgotten", text: "NEW" },
        "hear",
        { kind: "forgotten", link: `${page.address}/reset-password#OTHER` },
        "stay",
      ],
    },
    alone(page),
  );
  await page.wait("/alive");
  await pause(1000);
  assert.deepEqual(log(), [started]); // the start alone opens nothing
  act("forgotten");
  await page.wait("/seen/open%23BY-CLICK");
  assert.deepEqual(log(), [started, '{"kind":"openAccount"}']);
  await until("only the workspace is left", () => windows() === 1 || locked());
  act("forgotten");
  await page.wait("/seen/reset-password%23OTHER");
  assert.deepEqual(log().slice(2), [
    '{"kind":"openAccount"}',
    '{"kind":"newPassword"}',
  ]);
  for (const file of ["settings.json", "app.log"])
    assert.ok(!/BY-CLICK|OTHER/.test(read(file).join()), file);
});

test("the app helps only an account with a password, on a server that it started", async () => {
  const page = await site();
  const link = (code) => ({
    kind: "forgotten",
    link: `${page.address}/open#${code}`,
  });
  await begin(
    {
      local: [
        { kind: "ready", address: page.address, account: "name" },
        "hear",
        { kind: "signIn", link: `${page.address}/open#BACK` },
        link("NOBODY-ASKED"),
        "until the link",
        { kind: "account", account: "password" },
        "hear",
        { kind: "forgotten", link: "http://127.0.0.1:9/open#ELSEWHERE" },
        "stay",
      ],
    },
    alone(page),
  );
  await page.wait("/seen/open%23BACK");
  act("forgotten");
  await pause(1500);
  assert.deepEqual(log(), [started, '{"kind":"signIn"}']);
  writeFileSync(join(folder, "local.end"), "");
  await pause(500);
  act("forgotten");
  await until("the click", () => log().length > 2);
  assert.equal(log().at(-1), '{"kind":"openAccount"}');
  await pause(1500);
  assert.ok(!page.visits.some((visit) => /NOBODY|ELSEWHERE/.test(visit)));

  // Somebody else started this one, so whoever may help is there, not here.
  await begin(
    {
      local: [
        { kind: "running", address: page.address, account: "password" },
        "stay",
      ],
    },
    alone(page),
  );
  const seen = page.visits.length;
  await until("the page", () => page.visits.length > seen + 3);
  act("forgotten");
  await pause(1500);
  assert.deepEqual(log(), [started]);

  await begin({ local: ["stay"] }, { server: `${page.address}/` });
  await pause(1500);
  act("forgotten");
  await pause(1500);
  assert.deepEqual(log(), []);
});
