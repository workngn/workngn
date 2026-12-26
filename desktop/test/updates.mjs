// Updates a copy of the test app, with a key that build.sh made for this one build, and offers it files that it must
// refuse. The server is on this computer. Usage: desktop/check.sh
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import {
  chmodSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  realpathSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import { after, before, test as everywhere } from "node:test";
import { fileURLToPath } from "node:url";
import { pack } from "../pack-update.mjs";
import { check, fits, made, news, sign } from "../update.mjs";
import {
  act,
  app,
  finish,
  folder,
  health,
  mac,
  open,
  pause,
  prepare,
  quit,
  running,
  serve,
  settings,
  stop,
  use,
} from "./app.mjs";

const keys = fileURLToPath(new URL("../target/test-key/", import.meta.url));
const secret = join(keys, "key");
const publicKey = readFileSync(join(keys, "key.pub"), "utf8").trim();
const work = realpathSync(mkdtempSync(join(tmpdir(), "workngn-updates-")));
const copy = join(work, "place/Workngn Test.app");
const mark = (app) => join(app, "Contents/Resources/new.txt");
const isNew = (app = copy) => existsSync(mark(app));
const whole = (app = copy) =>
  execFileSync("codesign", ["--verify", "--deep", "--strict", app]);
const plain = ["-p", ""];
/** Only the Mac's app replaces itself. */
const test = (what, how) => everywhere(what, { skip: !mac }, how);
const built = app; // use() changes the other one

/** Lays a fresh copy of the test app at this place. */
function lay(app = copy) {
  rmSync(app, { recursive: true, force: true });
  mkdirSync(join(app, ".."), { recursive: true });
  execFileSync("cp", ["-R", built, app]);
  use(app);
}

/** An app with another number, packed and signed. */
function make(version, key = secret, signed = version) {
  const app = join(work, `made-${version}`, "Workngn Test.app");
  if (!existsSync(app)) {
    mkdirSync(join(app, ".."), { recursive: true });
    execFileSync("cp", ["-R", built, app]);
    writeFileSync(mark(app), version);
    execFileSync("/usr/libexec/PlistBuddy", [
      "-c",
      `Set :CFBundleShortVersionString ${version}`,
      join(app, "Contents/Info.plist"),
    ]);
    execFileSync("codesign", ["-s", "-", "--force", app], { stdio: "ignore" });
  }
  const { file, target } = pack(app, join(work, "packed"));
  const signature = sign(file, key, signed, plain);
  return { version, target, bytes: readFileSync(file), signature, file };
}

/** The same file with another name, signed again. */
function renamed(update, change) {
  const file = join(work, change(basename(update.file)));
  writeFileSync(file, update.bytes);
  return { ...update, signature: sign(file, secret, update.version, plain) };
}

/** What the website offers right now. */
let offer = null;
let site;
/** What our key says about a version. */
const known = {};
const says = (version, system = "13.0", key = secret) =>
  (known[version + system + key] ??= news(
    version,
    system,
    work,
    key,
    plain,
  ).signature);
const announce = ({ version, target, signature, notes }) => ({
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({
    version,
    notes: notes ?? says(version),
    platforms: { [target]: { url: `${site.address}/file`, signature } },
  }),
});
const visits = (path) => site.visits.filter((v) => v.path === path).length;
async function until(what, check, limit = 30_000) {
  for (const end = Date.now() + limit; Date.now() < end; await pause(50))
    if (check()) return;
  assert.fail(`never happened: ${what}`);
}
/** Starts the app with this offer, and waits until it has had the time to take it. */
async function begin(offered, { plan, address, more } = {}) {
  await stop();
  await pause(200); // a request of the app that has just ended can still arrive
  offer = offered;
  site.visits.length = 0;
  mkdirSync(folder, { recursive: true });
  writeFileSync(join(folder, "updates"), address ?? `${site.address}/new`);
  rmSync(join(folder, "runner.json"), { force: true });
  if (plan) writeFileSync(join(folder, "runner.json"), JSON.stringify(plan));
  await open(site.address, more);
  await until("the app opens", () => visits("/") > 0);
}
const state = () => readFileSync(join(folder, "state"), "utf8");
/** The person clicks on "Restart to update", and the app is there again. */
async function agree() {
  const [old] = running();
  offer = null;
  act("update");
  await until("the restart", () => running().some((id) => id !== old));
  await until("one app", () => running().length === 1);
  await stop();
}
async function taken() {
  await until("the download", () => visits("/file") > 0);
  await pause(1500);
}

before(async () => {
  await prepare();
  site = await serve((path) => {
    if (path === "/api/v1/health") return health;
    if (path === "/new")
      return offer?.list ?? (offer ? announce(offer) : { status: 404 });
    if (path === "/moved") return announce(offer);
    if (path === "/file") return { headers: offer.headers, body: offer.bytes };
    return { body: "<!doctype html><body>workspace" };
  });
});
after(async () => {
  await finish();
  rmSync(work, { recursive: true, force: true });
});

test("nothing is installed before the person says so", async () => {
  lay();
  const update = make("0.2.0");
  assert.ok(fits(update.file, update.signature, publicKey, "0.2.0"));
  assert.ok(!fits(update.file, update.signature, publicKey, "0.3.0"));
  await begin(update);
  await taken();
  assert.equal(running().length, 1);
  await stop();
  assert.equal(isNew(), false); // quitting isn't a yes
  await pause(1500);
  assert.equal(running().length, 0);
  await begin(update);
  await taken();
  await agree();
  assert.equal(isNew(), true);
  whole();
  await begin(null); // the new one opens
  await stop();
});

test("the button restarts into the new version", async () => {
  lay();
  await begin(make("0.2.1")); // test/clicks.js clicks on this one
  await taken();
  const [old] = running();
  offer = null;
  act("show");
  await until("the restart", () => running().some((id) => id !== old));
  await until("one app", () => running().length === 1);
  assert.equal(isNew(), true);
  whole();
  await stop();
});

test("it refuses every file that isn't exactly what our key has signed", async () => {
  lay();
  const good = make("0.3.0");
  const other = join(work, "other");
  execFileSync(
    process.execPath,
    [
      fileURLToPath(
        new URL(
          "../tool/node_modules/@tauri-apps/cli/tauri.js",
          import.meta.url,
        ),
      ),
      ...["signer", "generate", "--ci", ...plain, "-w", other],
    ],
    { stdio: "ignore" },
  );
  const changed = Buffer.from(good.bytes);
  changed[changed.length >> 1] ^= 1;
  const bad = {
    "signed by another key": make("0.3.0", other),
    "one bit is different": { ...good, bytes: changed },
    "only a half": { ...good, bytes: good.bytes.subarray(0, 100_000) },
    "an old version under a new number": {
      ...renamed(make("0.0.9"), (name) => name.replace("0.0.9", "0.9.0")),
      version: "0.9.0",
    },
    "a signature without a version": make("0.3.0", secret, null),
    "no signature": { ...good, signature: "" },
    "for the other kind of Mac": renamed(good, (name) =>
      name.includes("apple")
        ? name.replace("apple", "intel")
        : name.replace("intel", "apple"),
    ),
    "for a newer macOS": renamed(good, (name) =>
      name.replace(/macos[\d.]+\.app/, "macos99.0.app"),
    ),
    "an old version": make("0.0.9"),
    "the version that runs": make("0.1.0"),
  };
  await begin(null);
  const [own] = running();
  for (const [what, offered] of Object.entries(bad)) {
    offer = offered;
    site.visits.length = 0;
    act("look");
    await until(`it looks: ${what}`, () => visits("/new") > 0);
    const unseen =
      !offered.signature ||
      /^(an old version|the version that runs|for .*)$/.test(what);
    if (!unseen)
      await until(`it downloads: ${what}`, () => visits("/file") > 0);
    await pause(1500);
    if (unseen) assert.equal(visits("/file"), 0, what);
    act("update"); // would restart, if one were ready
    await pause(1000);
    assert.deepEqual(running(), [own], what);
    assert.equal(isNew(), false, what);
  }
  await stop();
  assert.equal(isNew(), false);
  whole();
});

test("it never takes a trial version, also with the right key", async () => {
  for (const version of ["0.2.0-beta.1", "0.2.0-canary.812", "0.2.0-rc.1"]) {
    lay();
    await begin(make(version));
    await until("the look", () => visits("/new") > 0);
    await pause(1500);
    assert.equal(visits("/file"), 0, version);
    assert.equal(state(), "newest", version);
    act("update");
    await pause(1000);
    await stop();
    assert.ok(!isNew(), version);
  }
});

test("it speaks of a version that it can't install only if our key says so", async () => {
  lay();
  const good = make("0.2.0");
  const other = join(work, "other");
  const newer = renamed(good, (name) =>
    name.replace(/macos[\d.]+\.app/, "macos99.0.app"),
  );
  const cases = [
    ["byhand", { ...newer, notes: says("0.2.0", "99.0") }],
    ["refused", newer], // the file claims more than our key
    ["refused", { ...newer, notes: "" }],
    ["refused", { ...newer, notes: says("0.2.0", "99.0", other) }],
    ["refused", { ...newer, notes: says("0.3.0", "99.0") }],
    ["nonews", { ...good, target: "darwin-other", version: "99.0.0" }],
  ];
  await begin(null);
  for (const [i, [expected, offered]] of cases.entries()) {
    offer = offered;
    site.visits.length = 0;
    writeFileSync(join(folder, "state"), "");
    act("look");
    await until(`case ${i} is ${expected}`, () => state() === expected);
    assert.equal(visits("/file"), 0);
  }
  await stop();
});

test("only what GitHub made and Apple's certificate signed becomes an update", () => {
  const file = join(work, "one.dmg");
  writeFileSync(file, "one");
  const sum =
    "7692c3ad3540bb803c020b3aee66cd8887123234ea0c6e7143c0add73ff431ed";
  assert.ok(made(file, `${"0".repeat(64)}  two.dmg\n${sum}  one.dmg`));
  assert.ok(!made(file, `${sum}  two.dmg`));
  assert.ok(!made(file, `${"0".repeat(64)}  one.dmg`));
  assert.ok(!made(file, ""));
  const app = join(work, "checked/Workngn.app");
  mkdirSync(join(app, ".."), { recursive: true });
  execFileSync("cp", ["-R", built, app]);
  const set = (what, to) =>
    execFileSync("/usr/libexec/PlistBuddy", [
      ...["-c", `Set :${what} ${to}`],
      join(app, "Contents/Info.plist"),
    ]);
  assert.throws(() => check(app, publicKey), /isn't the real app/);
  set("CFBundleIdentifier", "ai.workngn.desktop");
  set("CFBundleShortVersionString", "0.2.0-rc.1");
  assert.throws(() => check(app, publicKey), /no trial/);
  set("CFBundleShortVersionString", "0.2.0");
  assert.throws(() => check(app, "another key"), /without this key/);
  execFileSync("codesign", ["-s", "-", "--force", app], { stdio: "ignore" });
  assert.throws(() => check(app, publicKey), /certificate from Apple/);
});

everywhere(
  "a missing list, or something that isn't one, is no news",
  async () => {
    if (mac) lay();
    const json = { "Content-Type": "application/json" };
    const page = "<!doctype html><h1>Something went wrong</h1>";
    const lists = {
      "no file": { status: 404 },
      "an error": { status: 500, body: page },
      "a page instead": { body: page },
      "a page that says it is a list": { headers: json, body: page },
      "nothing in it": { headers: json, body: "" },
      "another form": { headers: json, body: '{"version":7,"platforms":[]}' },
      "a strange version": {
        headers: json,
        body: '{"version":"newest","platforms":{}}',
      },
    };
    await begin(null);
    const own = running();
    for (const [what, list] of Object.entries(lists)) {
      offer = { list };
      site.visits.length = 0;
      writeFileSync(join(folder, "state"), "");
      act("look");
      await until(`it looks: ${what}`, () => visits("/new") > 0);
      await until(`no news: ${what}`, () => state() === "nonews");
      assert.equal(visits("/file"), 0, what);
      assert.deepEqual(running(), own, what);
    }
    await stop();
  },
);

// The address in a beta and in a canary only sends them on, to a list that a job on GitHub writes. Here, everything is
// http. The real app refuses that also on the way: https_only in src/updates.rs.
test("it follows a list that has moved", async () => {
  lay();
  await begin({
    ...make("0.2.0"),
    list: { status: 302, headers: { Location: "/moved" } },
  });
  await taken();
  assert.equal(visits("/moved"), 1);
  await agree();
  assert.equal(isNew(), true);
});

test("without a connection the app goes on, and finds the update later", async () => {
  lay();
  await begin(make("0.2.0"), { address: "http://127.0.0.1:9/new" });
  await pause(1500);
  assert.equal(running().length, 1);
  assert.equal(visits("/new"), 0);
  writeFileSync(join(folder, "updates"), `${site.address}/new`);
  act("look");
  await taken();
  await agree();
  assert.equal(isNew(), true);
});

test("a run is never interrupted", async () => {
  lay();
  const connected = [{ kind: "status", connected: true, server: site.address }];
  const works = (...run) => ({ plan: { status: connected, run } });
  const online = { kind: "online" };
  // The ticket's name makes test/clicks.js say yes to stopping the agent.
  const busy = { kind: "work", tickets: ["YES-1"] };
  await begin(make("0.2.0"), works(online, busy, "stay"));
  await taken();
  const [own] = running();
  act("update");
  await pause(1500);
  assert.deepEqual(running(), [own]); // the entry does nothing now
  quit();
  await until("the end", () => running().length === 0);
  assert.equal(isNew(), false); // next time

  // Another runner has the computer, and may be saving an agent's work.
  const elsewhere = { kind: "ended", reason: "alreadyOpen", text: "Open." };
  await begin(make("0.2.0"), works(elsewhere));
  await taken();
  await agree();
  assert.equal(isNew(), false);

  await begin(make("0.2.0"), works(online, "stay"));
  await taken();
  await agree();
  assert.equal(isNew(), true); // an idle runner stops first
});

test("it doesn't look by itself when the person doesn't want that", async () => {
  lay();
  await begin(make("0.2.0"), { more: { updates: false } });
  await pause(2000);
  assert.equal(visits("/new"), 0);
  act("look"); // "Look now" still works
  await taken();
  await agree();
  assert.equal(isNew(), true);
});

test("where it may not write, it says so and downloads nothing", async () => {
  lay();
  chmodSync(join(copy, ".."), 0o555);
  try {
    await begin(make("0.2.0"));
    await until("it looks", () => visits("/new") > 0);
    await pause(1500);
    assert.equal(visits("/file"), 0);
    assert.equal(state(), "byhand");
    await stop();
    assert.equal(isNew(), false);
  } finally {
    chmodSync(join(copy, ".."), 0o755);
  }
});

test("a full disk keeps the app as it was, and it doesn't try again and again", async () => {
  const disk = join(work, "disk");
  mkdirSync(disk);
  const image = join(work, "small.dmg");
  const quiet = { stdio: "ignore" };
  const size = ["-size", "60m", "-fs", "APFS", "-volname", "Small"];
  execFileSync("hdiutil", ["create", ...size, image], quiet);
  const mount = ["attach", "-nobrowse", "-noautoopen", "-mountpoint", disk];
  execFileSync("hdiutil", [...mount, image], quiet);
  const app = join(disk, "Workngn Test.app");
  try {
    lay(app);
    await begin(make("0.2.0"));
    await taken();
    try {
      execFileSync("dd", ["if=/dev/zero", `of=${disk}/full`, "bs=64k"], quiet);
    } catch {} // it ends when the disk is full
    await agree();
    assert.equal(isNew(app), false);
    whole(app);
    rmSync(join(disk, "full"));
    const { stuck } = JSON.parse(readFileSync(settings, "utf8"));
    assert.equal(stuck, "0.2.0");
    await begin(make("0.2.0"), { more: { stuck } });
    await until("it looks", () => visits("/new") > 0);
    await pause(1500);
    assert.equal(visits("/file"), 0);
  } finally {
    await stop();
    const eject = fileURLToPath(new URL("../eject.sh", import.meta.url));
    execFileSync(eject, [disk], { stdio: "inherit" });
  }
});

everywhere(
  "on Linux and Windows it looks, and downloads nothing",
  { skip: mac },
  async () => {
    const other = { target: "darwin-aarch64", signature: "x", bytes: "" };
    for (const [notes, expected] of [
      [says("0.2.0"), "byhand"],
      ["", "nonews"],
      [says("0.0.9"), "nonews"],
    ]) {
      await begin({ ...other, version: "0.2.0", notes });
      await until("it looks", () => visits("/new") > 0);
      await pause(1500);
      assert.equal(state(), expected);
      act("update"); // shows the page with the link
      await pause(1000);
      assert.equal(running().length, 1);
      assert.equal(visits("/file"), 0);
    }
  },
);
