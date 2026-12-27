// Starts and stops the test app, and plays its server. Shared by the tests next to it.
import assert from "node:assert/strict";
import { execFile, execFileSync, spawn } from "node:child_process";
import {
  appendFileSync,
  closeSync,
  existsSync,
  mkdirSync,
  openSync,
  readdirSync,
  readFileSync,
  readlinkSync,
  renameSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { createServer } from "node:http";
import { homedir, userInfo } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

/** On Linux, the tests start the program itself, on a screen that exists only in memory. See check.sh. */
export const linux = process.platform === "linux";
export const mac = process.platform === "darwin";
/** On Windows too, but there everybody sees them. So only a computer that nobody uses runs them. */
export const pc = process.platform === "win32";
const built =
  process.env.CARGO_TARGET_DIR ??
  fileURLToPath(new URL("../target", import.meta.url));
export let app = join(built, "release/bundle/macos/Workngn Test.app");
export let program = mac
  ? join(app, "Contents/MacOS/workngn")
  : join(built, pc ? "release/workngn.exe" : "release/workngn");
/** From now on, the tests start this copy of the Mac's app. */
export function use(copy) {
  app = copy;
  program = join(app, "Contents/MacOS/workngn");
}
if (!existsSync(program))
  throw new Error("Build the test app first: desktop/build.sh attack");
/** Never the real app's name. Every copy of the project has one of its own, so that two can test at the same time. */
export const name = readFileSync(join(built, "test-name"), "utf8").trim();
assert.match(name, /^ai\.workngn\.desktop-test-\d+$/); // the tests delete the folders of this name
export const folder = pc
  ? join(process.env.APPDATA, name)
  : join(homedir(), linux ? ".config" : "Library/Application Support", name);
/** Where the app keeps what it can lose. */
export const caches = pc
  ? join(process.env.LOCALAPPDATA, name)
  : join(homedir(), linux ? ".cache" : "Library/Caches", name);
export const settings = join(folder, "settings.json");
export const pause = (ms) => new Promise((done) => setTimeout(done, ms));

/** The numbers of the running test apps. Compares the whole path of the program, because the tests end what they
 * find here, and a search for a piece of text could find programs of others. */
export function running() {
  if (linux)
    return readdirSync("/proc").flatMap((id) => {
      try {
        const own = /^\d+$/.test(id) && readlinkSync(`/proc/${id}/exe`);
        return own === program ? [Number(id)] : [];
      } catch {
        return []; // somebody else's, or just ended
      }
    });
  if (pc)
    return execFileSync(
      "powershell",
      [
        "-NoProfile",
        "-Command",
        'Get-Process workngn -ErrorAction SilentlyContinue | ForEach-Object { "$($_.Id) $($_.Path)" }; exit 0',
      ],
      { encoding: "utf8" },
    )
      .split(/\r?\n/)
      .map((line) => /^(\d+) (.*)$/.exec(line))
      .filter((found) => found?.[2].toLowerCase() === program.toLowerCase())
      .map((found) => Number(found[1]));
  return execFileSync("ps", ["-axo", "pid=,comm="], { encoding: "utf8" })
    .split("\n")
    .map((line) => /^\s*(\d+)\s+(.*)$/.exec(line))
    .filter((found) => found?.[2] === program)
    .map((found) => Number(found[1]));
}
export async function stop() {
  quit();
  // The app itself waits up to 3 seconds for the runner, and a busy computer needs longer.
  let asked = Date.now();
  for (let i = 0; i < 300 && running().length; i++) {
    await pause(50);
    // A busy Mac can lose the request if the app has just started. Then it runs on and never hears of it.
    if (Date.now() - asked < 5000) continue;
    quit();
    asked = Date.now();
  }
  const left = running();
  for (const id of left) process.kill(id, "SIGKILL"); // or everything after it would fail or wait too
  assert.equal(left.length, 0, `the app is still running. It says: ${words()}`);
  // Otherwise, the next test would count the windows of this app.
  for (let i = 0; i < 100 && seen.windows > 0; i++) await pause(50);
}
/** Quits it like the menu does. When it is killed, a sign-in of the last 2 seconds can get lost. */
export function quit() {
  if (!mac) {
    if (running().length) writeFileSync(join(folder, "quit"), "");
    return;
  }
  for (const id of running()) {
    const answer = execFileSync(
      "osascript",
      [
        "-l",
        "JavaScript",
        "-e",
        `ObjC.import("AppKit"); $.NSRunningApplication.runningApplicationWithProcessIdentifier(${id}).terminate`,
      ],
      { encoding: "utf8" },
    ).trim();
    // Beside the app's own words. "true" only means that the Mac has sent the request.
    if (existsSync(said))
      appendFileSync(said, `the test asked the Mac to quit ${id}: ${answer}\n`);
  }
}
/** Why a test that needs a window to go away can't run now. While the screen is locked, the Mac keeps every window. */
export const locked = () =>
  mac &&
  /"CGSSessionScreenIsLocked"\s*=\s*Yes/.test(
    execFileSync("ioreg", ["-n", "Root", "-d1"], { encoding: "utf8" }),
  ) &&
  "NOT TESTED: the screen is locked, and then no window closes";
/** Does what nobody can click in a quiet app: "close" the workspace, "look" for updates, and more. See src/quiet.rs. */
export const act = (what) => writeFileSync(join(folder, what), "");
/** On a Mac: drops the file with this path, or these words, so many points from the left and the top of the page. */
export function drop(x, y, what) {
  writeFileSync(join(folder, "drop-half"), `${x} ${y} ${what}`);
  renameSync(join(folder, "drop-half"), join(folder, "drop"));
}
/** Closes the workspace's window, as its red button does. */
export const close = () => act("close");

/** Starts the app with this server remembered, behind the other windows. */
export async function open(server, more = {}) {
  await stop();
  mkdirSync(folder, { recursive: true });
  // On Linux without a panel, closing asks something the first time. This person has answered it.
  writeFileSync(
    settings,
    JSON.stringify({ server, told: ["closed"], ...more }),
  );
  if (!mac) start();
  else {
    // The system starts it, and wouldn't know if this test has a home folder of its own.
    const out = ["--stdout", said, "--stderr", said];
    execFileSync("open", [
      "-n",
      "-g",
      "--env",
      `HOME=${homedir()}`,
      ...out,
      app,
    ]);
  }
}
// What the app says about problems, which must never be a secret.
const said = join(folder, "app.log");
/** The last of it, for a test that fails. */
export const words = () =>
  existsSync(said) ? readFileSync(said, "utf8").slice(-2000) : "nothing";
function start(...words) {
  const out = openSync(said, "a");
  spawn(program, words, {
    detached: true,
    stdio: ["ignore", out, out],
  }).unref();
  closeSync(out);
}
/** Follows a link into the app, as the system does. It also starts the app. */
export function follow(link) {
  if (!mac) start(link);
  else execFileSync("open", ["-g", "-a", app, link]);
}

/** A page that tells its server whenever the app looks at its color. */
export const countLooks = `<!doctype html><body><script>
const real = getComputedStyle;
window.getComputedStyle = (...of) => { fetch("/look"); return real(...of); };
</script>`;

const servers = [];
/** A server on this computer. `answer` decides per path, and every visit is written down. */
export async function serve(answer) {
  const visits = [];
  const server = createServer(async (request, reply) => {
    let text = "";
    for await (const part of request) text += part;
    visits.push({
      path: request.url,
      cookie: request.headers.cookie ?? "",
      text,
    });
    const {
      status = 200,
      headers = {},
      body = "",
    } = (await answer(request.url, request)) ?? { status: 404 };
    reply
      .writeHead(status, { "Content-Type": "text/html", ...headers })
      .end(body);
  });
  await new Promise((done) => server.listen(0, "127.0.0.1", done));
  servers.push(server);
  const address = `http://127.0.0.1:${server.address().port}`;
  const wait = async (path, limit = 45_000) => {
    for (const end = Date.now() + limit; Date.now() < end; await pause(50)) {
      const visit = visits.find((v) => v.path === path);
      if (visit) return visit;
    }
    assert.fail(
      `nobody asked for ${path}. Asked for: ${visits.map((v) => v.path)}`,
    );
  };
  return { address, visits, wait };
}
export const health = {
  headers: { "Content-Type": "application/json" },
  body: '{"database":"ok","version":"test"}',
};

// Whoever works at this computer must not notice the tests, see src/quiet.rs. So the tests watch that it is true.
const seen = { looks: 0, nobody: 0, windows: 0, most: 0, wrong: "", sizes: "" };
let watcher;
/** How many windows of the test app are open. Nobody can see them. */
export const windows = () => seen.windows;
/** On Windows also how large they are, which tells the app's own window from the workspace. */
export const sizes = () => seen.sizes || String(seen.windows);

/** On Linux and Windows, nobody can be disturbed. So this only counts the windows. */
function count() {
  if (pc) {
    const script = fileURLToPath(new URL("watch.ps1", import.meta.url));
    const how = ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File"];
    watcher = spawn("powershell", [...how, script, program]);
    watcher.stdout.on("data", (text) => {
      const last = String(text).trim().split(/\s+/).at(-1);
      if (last) [seen.windows, seen.sizes] = [Number.parseInt(last, 10), last];
      seen.most = Math.max(seen.most, seen.windows);
    });
    return;
  }
  watcher = setInterval(() => {
    execFile("wmctrl", ["-lp"], (_, list) => {
      const own = running().map(String);
      seen.windows = (list ?? "")
        .split("\n")
        .filter((line) => own.includes(line.split(/\s+/)[2])).length;
      seen.most = Math.max(seen.most, seen.windows);
    });
  }, 200);
}
function watch() {
  if (!mac) return count();
  watcher = spawn("osascript", [
    "-l",
    "JavaScript",
    fileURLToPath(new URL("watch.js", import.meta.url)),
    name,
  ]);
  let rest = "";
  watcher.stderr.on("data", (text) => {
    const lines = (rest + text).split("\n");
    rest = lines.pop();
    for (const line of lines) {
      const [place, open, visible] = line.split(" ");
      seen.looks++;
      seen.windows = Number(open);
      seen.most = Math.max(seen.most, seen.windows);
      if (place === "nobody") seen.nobody++;
      if (place === "behind" || place === "nobody")
        if (visible === "0") continue;
      seen.wrong ||= line;
      for (const id of running()) process.kill(id, "SIGKILL"); // at once, and the test fails
    }
  });
}
function stopWatching() {
  if (!mac) {
    if (pc) watcher.kill();
    else clearInterval(watcher);
    assert.ok(seen.most > 0, "no window was ever seen");
    return;
  }
  watcher.kill();
  assert.equal(seen.wrong, "", "the test app came to the front or was seen");
  // Otherwise, the watcher itself may be blind.
  assert.ok(seen.looks > 20 && seen.most > 0, JSON.stringify(seen));
  assert.ok(seen.nobody < seen.looks / 2, JSON.stringify(seen));
}

/** Call it before the first test. */
export async function prepare() {
  if (mac)
    assert.match(
      readFileSync(join(app, "Contents/Info.plist"), "utf8"),
      /LSBackgroundOnly/,
      "This test app would come to the front. Build the quiet one: desktop/build.sh attack",
    );
  await cleanUp(); // an earlier run that was cut off leaves its files behind
  watch();
}
/** Call it after the last test. */
export async function finish() {
  // Nobody can look into a test computer of GitHub afterwards.
  if (pc && existsSync(said)) console.log(readFileSync(said, "utf8"));
  // If the app didn't quit, the servers and the watcher end all the same. They would keep this program open for ever.
  const problem = await stop().catch((e) => e);
  await cleanUp();
  stopWatching();
  if (problem) throw problem;
}
export async function cleanUp() {
  await stop();
  for (const server of servers) {
    server.closeAllConnections();
    server.close();
  }
  // On Windows, the web engine ends a moment after the app and holds its files until then.
  const all = { recursive: true, force: true, maxRetries: 20, retryDelay: 250 };
  rmSync(folder, all);
  if (pc) rmSync(caches, all);
  // Otherwise every copy of the project would leave its own behind. The web engine doesn't care about another HOME.
  if (mac)
    for (const place of ["Caches", "HTTPStorages", "WebKit", "Preferences"])
      for (const file of [name, `${name}.plist`, `${name}.binarycookies`])
        rmSync(join(userInfo().homedir, "Library", place, file), all);
  if (linux)
    for (const place of [".local/share", ".cache"])
      rmSync(join(homedir(), place, name), { recursive: true, force: true });
}
