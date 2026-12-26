// Uses the runner on a Linux computer in the way of a person who reaches it only over SSH, with a real project, real
// copies and a real disk, but only a pretend agent. .github/workflows/runner-linux.yml starts it, after it has put
// "workngn-runner" and a pretend "claude" into /usr/local/bin. It needs sudo, an SSH server and TEST_DATABASE_URL.
// It creates a user and a disk, and leaves both, so it runs only on a computer that is thrown away afterwards.
// Usage: node scripts/try-runner-linux.mjs <the server's program> <btrfs, ext4 or xfs>
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdtempSync, writeFileSync } from "node:fs";
import { setTimeout as sleep } from "node:timers/promises";

const [program, disk] = process.argv.slice(2);
assert.equal(process.env.THROWN_AWAY, "yes", "this changes the computer, so set THROWN_AWAY=yes only where nobody needs it");
const own = mkdtempSync("/var/tmp/try-runner-");
const home = "/home/rin";
const site = "http://127.0.0.1:18080";
const root = (...words) => execFileSync("sudo", words, { encoding: "utf8" });
const asRin = (command) => root("-u", "rin", "-H", "bash", "-c", command);

async function until(what, look, seconds = 60) {
  for (const end = Date.now() + seconds * 1000; Date.now() < end; await sleep(200)) {
    const found = await look();
    if (found) return found;
  }
  assert.fail(`${seconds} seconds, and still not: ${what}`);
}
const done = (what) => console.log(`✓ ${what}`);

// Somebody's window with an SSH connection to the computer. It has a real terminal.
const windows = new Set();
function window(command) {
  const ssh = ["-F", "none", "-tt", "-i", `${own}/key`, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR"];
  const it = spawn("ssh", [...ssh, "rin@127.0.0.1", command]);
  windows.add(it);
  let text = "";
  for (const from of [it.stdout, it.stderr]) from.on("data", (data) => (text += data));
  const ended = new Promise((end) => it.once("close", (code) => (windows.delete(it), end(code))));
  return {
    ended,
    shows: (words) => until(`the terminal shows ${words}, but only:\n${text}`, () => text.match(words)).catch(() => assert.fail(`"${command}" never shows ${words}:\n${text}`)),
    type: (words) => it.stdin.write(`${words}\r`),
    text: () => text,
    close: () => (it.kill("SIGKILL"), ended), // the connection is gone at once
  };
}

// One command from start to end. It says yes to the question that the runner asks.
async function command(words, code = 0) {
  const one = window(`workngn-runner ${words}`);
  one.shows(/Type yes/).then(() => one.type("yes"), () => {});
  assert.equal(await Promise.race([one.ended, sleep(60_000)]), code, `"${words}" ended badly:\n${one.text()}`);
  return one.text();
}

// Ana's browser, on another computer.
let cookie = "";
async function ask(method, path, body) {
  const answer = await fetch(`${site}/api/v1${path}`, {
    method, body: body && JSON.stringify(body),
    headers: { origin: site, cookie, ...(body && { "content-type": "application/json" }) },
  });
  cookie = answer.headers.getSetCookie()[0]?.split(";")[0] ?? cookie;
  const text = await answer.text();
  assert.ok(answer.ok, `${method} ${path}: ${answer.status} ${text}`);
  return text && JSON.parse(text);
}

const left = () => {
  const all = root("bash", "-c", "ps -u rin -o pid=,args= || true").split("\n");
  return all.filter((line) => /workngn-runner|claude|notes\.mjs/.test(line)).join("\n");
};
const nothingLeft = () => until("every program of the runner has ended", () => !left(), 30).catch(() => assert.fail(`These programs are left:\n${left()}`));

function prepare() {
  root("truncate", "-s", "1G", "/var/rin.disk");
  root(`mkfs.${disk}`, "-q", "/var/rin.disk");
  root("mkdir", "-p", home);
  root("mount", "-o", "loop", "/var/rin.disk", home);
  root("useradd", "--no-create-home", "--home-dir", home, "--shell", "/bin/bash", "rin");
  root("chown", "rin:rin", home);
  root("chmod", "700", home);
  root("install", "-m", "755", process.execPath, "/usr/local/lib/node-of-rin");
  // Every login gets what is in this file, also over SSH. On GitHub, it names folders of GitHub's own user, so it becomes
  // the one of a fresh Ubuntu.
  writeFileSync(`${own}/environment`, 'PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/usr/games:/usr/local/games:/snap/bin"\n');
  root("install", "-m", "644", `${own}/environment`, "/etc/environment");
  execFileSync("ssh-keygen", ["-q", "-t", "ed25519", "-N", "", "-f", `${own}/key`]);
  root("install", "-d", "-m", "700", "-o", "rin", "-g", "rin", `${home}/.ssh`);
  root("install", "-m", "600", "-o", "rin", "-g", "rin", `${own}/key.pub`, `${home}/.ssh/authorized_keys`);
  // A program that agents can use as a tool.
  writeFileSync(`${own}/notes.mjs`, `
import { createInterface } from "node:readline";
const tools = [{ name: "read_notes", description: "The notes", inputSchema: { type: "object", properties: {} } }];
for await (const line of createInterface({ input: process.stdin })) {
  const { id, method } = JSON.parse(line);
  const result = method === "tools/list" ? { tools } : method === "tools/call" ? { content: [{ type: "text", text: "Buy tea" }] } : { supportedVersions: ["2026-07-28"] };
  console.log(JSON.stringify({ jsonrpc: "2.0", id, result }));
}
setInterval(() => {}, 1000); // it doesn't end by itself, so somebody has to end it
`);
  root("install", "-m", "644", `${own}/notes.mjs`, "/usr/local/lib/notes.mjs");
  asRin(`git init -q -b main ~/shop && cd ~/shop && git config user.name Rin && git config user.email rin@example.com &&
    mkdir src && echo 'Pay once' >src/pay.txt && ln -s src/pay.txt link && echo 'echo hi' >run.sh && chmod +x run.sh && git add . && git commit -qm First`);
}

let server;
async function serve() {
  const env = { ...process.env, DATABASE_URL: process.env.TEST_DATABASE_URL, LISTEN_ADDR: "127.0.0.1:18080", FILES_FOLDER: `${own}/files` };
  execFileSync(program, ["migrate"], { env, stdio: "ignore" });
  let log = "";
  server = spawn(program, ["serve"], { env });
  server.stderr.on("data", (data) => (log += data));
  return until("the server has started", () => log.includes("Listening on") && log.match(/Setup code [^:]*: (\w+)/)?.[1]);
}

async function walk() {
  const setupCode = await serve();
  prepare();
  const login = window("env");
  await login.ended;
  assert.match(login.text(), /HOME=\/home\/rin/);
  const strange = login.text().split(/\r?\n/).filter((line) => /GITHUB|RUNNER|XDG_CONFIG|\/home\/(?!rin)/.test(line));
  assert.deepEqual(strange, [], "the person's login has something from GitHub");
  console.log(`The home folder is on ${execFileSync("findmnt", ["-no", "FSTYPE", home], { encoding: "utf8" }).trim()}.`);
  await ask("POST", "/accounts", { name: "Ana", email: "ana@example.com", password: "a few random words", setupCode });
  const space = `/workspaces/${(await ask("POST", "/workspaces", { name: "Acme" })).id}`;
  const channel = await ask("POST", `${space}/channels`, { name: "shop" });
  const project = await ask("POST", `${space}/projects`, { id: randomUUID(), name: "Shop", prefix: "SHOP", homeChannelId: channel.id });

  let runner = window(`workngn-runner connect ${site}`);
  const [code] = await runner.shows(/[A-Z]{4}-[A-Z]{4}/);
  await ask("POST", `${space}/pairings/claim`, { code });
  await runner.shows(/Type yes/);
  assert.match(runner.text(), /ana@example\.com/, "it doesn't say whose account it is");
  runner.type("yes");
  const computer = async () => (await ask("GET", `${space}/computers`)).computers[0];
  const is = (status) => until(`the computer is ${status}`, async () => (await computer())?.status === status);
  await is("online");
  done("connect works in an SSH terminal, with a browser on another computer");

  assert.match(await command("check"), /are installed/);
  assert.match(await command("copies"), /There are no copies/);
  done("check finds everything, and copies lists nothing");
  assert.match(await command("allow SHOP ~/shop"), /Allowed\./);
  assert.match(await command("tools add Notes /usr/local/lib/node-of-rin /usr/local/lib/notes.mjs"), /Added\./);
  await command("tools set Notes read_notes allowed");
  assert.doesNotMatch(left(), /notes\.mjs/, "the tool still runs after it was added");
  done("allow accepts the project, and a tool starts and ends");

  await runner.close();
  await is("offline");
  await nothingLeft();
  // As near to a restart as a computer of GitHub comes: every program of the person is gone, and the disk was away.
  async function restart() {
    root("bash", "-c", "pkill -KILL -u rin; for i in $(seq 50); do pgrep -u rin >/dev/null || break; sleep 0.2; done");
    await until("the disk is free", () => { try { root("umount", home); return true; } catch { return false; } });
    root("mount", "-o", "loop", "/var/rin.disk", home);
  }
  async function start() {
    runner = window("workngn-runner run");
    await runner.shows(/Online\./);
    await is("online");
  }
  await restart();
  await start();
  assert.match(await command("folders"), /shop/);
  assert.match(await command("tools"), /Notes/);
  done("after its programs ended and the disk came back, run is online, and folders and tools are there");

  const agent = await ask("POST", `${space}/agents`, { id: randomUUID(), name: "Claude", instructions: "", computerId: (await computer()).id });
  const { tools } = await until("the page knows the tool", async () => {
    const list = await ask("GET", `${space}/agents/${agent.id}/tools`);
    return list.tools.length && list;
  });
  await ask("PUT", `${space}/agents/${agent.id}/tools/${tools[0].id}`, { on: true });
  const ticket = `${space}/tickets/${(await ask("POST", `${space}/projects/${project.id}/tickets`, { id: randomUUID(), title: "Paying fails", status: "backlog" })).id}`;
  const newest = async () => (await ask("GET", `${ticket}/runs`)).runs[0];
  async function begin(continues = "") {
    const { start } = await ask("GET", `${ticket}/run-preview?agentId=${agent.id}&continues=${continues}`);
    await ask("PATCH", ticket, { status: "todo", agentId: agent.id, start });
    await until("the agent has changed a file", async () => {
      const run = await newest();
      assert.ok(["waiting", "working"].includes(run.state), `the run is ${run.state}: ${run.reason} ${run.detail}\n${runner.text()}`);
      return run.state === "working" && asRin("find ~/workbench-runs -name retry.txt").trim();
    });
  }
  let uses = 0;
  async function useNotes() {
    const file = `${home}/agent-uses-${++uses}`;
    asRin(`printf %s '{"name":"notes_read_notes","arguments":{}}' >${file}-new && mv ${file}-new ${file}`);
    await until("the agent has used the tool", () => asRin(`cat ${file}-answer 2>/dev/null || true`).includes("Buy tea"));
    assert.match(left(), /notes\.mjs/, "the tool doesn't run, so this can't show that it ends");
  }
  const saved = (number) => until(`the work of run ${number} is on a branch`, () => asRin("cd ~/shop && git log --all --format=%H -- retry.txt").trim());

  await begin();
  await useNotes();
  await runner.close();
  await nothingLeft();
  await is("offline");
  await saved(1);
  const { state } = await newest();
  assert.equal(state, "stopped", "the runner didn't end well");
  done("the SSH connection closed while an agent worked: its work is saved, and no program is left");

  await start();
  await begin((await newest()).id);
  await useNotes();
  await restart(); // a power cut
  await is("offline");
  await start();
  await until("the run counts as interrupted", async () => (await newest()).state === "interrupted");
  await nothingBut("workngn-runner run");
  done("the power went while an agent worked: the next start clears up");

  await begin((await newest()).id);
  asRin("touch ~/agent-may-finish");
  await until("the agent has finished", async () => (await newest()).state === "finished");
  assert.equal(asRin("cd ~/shop && git status --porcelain && git log --format=%s main").trim(), "First", "the person's own files changed");
  assert.match(asRin("cd ~/shop && git log --all --format=%H -- retry.txt"), /\w{40}/);
  done("the third try goes on and finishes, and the person's own files are as before");
  assert.doesNotMatch(await command("copies"), /Couldn't/);

  runner.type("\x03");
  assert.equal(await Promise.race([runner.ended, sleep(30_000)]), 0, `Ctrl+C:\n${runner.text()}`);
  await nothingLeft();
  done("Ctrl+C ends the runner and everything it started");

  async function nothingBut(words) {
    await until(`only "${words}" is left`, () => left().split("\n").every((line) => line.includes(words)), 30);
  }
}

try {
  await walk();
} finally {
  for (const it of windows) it.kill("SIGKILL");
  server?.kill();
}
