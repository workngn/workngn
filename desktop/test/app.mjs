// Starts and stops the test app, and plays its server. Shared by the tests next to it.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { createServer } from "node:http";
import { homedir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

export const app = fileURLToPath(
  new URL("../target/release/bundle/macos/Workngn Test.app", import.meta.url),
);
export const program = join(app, "Contents/MacOS/workngn");
export const name = "ai.workngn.desktop-test"; // never the real app's name
export const folder = join(homedir(), "Library/Application Support", name);
export const settings = join(folder, "settings.json");
export const pause = (ms) => new Promise((done) => setTimeout(done, ms));

/** The numbers of the running test apps. Compares the whole path of the program, because the tests end what they
 * find here, and a search for a piece of text could find programs of others. */
export function running() {
  return execFileSync("ps", ["-axo", "pid=,comm="], { encoding: "utf8" })
    .split("\n")
    .map((line) => /^\s*(\d+)\s+(.*)$/.exec(line))
    .filter((found) => found?.[2] === program)
    .map((found) => Number(found[1]));
}
export async function stop() {
  quit();
  // The app itself waits up to 3 seconds for the runner, and a busy computer needs longer.
  for (let i = 0; i < 300 && running().length; i++) await pause(50);
  assert.equal(running().length, 0, "the app is still running");
  // Otherwise, the next test would count the windows of this app.
  for (let i = 0; i < 100 && seen.windows > 0; i++) await pause(50);
}
/** Quits it like the menu does. When it is killed, a sign-in of the last 2 seconds can get lost. */
export function quit() {
  for (const id of running())
    execFileSync("osascript", [
      "-l",
      "JavaScript",
      "-e",
      `ObjC.import("AppKit"); $.NSRunningApplication.runningApplicationWithProcessIdentifier(${id}).terminate`,
    ]);
}
/** Closes the workspace's window, as its red button does. See src/quiet.rs. */
export const close = () => writeFileSync(join(folder, "close"), "");

/** Starts the app with this server remembered, behind the other windows. */
export async function open(server) {
  await stop();
  mkdirSync(folder, { recursive: true });
  writeFileSync(settings, JSON.stringify({ server }));
  execFileSync("open", ["-n", "-g", app]);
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
    } = answer(request.url, request) ?? { status: 404 };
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
const seen = { looks: 0, nobody: 0, windows: 0, most: 0, wrong: "" };
let watcher;
/** How many windows of the test app are open. Nobody can see them. */
export const windows = () => seen.windows;

function watch() {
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
  watcher.kill();
  assert.equal(seen.wrong, "", "the test app came to the front or was seen");
  // Otherwise, the watcher itself may be blind.
  assert.ok(seen.looks > 20 && seen.most > 0, JSON.stringify(seen));
  assert.ok(seen.nobody < seen.looks / 2, JSON.stringify(seen));
}

/** Call it before the first test. */
export async function prepare() {
  const plist = readFileSync(join(app, "Contents/Info.plist"), "utf8");
  assert.match(
    plist,
    /LSBackgroundOnly/,
    "This test app would come to the front. Build the quiet one: desktop/build.sh attack",
  );
  await cleanUp(); // an earlier run that was cut off leaves its files behind
  watch();
}
/** Call it after the last test. */
export async function finish() {
  await cleanUp();
  stopWatching();
}
export async function cleanUp() {
  await stop();
  for (const server of servers) {
    server.closeAllConnections();
    server.close();
  }
  rmSync(folder, { recursive: true, force: true });
}

if (!existsSync(program))
  throw new Error("Build the test app first: desktop/build.sh attack");
