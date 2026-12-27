// Connects this computer with a pretend runner, see pretend/main.go. The page here behaves like ours,
// and once like a hostile one. Usage: desktop/check.sh
import assert from "node:assert/strict";
import {
  mkdirSync,
  readdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import {
  caches,
  close,
  finish,
  folder,
  health,
  linux,
  locked,
  name,
  open,
  pause,
  pc,
  prepare,
  quit,
  running,
  serve,
  stop,
  windows,
  words,
} from "./app.mjs";

before(prepare);
after(finish);

const log = () => {
  try {
    return readFileSync(join(folder, "runner.log"), "utf8").trim().split("\n");
  } catch {
    return [];
  }
};
async function until(what, check, limit = 45_000) {
  for (const end = Date.now() + limit; Date.now() < end; await pause(50))
    if (check()) return;
  assert.fail(
    `never happened: ${what}. The runner's log: ${log().join(" | ")}. The app says: ${words()}`,
  );
}
const none = [{ kind: "status", connected: false }];
const code = { kind: "code", code: "ABCD-EFGH", secondsLeft: 600 };
const question = (email) => ({
  kind: "question",
  email,
  name: "Ana",
  workspace: "Acme",
});
const connected = { kind: "connected", computer: "Mac", workspace: "Acme" };

/** Opens the app with this plan for the runner. The page does what `script` says and reports with tell(). */
async function begin(
  { connected: isConnected, workspace = "Acme", ...plan },
  script,
) {
  await stop();
  mkdirSync(folder, { recursive: true });
  rmSync(join(folder, "runner.log"), { force: true });
  const page = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : {
          body: `<!doctype html><body><script>
const ask = (request, content) => window.__TAURI_INTERNALS__.invoke(request, content).catch((e) => "refused: " + e);
const tell = (path, what) => fetch(path, { method: "POST", body: JSON.stringify(what) });
const pause = (ms) => new Promise((done) => setTimeout(done, ms));
(async () => { ${script} })();
</script>`,
        },
  );
  const status = [
    {
      kind: "status",
      connected: true,
      server: page.address,
      computer: "Mac",
      workspace,
    },
  ];
  writeFileSync(
    join(folder, "runner.json"),
    JSON.stringify({ status: isConnected ? status : none, ...plan }),
  );
  await open(page.address);
  return {
    ...page,
    told: async (path) => JSON.parse((await page.wait(path)).text),
  };
}

test("a yes in the app's own window connects this computer", async () => {
  const page = await begin(
    {
      connect: [
        code,
        question("yes@example.com"),
        "answer",
        connected,
        { kind: "online" },
        { kind: "new", x: 1 },
        "stay",
      ],
    },
    `tell("/before", await ask("about")); tell("/code", await ask("connect"));
     for (;;) { const now = await ask("about"); if (now.connected) { tell("/after", now); break; } await pause(100); }`,
  );
  assert.deepEqual(await page.told("/before"), {
    version: "0.1.0",
    connected: false,
    canConnect: true,
    links: "workngn",
    canSwitch: true,
  });
  assert.deepEqual(await page.told("/code"), {
    code: "ABCD-EFGH",
    secondsLeft: 600,
  });
  assert.equal((await page.told("/after")).connected, true);
  assert.deepEqual(log(), [
    "[status --app]",
    `[connect --app ${page.address}/]`,
    '{"kind":"answer","yes":true}',
  ]);
  await stop(); // quitting waits for the runner
  assert.deepEqual(log().slice(3), ['{"kind":"stop"}', "stopped in order"]);
});

test("a no connects nothing", async () => {
  const page = await begin(
    {
      connect: [code, question("no@example.com"), "answer", connected, "stay"],
    },
    `await ask("connect"); await pause(4000); tell("/after", await ask("about"));`,
  );
  assert.equal((await page.told("/after")).connected, false);
  assert.deepEqual(log().slice(2), ['{"kind":"answer","yes":false}']);
});

test("a page can't say yes, and can't ask without end", async () => {
  const page = await begin(
    {
      connect: [
        code,
        question("nobody@example.com"),
        "answer",
        connected,
        "stay",
      ],
    },
    `await ask("connect"); await pause(1500);
     const tries = []; for (let number = 0; number < 6; number++) tries.push(await ask("own_answer", { number, yes: true }));
     for (let i = 0; i < 8; i++) tries.push(await ask("connect"));
     tell("/tries", tries); tell("/after", await ask("about"));`,
  );
  const tries = await page.told("/tries");
  assert.equal(tries.length, 14);
  for (const result of tries.slice(0, 6))
    assert.match(result, /^refused: .*not allowed/);
  for (const result of tries.slice(6)) assert.match(result, /^refused: /);
  assert.match(tries.at(-1), /Too many tries/);
  assert.equal((await page.told("/after")).connected, false);
  assert.equal(log().length, 2, log().join(" | "));
  await stop(); // an unanswered question is not a yes
  assert.deepEqual(log().slice(2), ['{"kind":"stop"}', "stopped in order"]);
});

test("a connected computer goes online by itself, and the runner stops even if the app is killed", async () => {
  const page = await begin(
    { connected: true, run: [{ kind: "online" }, "stay"] },
    `await pause(500); tell("/now", await ask("about"));`,
  );
  assert.equal((await page.told("/now")).connected, true);
  await until("run", () => log().includes("[run --app]"));
  for (const id of running()) process.kill(id, "SIGKILL");
  await until("the end", () => log().includes("stopped in order"));
  assert.ok(log().includes("closed"));
});

test("it starts again after crashes, but not for ever, and not when it must not", async () => {
  const runs = () => log().filter((line) => line === "[run --app]").length;
  await begin(
    {
      connected: true,
      run: [
        { kind: "ended", reason: "takenOver", text: "Used somewhere else." },
      ],
    },
    "",
  );
  await until("run", () => runs() === 1);
  await pause(2500);
  assert.equal(runs(), 1);
  await begin({ connected: true, run: [{ kind: "online" }, "crash"] }, "");
  await until("five runs", () => runs() === 5, 30_000);
  await pause(2500);
  assert.equal(runs(), 5);
  assert.equal(running().length, 1);
});

const works = (ticket) => ({
  connected: true,
  run: [{ kind: "online" }, { kind: "work", tickets: [ticket] }, "stay"],
});

test("where agents can't work, the page can't connect this computer", async () => {
  const text = "Agents can't work on this system yet.";
  const page = await begin(
    { status: [{ kind: "ended", reason: "unsupported", text }] },
    `tell("/now", await ask("about"));`,
  );
  const { connected, canConnect } = await page.told("/now");
  assert.deepEqual([connected, canConnect], [false, false]);
});

test("quitting while an agent works asks first, and a no changes nothing", async () => {
  await begin(works("NO-1"), "");
  await until("run", () => log().includes("[run --app]"));
  await pause(500);
  quit();
  await pause(3000);
  assert.equal(running().length, 1);
  assert.deepEqual(log(), ["[status --app]", "[run --app]"]);
  for (const id of running()) process.kill(id, "SIGKILL");
  await until("the end", () => log().includes("stopped in order")); // or it writes into the next test's log
});

test("a yes stops the agent in order, and the app quits", async () => {
  await begin(works("YES-1"), "");
  await until("run", () => log().includes("[run --app]"));
  await pause(500);
  const asked = Date.now();
  quit();
  await pause(700);
  const still = running().length;
  // The yes counts only after a second. On a busy computer, that second can be over already.
  if (Date.now() - asked < 1000) assert.equal(still, 1);
  await until("the end", () => running().length === 0);
  assert.deepEqual(log().slice(2), ['{"kind":"stop"}', "stopped in order"]);
});

test("the app looks for the programs that agents need", async () => {
  await begin(
    {
      connected: true,
      workspace: "Setup",
      run: [{ kind: "online" }, "stay"],
      check: [
        { kind: "tools", git: "missing", claude: "ready", version: "2.1.358" },
        { kind: "ended", reason: "done", text: "Done." },
      ],
    },
    `await pause(500); await ask("connect");`, // brings up the app's own window
  );
  await until("the check", () => log().includes("[check --app]"));
});

// After choosing the keys, the workspace is what the person wants to see next. If it is hidden, it comes back.
test("the window for the keys closes, or shows a hidden workspace again", async (t) => {
  if (locked()) return t.skip(locked());
  for (const hidden of [false, true]) {
    const page = await begin(
      { connected: true, workspace: "Keys", run: [{ kind: "online" }, "stay"] },
      // It brings up the app's own window, but not again after loading once more.
      `await pause(500); if (!sessionStorage.asked) { sessionStorage.asked = 1; await ask("connect"); }`,
    );
    const loads = () => page.visits.filter((v) => v.path === "/").length;
    await until("two windows", () => windows() === 2);
    if (hidden) {
      close();
      await until("one window", () => windows() === 1);
      await until("the workspace", () => loads() === 2);
      await pause(1000);
      assert.equal(windows(), 1); // only the workspace
    } else {
      await until("one window", () => windows() === 1);
      await pause(1000);
      assert.equal(loads(), 1);
    }
  }
});

// The test app takes this folder instead of opening the system's window. See desktop/build.sh.
const chosen = "/Test/a  b/שלום/עולם";
/** A connected computer whose person opens the folders, and then does what the workspace's name says. */
const folders = (person, more = {}, script = "") =>
  begin(
    {
      connected: true,
      workspace: `Folders ${person}`,
      run: [{ kind: "online" }, "stay"],
      folders: [
        {
          kind: "folders",
          list: [
            { prefix: "WEB", project: "Website", folder: "/Test/web" },
            { prefix: "APP", project: "App", folder: "" },
          ],
        },
        { kind: "ended", reason: "done", text: "Done." },
      ],
      allow: [
        {
          kind: "folderQuestion",
          prefix: "APP",
          project: "App",
          folder: chosen,
          people: ["Bo"],
          name: "עולם",
        },
        "answer",
        { kind: "ended", reason: "done", text: "Done." },
      ],
      forbid: [{ kind: "ended", reason: "done", text: "Done." }],
      ...more,
    },
    `await pause(500); await ask("connect"); ${script}`, // brings up the app's own window
  );
const lists = () => log().filter((line) => line === "[folders --app]").length;
const answers = () => log().filter((line) => line.includes('"answer"'));

test("a yes in the app's own window allows a folder", async () => {
  await folders("yes");
  await until("the new list", () => lists() === 2);
  assert.deepEqual(
    log().filter((line) => line.startsWith("[allow")),
    [`[allow --app APP ${chosen}]`],
  );
  assert.deepEqual(answers(), ['{"kind":"answer","yes":true}']);
});

test("a no allows nothing, and leaving the question is a no", async () => {
  for (const person of ["no", "leave"]) {
    await folders(person);
    await until(`the answer of ${person}`, () => answers().length === 1);
    assert.deepEqual(answers(), ['{"kind":"answer","yes":false}']);
  }
});

test("a page can't allow a folder, and can't push the question away", async () => {
  const page = await folders(
    "nobody",
    {},
    `await pause(4000); const tries = [];
     for (let number = 0; number < 4; number++) tries.push(await ask("own_allow", { number, yes: true }));
     tries.push(await ask("connect")); tell("/tries", tries);`,
  );
  const tries = await page.told("/tries");
  for (const result of tries.slice(0, 4))
    assert.match(result, /^refused: .*not allowed/);
  assert.match(tries[4], /^refused: /);
  await pause(500);
  assert.ok(log().some((line) => line.startsWith("[allow")));
  assert.deepEqual(answers(), []); // still open
});

test("a path that is too long to show is refused without a question", async () => {
  await folders("yes", {
    allow: [
      { kind: "folderQuestion", prefix: "APP", folder: "/long".repeat(300) },
      "answer",
    ],
  });
  await until("the answer", () => answers().length === 1);
  assert.deepEqual(answers(), ['{"kind":"answer","yes":false}']);
});

test("a folder is removed after a second click", async () => {
  await folders("remove");
  await until("the new list", () => lists() === 2);
  assert.ok(log().includes("[forbid --app WEB]"));
});

const given = {
  kind: "rules",
  prefix: "WEB",
  project: "Website",
  suggested: true,
  rules: { from: "main", commands: "go test *" },
};
/** The rules of a project, up to the question that names the risks. */
const rules = (person, value = "go vet *", script = "") =>
  folders(
    `rules ${person}`,
    {
      rules: [
        given,
        "hear",
        {
          kind: "rulesQuestion",
          lines: [{ name: "Commands", value, risk: "A risk" }],
          risks: ["It always counts"],
        },
        "answer",
        { kind: "ended", reason: "done", text: "Done." },
      ],
    },
    script,
  );

test("rules are saved only after a yes below their risks", async () => {
  await rules("save");
  await until("the new list", () => lists() === 2);
  assert.ok(log().includes("[rules --app WEB]"));
  const typed = log().filter((line) => line.includes('"kind":"rules"'));
  assert.deepEqual(
    typed.map((line) => JSON.parse(line).rules),
    [
      {
        from: "main",
        prepare: "",
        commands: "go vet *",
        read: "",
        websites: "",
        show: false,
        approve: false,
        openCode: false,
        codex: false,
        kimi: false,
      },
    ],
  );
  assert.deepEqual(answers(), ['{"kind":"answer","yes":true}']);
});

test("leaving the rules, or rules that can't be shown in full, save nothing", async () => {
  await rules("go");
  await until("the end", () => log().includes("stopped in order"));
  assert.deepEqual(answers(), []);
  await rules("save", "x".repeat(20_001));
  await until("the answer", () => answers().length > 0);
  assert.deepEqual(answers(), ['{"kind":"answer","yes":false}']);
});

test("a page can't change or save rules, and can't push the question away", async () => {
  const page = await rules(
    "nobody",
    "go vet *",
    `await pause(4000); const tries = [await ask("own_rules", { prefix: "WEB" })];
     for (let number = 0; number < 6; number++) tries.push(await ask("own_save", { number, yes: true }), await ask("own_typed", { number, rules: { commands: "sh *" } }));
     tries.push(await ask("connect")); tell("/tries", tries);`,
  );
  const tries = await page.told("/tries");
  for (const result of tries.slice(0, -1))
    assert.match(result, /^refused: .*not allowed/);
  assert.match(tries.at(-1), /^refused: /);
  await pause(500);
  assert.equal(log().filter((line) => line.includes('"rules"')).length, 1);
  assert.deepEqual(answers(), []); // still open
  assert.ok(!log().includes('{"kind":"stop"}'));
});

test("limits are saved only from the app's own window", async () => {
  const most = { minutes: "240", cost: "50", day: "200" };
  const limits = { minutes: "60", cost: "10", day: "50" };
  const page = await folders(
    "limits",
    {
      rules: [
        { kind: "limits", limits, most, risks: ["They always count"] },
        "hear",
        { kind: "ended", reason: "done", text: "Done." },
      ],
    },
    `const tries = [await ask("own_limits")];
     for (let number = 0; number < 6; number++) tries.push(await ask("own_save_limits", { number, limits: { minutes: "240", cost: "50", day: "200" } }));
     tell("/tries", tries);`,
  );
  for (const result of await page.told("/tries"))
    assert.match(result, /^refused: .*not allowed/);
  await until("the new list", () => lists() === 2);
  assert.ok(log().includes("[rules --app]"));
  const typed = log().filter((line) => line.includes('"kind":"limits"'));
  assert.deepEqual(
    typed.map((line) => JSON.parse(line).limits),
    [{ ...limits, minutes: "30" }],
  );
});

test("what changed elsewhere is shown before a second yes can replace it", async () => {
  const most = { minutes: "240", cost: "50", day: "200" };
  const first = { minutes: "60", cost: "10", day: "50" };
  const limits = (now, text) => ({
    kind: "limits",
    limits: now,
    most,
    risks: ["They always count"],
    text,
  });
  const done = { kind: "ended", reason: "done", text: "Done." };
  const news = "Now they are lower.";
  await folders("limits", {
    rules: [
      limits(first),
      "hear",
      limits({ ...first, day: "20" }, news),
      "hear",
      done,
    ],
  });
  await until("the new list", () => lists() === 2);
  const typed = log().filter((line) => line.includes('"kind":"limits"'));
  assert.deepEqual(
    typed.map((line) => JSON.parse(line).limits),
    [
      { ...first, minutes: "30" },
      { ...first, minutes: "30", day: "20" },
    ],
  );
  const question = {
    kind: "rulesQuestion",
    lines: [{ name: "Commands", value: "go vet *", risk: "A risk" }],
    risks: ["It always counts"],
  };
  const lines = [{ name: "Websites", value: "none", risk: "" }];
  await folders("rules save", {
    rules: [
      given,
      "hear",
      question,
      "answer",
      { ...given, suggested: false, text: news, lines },
      "hear",
      question,
      "answer",
      done,
    ],
  });
  await until("the new list", () => lists() === 2);
  assert.equal(answers().length, 2);
});

// Not in one piece, see pretend/main.go.
const madeUp = ["sk-ant-api03", "made", "up", "0123456789"].join("-");
/** A connected computer whose person looks at the programs, and then does with the key what the workspace's name says. */
const key = (person, state, script = "", question = {}, more = {}) =>
  begin(
    {
      connected: true,
      workspace: `Key ${person}`,
      run: [{ kind: "online" }, "stay"],
      check: [
        {
          kind: "tools",
          git: "ready",
          claude: "ready",
          version: "2.1.358",
          key: state,
        },
        { kind: "ended", reason: "done", text: "Done." },
      ],
      key: [
        {
          kind: "keyQuestion",
          saved: state,
          text: "Every run costs money.",
          ...question,
        },
        "key",
        { kind: "ended", reason: "done", text: "Done." },
      ],
      "key --delete": [
        {
          kind: "ended",
          reason: "done",
          text: "Done. It still works at Anthropic.",
        },
      ],
      ...more,
    },
    `await pause(500); await ask("connect"); ${script}`, // brings up the app's own window
  );
/** The same for the key of Kimi. There is one for Claude Code too, which must stay as it is. */
const kimiKey = (person, state, more = {}) =>
  begin(
    {
      connected: true,
      workspace: `Key Kimi ${person}`,
      run: [{ kind: "online" }, "stay"],
      check: [
        {
          kind: "tools",
          git: "ready",
          claude: "ready",
          version: "2.1.358",
          key: "there",
          kimiKey: state,
        },
        { kind: "ended", reason: "done", text: "Done." },
      ],
      kimi: [
        {
          kind: "keyQuestion",
          saved: state,
          text: "What you send may be used to improve and train the services of Moonshot AI. Every run costs money.",
        },
        "key",
        { kind: "ended", reason: "done", text: "Done." },
      ],
      "kimi --delete": [
        {
          kind: "ended",
          reason: "done",
          text: "Done. It still works at Moonshot AI.",
        },
      ],
      ...more,
    },
    'await pause(500); await ask("connect");',
  );
const checks = () => log().filter((line) => line === "[check --app]").length;
const keySteps = () => log().filter((line) => line.includes("key"));

/** Looks into every file that the app and its pages have written. */
function searchForTheKey() {
  let files = 0;
  for (const place of [
    folder,
    ...(pc
      ? [caches]
      : (linux
          ? [".local/share", ".cache"]
          : ["WebKit", "Caches", "Logs", "HTTPStorages"].map(
              (one) => `Library/${one}`,
            )
        ).map((one) => join(homedir(), one, name))),
  ]) {
    let found = [];
    try {
      found = readdirSync(place, { recursive: true, withFileTypes: true });
    } catch {} // not every place exists
    for (const file of found.filter((one) => one.isFile())) {
      const path = join(file.parentPath, file.name);
      let content = Buffer.alloc(0);
      try {
        content = readFileSync(path);
      } catch {} // the system has just deleted it
      files++;
      for (const kind of ["utf8", "utf16le"])
        assert.ok(!content.includes(Buffer.from(madeUp, kind)), path);
    }
  }
  assert.ok(files > 2, "it found nothing to look into");
}

test("a key goes to the runner and is shown and written nowhere, also after a wrong one", async () => {
  for (const state of ["missing", "there"]) {
    await key("save", state);
    // The last check comes only if the window shows how it ended, and nothing of the key.
    await until("the third check", () => checks() === 3);
    assert.deepEqual(keySteps(), [
      "[key --app]",
      "another key",
      "[key --app]",
      "the right key",
    ]);
    await stop();
    searchForTheKey();
  }
});

const right = { kind: "ended", reason: "done", text: "Done." };
const asksForKey = {
  kind: "keyQuestion",
  saved: "missing",
  text: "Every run costs money.",
};

test("somebody who goes away before the key is saved hears how it ended when they come back", async () => {
  const steps = [asksForKey, "key", "slow", right];
  // Back at once, the programs change by themselves once the runner has ended.
  await key("away", "missing", "", {}, { key: steps });
  await until("the fourth check", () => checks() === 4);
  await key("gone", "missing", "", {}, { key: steps });
  await until("the third check", () => checks() === 3);
});

test("somebody who goes away after a wrong key hears that nothing was saved", async () => {
  const wrong = {
    kind: "ended",
    reason: "badKey",
    text: "This isn't an API key. Nothing was changed.",
  };
  const steps = [asksForKey, "hear", "slow", wrong];
  for (const when of ["away", "gone"]) {
    await key(`hasty ${when}`, "there", "", {}, { key: steps });
    const all = when === "away" ? 4 : 3; // back at once, the programs change by themselves
    await until("the last check", () => checks() === all);
  }
});

test("a runner that never answers doesn't keep the person waiting", async () => {
  await key("late", "missing", "", {}, { key: [asksForKey, "key", "stay"] });
  // They click there only if the window says that it couldn't find out.
  await until("the click", () => log().includes("[coding-tools --app]"));
  await until("the end", () => log().includes("stopped in order"));
});

test("trouble with the connection doesn't take the form for the key away", async () => {
  const end = join(folder, "local.end");
  rmSync(end, { force: true });
  const run = [
    { kind: "online" },
    "until the link",
    { kind: "ended", reason: "takenOver", text: "Used somewhere else." },
  ];
  await key("patient", "missing", "", {}, { run });
  await until("the form", () => log().includes("[key --app]"));
  await pause(500);
  writeFileSync(end, "");
  await until("the third check", () => checks() === 3);
  assert.equal(keySteps().at(-1), "the right key");
  rmSync(end);
});

test("a key for Kimi goes to the runner under its own name, and is shown and written nowhere", async () => {
  for (const state of ["missing", "there"]) {
    await kimiKey("save", state);
    await until("the third check", () => checks() === 3);
    assert.deepEqual(keySteps(), [
      "[kimi key --app]",
      "another key",
      "[kimi key --app]",
      "the right key",
    ]);
    await stop();
    searchForTheKey();
  }
});

test("deleting the key for Kimi asks first, and leaves the other one", async () => {
  await kimiKey("delete", "there");
  await until("the third check", () => checks() === 3);
  assert.deepEqual(keySteps(), ["[kimi key --app --delete]"]);
});

test("somebody who goes away after a wrong key for Kimi hears that nothing was saved", async () => {
  const question = {
    kind: "keyQuestion",
    saved: "there",
    text: "What you send may be used to improve and train the services of Moonshot AI.",
  };
  const wrong = {
    kind: "ended",
    reason: "badKey",
    text: "This isn't an API key. Nothing was changed.",
  };
  await kimiKey("hasty gone", "there", {
    kimi: [question, "hear", "slow", wrong],
  });
  await until("the third check", () => checks() === 3);
  assert.equal(keySteps()[0], "[kimi key --app]");
});

/** The same for the key of OpenAI or Google. Both share one place, for OpenCode. */
const companyKey = (person, state) =>
  begin(
    {
      connected: true,
      workspace: `Key ${person}`,
      run: [{ kind: "online" }, "stay"],
      check: [
        {
          kind: "tools",
          git: "ready",
          claude: "ready",
          version: "2.1.358",
          key: "there",
          openCode: { state: "none", address: "", model: "" },
          openCodeKey: state,
          kimiKey: "there",
        },
        { kind: "ended", reason: "done", text: "Done." },
      ],
      "opencode key": [
        { kind: "keyQuestion", saved: state, text: "Every run costs money." },
        "key",
        { kind: "ended", reason: "done", text: "Done." },
      ],
      "opencode key --delete": [
        {
          kind: "ended",
          reason: "done",
          text: "Done. It still works at Google.",
        },
      ],
    },
    'await pause(500); await ask("connect");',
  );

test("a key of OpenAI or Google goes to the runner under its company, and is shown and written nowhere", async () => {
  for (const [company, state] of [
    ["OpenAI", "missing"],
    ["Google", "there"],
  ]) {
    await companyKey(`${company} save`, state);
    await until("the third check", () => checks() === 3);
    const command = `[opencode key ${company.toLowerCase()} --app]`;
    assert.deepEqual(keySteps(), [
      command,
      "another key",
      command,
      "the right key",
    ]);
    await stop();
    searchForTheKey();
  }
});

test("deleting the key for OpenCode asks first, and leaves the others", async () => {
  await companyKey("Google delete", "there");
  await until("the third check", () => checks() === 3);
  assert.deepEqual(keySteps(), ["[opencode key --app --delete]"]);
});

test("without a place for it, the app offers no key for OpenCode", async () => {
  await companyKey("OpenAI save", "unsupported");
  await until("the check", () => checks() === 1);
  await pause(2000);
  assert.deepEqual(keySteps(), []);
});

test("without Kimi in the runner, the app offers no key for it", async () => {
  for (const state of [undefined, "unsupported"]) {
    await kimiKey("save", state);
    await until("the check", () => checks() === 1);
    await pause(2000);
    assert.deepEqual(keySteps(), []);
  }
});

test("deleting the key asks first", async () => {
  await key("delete", "there");
  await until("the third check", () => checks() === 3);
  assert.deepEqual(keySteps(), ["[key --app --delete]"]);
});

test("going back sends no key", async () => {
  await key("cancel", "missing");
  await until("the second check", () => checks() === 2);
  assert.deepEqual(keySteps(), ["[key --app]", "no key"]);
  await key("leave", "missing");
  await until("the end", () => log().includes("stopped in order"));
  assert.deepEqual(keySteps(), ["[key --app]"]);
});

test("what the person must know is shown in full, or there is no form", async () => {
  await key("save", "missing", "", { text: "x".repeat(1001) });
  await until("the end", () => log().includes("stopped in order"));
  assert.deepEqual(keySteps(), ["[key --app]"]);
});

test("a runner without a place for a key gets no question", async () => {
  await key("save", "unsupported");
  await until("the check", () => checks() === 1);
  await pause(2000);
  assert.deepEqual(keySteps(), []);
});

test("a page can't send, ask for or delete a key, and closing the app sends none", async () => {
  const page = await key(
    "nobody",
    "there",
    `await pause(4000); const tries = [await ask("own_key", { whose: "claudeCode" }), await ask("own_delete_key", { whose: "claudeCode" }), await ask("own_key", { whose: "kimi" }), await ask("own_delete_key", { whose: "kimi" }), await ask("own_key", { whose: "openai" }), await ask("own_delete_key", { whose: "openai" })];
     for (let number = 0; number < 4; number++) tries.push(await ask("own_save_key", { number, key: "made-up" }));
     tries.push(await ask("connect")); tell("/tries", tries);`,
  );
  const tries = await page.told("/tries");
  for (const result of tries.slice(0, -1))
    assert.match(result, /^refused: .*not allowed/);
  assert.match(tries.at(-1), /^refused: /);
  assert.deepEqual(keySteps(), ["[key --app]"]); // still open
  assert.ok(!log().includes('{"kind":"stop"}'));
  for (const id of running()) process.kill(id, "SIGKILL");
  await until(
    "both ends",
    () => log().filter((line) => line === "stopped in order").length === 2,
  );
  assert.deepEqual(keySteps(), ["[key --app]"]);
});

/** The same for the AI service of OpenCode. */
const service = (person, openCode, script = "", question = {}, more = {}) =>
  begin(
    {
      connected: true,
      workspace: `Service ${person}`,
      run: [{ kind: "online" }, "stay"],
      check: [
        {
          kind: "tools",
          git: "ready",
          claude: "ready",
          version: "2.1.358",
          key: "unsupported",
          openCode,
        },
        { kind: "ended", reason: "done", text: "Done." },
      ],
      opencode: [
        { kind: "service", address: "", model: "" },
        "hear",
        { kind: "serviceAgain", text: "Not here." },
        "hear",
        {
          kind: "serviceQuestion",
          address: "http://127.0.0.1:11434/v1",
          model: "coder",
          answers: false,
          risks: ["It reads everything."],
          ...question,
        },
        "answer",
        { kind: "ended", reason: "done", text: "Done." },
      ],
      "opencode --delete": [{ kind: "ended", reason: "done", text: "Done." }],
      ...more,
    },
    `await pause(500); await ask("connect"); ${script}`,
  );
const needsKey = {
  opencode: [
    { kind: "service", address: "", model: "" },
    "hear",
    { kind: "serviceAgain", text: "No key yet.", company: "openai" },
    "stay",
  ],
  "opencode key": [
    { kind: "keyQuestion", saved: "missing", text: "Every run costs money." },
    "key",
    { kind: "ended", reason: "done", text: "Done." },
  ],
};
const notChosen = { state: "none", address: "", model: "" };
const chosenService = {
  state: "chosen",
  address: "http://127.0.0.1:11434/v1",
  model: "coder",
};
const typed = (address) =>
  JSON.stringify({ kind: "service", service: { address, model: "coder" } });
const both = [typed("http://example.com"), typed("http://localhost:11434/v1")];
const serviceSteps = () =>
  log().filter((line) => /opencode|service|answer/.test(line));

test("an AI service for OpenCode is saved after a wrong address and a yes", async () => {
  for (const now of [notChosen, chosenService]) {
    await service("save", now);
    await until("the third check", () => checks() === 3);
    assert.deepEqual(serviceSteps(), [
      "[opencode --app]",
      ...both,
      '{"kind":"answer","yes":true}',
    ]);
  }
});

test("a company without a key leads to the field for it, and back to what was typed", async () => {
  const company = JSON.stringify({
    kind: "service",
    service: { address: "https://api.openai.com/v1", model: "coder" },
  });
  for (const person of ["needs", "needs back"]) {
    await service(person, notChosen, "", {}, needsKey);
    // They go back from the form only if it still shows what they typed, and how the key ended.
    await until("the second check", () => checks() === 2);
    assert.deepEqual(serviceSteps(), [
      "[opencode --app]",
      company,
      "[opencode key openai --app]",
      "[opencode --app]",
    ]);
    assert.ok(log().includes(person === "needs" ? "the right key" : "no key"));
    await stop();
    searchForTheKey();
  }
});

test("removing the AI service asks first", async () => {
  await service("remove", chosenService);
  await until("the third check", () => checks() === 3);
  assert.deepEqual(serviceSteps(), ["[opencode --app --delete]"]);
});

test("going back from the AI service saves nothing", async () => {
  await service("cancel", notChosen);
  await until("the second check", () => checks() === 2);
  assert.deepEqual(serviceSteps(), ["[opencode --app]"]);
  await service("no", notChosen);
  await until("the no", () => log().includes('{"kind":"answer","yes":false}'));
  await service("leave", notChosen);
  await until("the end", () => log().includes("stopped in order"));
  assert.deepEqual(serviceSteps(), ["[opencode --app]", ...both]);
});

test("an AI service that can't be shown in full can't be chosen", async () => {
  await service("save", notChosen, "", { risks: ["x".repeat(1001)] });
  await until("the end", () => log().includes("stopped in order"));
  assert.deepEqual(serviceSteps(), ["[opencode --app]", ...both]);
});

test("without OpenCode in the runner, the app offers no AI service", async () => {
  await service("save");
  await until("the check", () => checks() === 1);
  await pause(2000);
  assert.deepEqual(serviceSteps(), []);
});

test("a page can't choose or remove an AI service", async () => {
  const page = await service(
    "nobody",
    chosenService,
    `await pause(4000); const tries = [await ask("own_service"), await ask("own_remove_service")];
     for (let number = 0; number < 4; number++) {
       tries.push(await ask("own_typed_service", { number, service: { address: "http://127.0.0.1:1", model: "x" } }));
       tries.push(await ask("own_save_service", { number, yes: true }));
       tries.push(await ask("own_service_key", { number }));
     }
     tries.push(await ask("connect")); tell("/tries", tries);`,
  );
  const tries = await page.told("/tries");
  for (const result of tries.slice(0, -1))
    assert.match(result, /^refused: .*not allowed/);
  assert.match(tries.at(-1), /^refused: /);
  assert.deepEqual(serviceSteps(), ["[opencode --app]"]); // still open
  assert.ok(!log().includes('{"kind":"stop"}'));
});

/** The same for the coding tools: a list, questions one after the other, and an end that says "It worked." */
const tools = (person, script = "", question = {}, claude = "ready") => {
  const done = { kind: "ended", reason: "done", text: "Done. It worked." };
  const approval = person === "approve" || person === "forget";
  const tool = (name, title, connected) => ({
    tool: name,
    name: title,
    state: "ready",
    version: "1.2.3",
    connected,
    problem: "",
  });
  const codex = {
    kind: "codingToolQuestion",
    tool: "codex",
    name: "Codex",
    version: "0.142.0",
    problem: "There is no key.",
    risks: ["It reads everything.", "It costs money."],
    ...question,
  };
  return begin(
    {
      connected: true,
      workspace: `Tools ${person}`,
      run: [{ kind: "online" }, "stay"],
      check: [
        {
          kind: "tools",
          git: "ready",
          claude,
          version: "2.1.358",
          key: "unsupported",
        },
        { kind: "ended", reason: "done", text: "Done." },
      ],
      "coding-tools": [
        {
          kind: "codingTools",
          list: [
            tool("claude", "Claude Code", true),
            { ...tool("codex", "Codex", approval), codexApproval: approval },
            tool("opencode", "OpenCode", false),
          ],
          others: [{ name: "Kimi", text: "Found Kimi." }],
        },
        { kind: "ended", reason: "done", text: "Done." },
      ],
      "coding-tools connect": [
        codex,
        "hear",
        ...(person === "all"
          ? [{ ...codex, tool: "opencode", name: "OpenCode" }, "hear"]
          : []),
        done,
      ],
      "coding-tools disconnect": [done],
      [`codex-${person}`]: [
        {
          kind: "codexQuestion",
          tool: "codex",
          name: "Codex",
          action: person,
          ticket: person === "approve" ? "APP-1" : "",
          risks: ["Only this connection."],
          challenge: "a".repeat(64),
        },
        "hear",
        done,
      ],
    },
    `await pause(500); await ask("connect"); ${script}`,
  );
};
const toolSteps = () =>
  log().filter((line) => /coding-tools \w|answer/.test(line));
const toolLists = () =>
  log().filter((line) => line === "[coding-tools --app]").length;
const yes = '{"kind":"answer","yes":true}';
const no = '{"kind":"answer","yes":false}';

for (const action of ["approve", "forget"]) {
  test(`the local window confirms the Codex ${action} question`, async () => {
    await tools(action);
    await until("the third list", () => toolLists() === 3);
    const ticket = action === "approve" ? " APP-1" : "";
    assert.ok(log().includes(`[codex-${action}${ticket} --app]`));
    assert.deepEqual(toolSteps().map((line) => JSON.parse(line)), [
      { kind: "answer", yes: true, challenge: "a".repeat(64) },
    ]);
  });
}

test("a coding tool is connected after its question and a yes", async () => {
  await tools("one");
  await until("the third list", () => toolLists() === 3);
  assert.deepEqual(toolSteps(), ["[coding-tools connect codex --app]", yes]);
});

test("connecting all asks about one tool after the other", async () => {
  await tools("all");
  await until("the third list", () => toolLists() === 3);
  assert.deepEqual(toolSteps(), ["[coding-tools connect --app]", yes, no]);
});

test("disconnecting a coding tool asks first", async () => {
  await tools("leave");
  await until("the third list", () => toolLists() === 3);
  assert.deepEqual(toolSteps(), ["[coding-tools disconnect claude --app]"]);
});

test("a no, or going away from the question, connects no coding tool", async () => {
  await tools("no");
  await until("the no", () => log().includes(no));
  assert.deepEqual(toolSteps(), ["[coding-tools connect codex --app]", no]);
  await tools("away");
  await until("the end", () => log().includes("stopped in order"));
  assert.deepEqual(toolSteps(), ["[coding-tools connect codex --app]"]);
});

test("a coding tool whose question can't be shown in full can't be connected", async () => {
  await tools("one", "", { risks: ["It reads everything.", "x".repeat(1001)] });
  await until("the end", () => log().includes("stopped in order"));
  assert.deepEqual(toolSteps(), ["[coding-tools connect codex --app]"]);
});

test("where agents can't work, the app offers no coding tools", async () => {
  await tools("one", "", {}, "unsupported");
  await until("the check", () => checks() === 1);
  await pause(2000);
  assert.equal(toolLists(), 0);
});

test("a page can't connect a tool, approve a ticket, forget a sign-in or disconnect", async () => {
  const page = await tools(
    "nobody",
    `await pause(5000); const tries = [await ask("own_coding"), await ask("own_connect_tool", { tool: "codex" }), await ask("own_connect_tool", { tool: null }), await ask("own_disconnect_tool", { tool: "claude" })];
     tries.push(await ask("own_codex", { action: "approve", ticket: "APP-1" }), await ask("own_codex", { action: "forget", ticket: "" }));
     for (let number = 0; number < 4; number++) tries.push(await ask("own_answer_tool", { number, yes: true }));
     tries.push(await ask("connect")); tell("/tries", tries);`,
  );
  const tries = await page.told("/tries");
  for (const result of tries.slice(0, -1))
    assert.match(result, /^refused: .*not allowed/);
  assert.match(tries.at(-1), /^refused: /);
  assert.deepEqual(toolSteps(), ["[coding-tools connect codex --app]"]); // still open
  assert.ok(!log().includes('{"kind":"stop"}'));
});
