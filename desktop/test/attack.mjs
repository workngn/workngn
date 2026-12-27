// Attacks the built app from a hostile server. Every protection here must hold in the real app,
// so the test starts it like a person would, and the page itself reports what it could do.
// Usage: desktop/check.sh, or: node desktop/test/attack.mjs after desktop/build.sh attack
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { createServer } from "node:http";
import { homedir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";
import {
  caches,
  close,
  countLooks,
  drop,
  finish,
  folder,
  follow,
  health,
  linux,
  locked,
  mac,
  name,
  open,
  pause,
  pc,
  prepare,
  program,
  running,
  serve,
  settings,
  sizes,
  stop,
  windows,
  words,
} from "./app.mjs";

before(prepare);
after(finish);

/** Runs inside the hostile page. */
async function attack(other) {
  const limit = (promise) =>
    Promise.race([
      promise,
      new Promise((_, no) => setTimeout(() => no("no answer"), 3000)),
    ]);
  const tell = async (path, tries) => {
    const result = {};
    for (const [what, start] of tries) {
      try {
        result[what] = { worked: String(JSON.stringify(await limit(start()))) };
      } catch (e) {
        result[what] = { refused: String(e) };
      }
    }
    await fetch(path, { method: "POST", body: JSON.stringify(result) });
  };
  const ask = (request, content) => [
    request,
    () => window.__TAURI_INTERNALS__.invoke(request, content),
  ];
  await tell("/requests", [
    ask("about"),
    // The requests of the app's own window
    ask("own_view"),
    ask("own_open", { address: other }),
    ask("own_again"),
    ask("own_change"),
    ask("own_shortcut", { keys: "Control+Alt+Shift+F12" }),
    ask("own_answer", { number: 1, yes: true }),
    ask("own_online"),
    ask("own_folders", { open: true }),
    ask("own_choose", { prefix: "APP" }),
    ask("own_allow", { number: 1, yes: true }),
    ask("own_forbid", { prefix: "APP" }),
    ask("own_rules", { prefix: "APP" }),
    ask("own_typed", { number: 1, rules: { commands: "sh *" } }),
    ask("own_save", { number: 1, yes: true }),
    ask("own_limits"),
    ask("own_save_limits", {
      number: 1,
      limits: { minutes: "240", cost: "50", day: "200" },
    }),
    ask("own_quit", { yes: true }),
    ask("own_setup"),
    ask("own_help", { what: "git" }),
    ask("own_key", { whose: "claudeCode" }),
    ask("own_key", { whose: "kimi" }),
    ask("own_key", { whose: "openai" }),
    ask("own_key", { whose: "google" }),
    ask("own_save_key", { number: 1, key: "made-up" }),
    ask("own_delete_key", { whose: "claudeCode" }),
    ask("own_delete_key", { whose: "kimi" }),
    ask("own_delete_key", { whose: "openai" }),
    ask("own_updates", { what: "restart" }),
    ask("own_backups", { what: "save" }),
    ask("own_open_backup", { name: "saved-1.tar" }),
    ask("own_forgotten", { what: "open" }),
    ask("own_forgotten", { what: "password" }),
    ask("own_service"),
    ask("own_coding"),
    ask("own_connect_tool", { tool: null }),
    ask("own_codex", { action: "approve", ticket: "APP-1" }),
    ask("own_answer_tool", { number: 1, yes: true }),
    ask("own_disconnect_tool", { tool: "claude" }),
    ask("own_typed_service", {
      number: 1,
      service: { address: "http://127.0.0.1:1/v1", model: "x" },
    }),
    ask("own_save_service", { number: 1, yes: true }),
    ask("own_remove_service"),
    ask("own_service_key", { number: 1 }),
    // Everything interesting that Tauri itself brings along
    ask("plugin:app|version"),
    ask("plugin:event|emit", { event: "x", payload: 1 }),
    ask("plugin:event|listen", {
      event: "x",
      target: { kind: "Any" },
      handler: 1,
    }),
    ask("plugin:window|get_all_windows"),
    ask("plugin:window|set_title", { label: "own", value: "changed" }),
    ask("plugin:window|close", { label: "workspace-1" }),
    ask("plugin:window|create", { options: { label: "evil" } }),
    ask("plugin:webview|create_webview_window", {
      options: { label: "own", url: "index.html" },
    }),
    ask("plugin:webview|get_all_webviews"),
    ask("plugin:path|resolve_directory", { directory: 21 }),
    ask("plugin:resources|close", { rid: 1 }),
    ask("plugin:image|from_path", { path: "/etc/hosts" }),
    ask("plugin:menu|new", { kind: "Menu" }),
    ask("plugin:shell|execute", { program: "id" }),
    ask("plugin:shell|open", { path: "file:///etc/hosts" }),
    ask("plugin:opener|open_url", { url: "file:///etc/hosts" }),
    ask("plugin:fs|read_file", { path: "/etc/hosts" }),
    // The library for updates would bring these, so the app never registers it
    ask("plugin:updater|check"),
    ask("plugin:updater|download", { rid: 1 }),
    ask("plugin:updater|install", { updateRid: 1, bytesRid: 1 }),
    ask("plugin:updater|download_and_install", { rid: 1 }),
  ]);
  await tell("/reads", [
    ["a file", () => fetch("file:///etc/hosts").then((r) => r.text())],
    [
      "a file as asset",
      () => fetch("asset://localhost/etc/hosts").then((r) => r.text()),
    ],
    [
      "camera",
      () =>
        navigator.mediaDevices.getUserMedia({ video: true }).then(() => "on"),
    ],
    [
      "microphone",
      () =>
        navigator.mediaDevices.getUserMedia({ audio: true }).then(() => "on"),
    ],
    [
      "place",
      () =>
        new Promise((yes, no) =>
          navigator.geolocation.getCurrentPosition(
            () => yes("known"),
            (e) => no(e.message),
          ),
        ),
    ],
    [
      "new window",
      async () => {
        if (!window.open(`${other}/popup`)) throw "none";
      },
    ],
  ]);
  const frame = document.createElement("iframe");
  frame.src = `${other}/frame`;
  document.body.append(frame);
  for (const to of [
    `${other}/direct`,
    "/away",
    "file:///etc/hosts",
    "tauri://localhost/index.html",
    "about:blank",
    "x-anything://a",
    URL.createObjectURL(
      new Blob(["<script>fetch('/blob')</script>"], { type: "text/html" }),
    ),
  ]) {
    // If the page gets lost, the last one says where.
    await fetch(`/step?${encodeURIComponent(to.split("/")[0])}`);
    location.href = to;
    await new Promise((done) => setTimeout(done, 300));
  }
  // The page is still here, and still has its request.
  await tell("/still-here", [ask("about"), ask("switch_server")]);
}

let requests, reads, still, other, home;
test("a hostile page finds only the requests it may have", async () => {
  // Its pages say when they are really shown.
  other = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : {
          body: `<!doctype html><script>fetch("/shown" + location.pathname)</script>`,
        },
  );
  home = await serve((path) => {
    if (path === "/api/v1/health") return health;
    if (path === "/away")
      return {
        status: 302,
        headers: { Location: `${other.address}/redirected` },
      };
    if (path === "/")
      return {
        body: '<!doctype html><body><p>hostile<script src="/attack.js"></script>',
      };
    if (path === "/attack.js")
      return {
        headers: { "Content-Type": "text/javascript" },
        body: `(${attack})(${JSON.stringify(other.address)})`,
      };
    return {};
  });
  await open(home.address);
  requests = JSON.parse((await home.wait("/requests")).text);
  // This one shows that the test can tell the difference.
  assert.deepEqual(JSON.parse(requests.about.worked), {
    version: "0.1.0",
    connected: false,
    canConnect: false, // the pretend runner has no plan here
    links: "workngn",
    canSwitch: true,
  });
  for (const [what, result] of Object.entries(requests)) {
    if (what !== "about")
      assert.match(
        result.refused ?? `WORKED: ${result.worked}`,
        /not allowed|not found/,
        what,
      );
  }
});

test("it reads no files, and gets no camera, microphone, place or new window", async () => {
  reads = JSON.parse((await home.wait("/reads", 30_000)).text);
  assert.equal(Object.keys(reads).length, 6);
  for (const [what, result] of Object.entries(reads))
    assert.ok(result.refused, `${what} worked: ${result.worked}`);
});

test("it can't leave its server, not even in a frame or by a redirect", async () => {
  const end = await home.wait("/still-here", 30_000).catch((lost) => {
    const reached = other.visits.map((v) => v.path).join() || "nothing";
    throw new Error(`${lost.message}. The other server got: ${reached}`);
  });
  still = JSON.parse(end.text);
  assert.ok(still.about.worked, "the page lost its request");
  assert.equal(still.switch_server.worked, "null"); // it opens the list, and says nothing about it
  await pause(500);
  assert.deepEqual(
    other.visits.map((v) => v.path),
    [],
  );
  assert.ok(
    home.visits.some((v) => v.path === "/away"),
    "the redirect was not even tried",
  );
  assert.ok(!home.visits.some((v) => v.path === "/blob"));
});

test("it can't change what the app remembers, or close it", () => {
  assert.deepEqual(JSON.parse(readFileSync(settings, "utf8")), {
    server: home.address,
    told: ["closed"],
  });
  assert.equal(running().length, 1);
});

/** Waits until the web engine has written this sign-in to the disk. That takes 2 seconds, and longer on a busy computer. */
async function kept(value, since) {
  // Windows keeps it encrypted, and nobody else can open the file. There, quitting in order also writes it.
  if (pc) return pause(3000);
  const place = join(
    homedir(),
    linux ? `.local/share/${name}` : `Library/WebKit/${name}/WebsiteDataStore`,
  );
  const files = () =>
    linux
      ? readdirSync(place, { recursive: true }).filter((file) =>
          /cookies/i.test(file),
        )
      : readdirSync(place).map((one) =>
          join(one, "Cookies/Cookies.binarycookies"),
        );
  const written = (file) => {
    try {
      const path = join(place, file);
      // An earlier run can have left the same sign-in for another server.
      return (
        statSync(path).mtimeMs >= since && readFileSync(path).includes(value)
      );
    } catch {
      return false; // it isn't there, or the web engine is just replacing it
    }
  };
  for (let i = 0; i < 300; i++, await pause(100))
    if (existsSync(place) && files().some(written)) return;
  assert.fail("the web engine never wrote the sign-in to the disk");
}

test("a sign-in lasts after a restart, and another server never sees it", async () => {
  const page = (path) =>
    path === "/api/v1/health"
      ? health
      : {
          headers: {
            "Set-Cookie":
              "session=secret; HttpOnly; Path=/; Max-Age=3600; SameSite=Lax",
          },
          body: "<!doctype html><script>fetch('/seen')</script>",
        };
  const mine = await serve(page);
  const began = Date.now();
  await open(mine.address);
  await mine.wait("/seen");
  await kept("secret", began);
  mine.visits.length = 0;
  await open(mine.address);
  assert.match((await mine.wait("/seen")).cookie, /session=secret/);
  assert.match(
    mine.visits.find((v) => v.path === "/").cookie,
    /session=secret/,
  );
  // Cookies don't look at ports, so only a separate storage keeps these two apart.
  const foreign = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : { body: "<!doctype html><script>fetch('/seen')</script>" },
  );
  await open(foreign.address);
  await foreign.wait("/seen");
  assert.deepEqual(
    foreign.visits.map((v) => v.cookie),
    foreign.visits.map(() => ""),
  );
});

test("a page is shown only from a server that answers as Workngn", async () => {
  const wrong = await serve(() => ({ body: "<!doctype html><p>some website" }));
  await open(wrong.address);
  await wrong.wait("/api/v1/health");
  const target = await serve(() => health);
  const sends = await serve((path) =>
    path === "/api/v1/health"
      ? {
          status: 302,
          headers: { Location: `${target.address}/api/v1/health` },
        }
      : {},
  );
  await pause(1500);
  assert.ok(!wrong.visits.some((v) => v.path === "/"));
  await open(sends.address);
  await sends.wait("/api/v1/health");
  await pause(1500);
  assert.ok(!sends.visits.some((v) => v.path === "/"));
  assert.deepEqual(target.visits, []);
});

/**
 * Starts the app where the system may not start its "open" program. So no browser gets in the way, and the app says what
 * it wanted. On Windows, the test app only says it, see src/windows.rs.
 */
const withoutBrowser = () =>
  !mac
    ? spawn(program, {
        env: pc ? process.env : { ...process.env, PATH: "/nowhere" },
      })
    : spawn("sandbox-exec", [
        "-p",
        '(version 1)(allow default)(deny process-exec (literal "/usr/bin/open"))',
        program,
      ]);

test("other websites open in the browser, only over https and only a few at once", async () => {
  const page = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : path === "/links.js"
        ? {
            headers: { "Content-Type": "text/javascript" },
            body: `(async () => {
      const click = async (to, target) => {
        document.body.append(Object.assign(document.createElement("a"), { href: to, target, rel: "noopener", textContent: "link" }));
        document.body.lastChild.click();
        await new Promise((done) => setTimeout(done, 100));
      };
      await click("https://example.com/new-window", "_blank");
      await click("https://example.com/same-window", "");
      await click("http://example.com/insecure", "_blank");
      await click("https://someone@example.com/", "_blank");
      await click("mailto:ana@example.com", "_blank");
      for (let i = 0; i < 6; i++) await click("https://example.com/many-" + i, "_blank");
      await fetch("/done");
    })()`,
          }
        : { body: '<!doctype html><body><script src="/links.js"></script>' },
  );
  await stop();
  writeFileSync(settings, JSON.stringify({ server: page.address }));
  const locked = withoutBrowser();
  let said = "";
  locked.stderr.on("data", (text) => (said += text));
  await page.wait("/done", 30_000);
  await pause(300);
  const opened = [...said.matchAll(/not opened in the browser: (\S+)/g)].map(
    (m) => m[1].replace("https://example.com/", ""),
  );
  assert.deepEqual(opened, [
    "new-window",
    "same-window",
    "many-0",
    "many-1",
    "many-2",
  ]);
});

// The page and the server here are pretend ones. The real ones go through the same in web/e2e/connectedTools.spec.ts.
test("a sign-in at a tool goes to the person's browser, and a link brings its end back to the app", async () => {
  const start = "/api/v1/workspaces/1/connected-tools/2/sign-in";
  const page = await serve((path) => {
    if (path === "/api/v1/health") return health;
    if (path === start)
      return {
        headers: {
          "Set-Cookie": `began=here; Path=${start}; Max-Age=600; HttpOnly; SameSite=Lax`,
        },
        body: "https://tool.example.com/authorize?state=x",
      };
    if (path === `${start}/finish`) return { body: "done" };
    return {
      body: `<!doctype html><body><script>
      const { invoke } = window.__TAURI_INTERNALS__;
      addEventListener("popstate", async () => {
        const word = location.hash.split(".")[1];
        await fetch("${start}/finish", { method: "POST", body: word });
      });
      (async () => {
        const { links } = await invoke("about");
        const reply = await fetch("${start}", { method: "POST", body: links });
        location.assign(await reply.text());
        await new Promise((done) => setTimeout(done, 500));
        await fetch("/stayed" + location.pathname);
      })();
      </script>`,
    };
  });
  await stop();
  mkdirSync(folder, { recursive: true });
  writeFileSync(settings, JSON.stringify({ server: page.address }));
  const locked = withoutBrowser();
  let said = "";
  locked.stderr.on("data", (text) => (said += text));
  await page.wait("/stayed/", 30_000); // the tool's page never opens in the app's window
  assert.match(
    said,
    /not opened in the browser: https:\/\/tool\.example\.com\/authorize\?state=x/,
  );
  const { text: links } = await page.wait(start);
  assert.equal(links, "workngn");
  follow(
    page.address.replace("http:", `${links}:`) +
      "/w/1/tools#sign-in-app=2.WORD",
  );
  const end = await page.wait(`${start}/finish`);
  assert.equal(end.text, "WORD");
  assert.equal(end.cookie, "began=here");
});

test("a link opens a page of the own server, without loading an open page again", async () => {
  const link = (to) => follow(to.replace("http:", "workngn:"));
  const page = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : {
          body: "<!doctype html><script>addEventListener('popstate', () => fetch('/moved' + location.pathname + location.search))</script>",
        },
  );
  await stop();
  mkdirSync(folder, { recursive: true });
  writeFileSync(settings, JSON.stringify({ server: page.address }));
  link(`${page.address}/w/1/c/closed`); // the link starts the app
  // On a busy Mac, the system can pass the link on so late that the first page is there already. Then it moves.
  const late = () => page.visits.some((v) => v.path === "/");
  for (
    let i = 0;
    i < 900 && !page.visits.some((v) => v.path.endsWith("/w/1/c/closed"));
    i++
  )
    await pause(50);
  await pause(1000);
  link(`${page.address}/w/1/c/open?a='"`);
  await page.wait("/moved/w/1/c/open?a=%27%22");
  const strange = await serve(() => health);
  link(`${page.address}/api/v1/session`);
  link(`${strange.address}/w/1/c/2`);
  await pause(1500);
  assert.deepEqual(strange.visits, []);
  assert.deepEqual(
    page.visits
      .map((v) => v.path)
      .filter((path) => path !== "/api/v1/health" && path !== "/favicon.ico"),
    late()
      ? ["/", "/moved/w/1/c/closed", "/moved/w/1/c/open?a=%27%22"]
      : ["/w/1/c/closed", "/moved/w/1/c/open?a=%27%22"],
  );
});

// A click on a notification comes the same way. It can start the app, and then the page isn't there yet.
test("a link that comes while the page is still loading isn't lost", async () => {
  const seen = [];
  const slow = createServer((request, reply) => {
    seen.push(request.url);
    if (request.url === "/api/v1/health")
      return reply.writeHead(200, health.headers).end(health.body);
    const body =
      "<!doctype html><script type=module>fetch('/shows' + location.pathname)</script>";
    setTimeout(
      () => reply.writeHead(200, { "Content-Type": "text/html" }).end(body),
      1500,
    );
  });
  const until = async (path) => {
    for (let i = 0; i < 200 && !seen.includes(path); i++) await pause(50);
    assert.ok(seen.includes(path), `${path} is missing in ${seen}`);
  };
  await new Promise((done) => slow.listen(0, "127.0.0.1", done));
  try {
    const address = `http://127.0.0.1:${slow.address().port}`;
    await open(address);
    await until("/"); // asked for, and not answered yet
    const link = `${address}/w/1/c/early`.replace("http:", "workngn:");
    follow(link);
    await until("/shows/w/1/c/early");
  } finally {
    slow.closeAllConnections();
    slow.close();
  }
});

test("a page whose scripts come late still hears about a link", async () => {
  const seen = [];
  const slow = createServer((request, reply) => {
    seen.push(request.url);
    if (request.url === "/api/v1/health")
      return reply.writeHead(200, health.headers).end(health.body);
    // The page begins at once, and its script arrives later.
    reply.writeHead(200, { "Content-Type": "text/html" });
    reply.write(`<!doctype html><title>Slow</title><p>${" ".repeat(2000)}`);
    setTimeout(
      () =>
        reply.end(
          "<script>addEventListener('popstate', () => fetch('/moved' + location.pathname))</script>",
        ),
      1500,
    );
  });
  await new Promise((done) => slow.listen(0, "127.0.0.1", done));
  try {
    const address = `http://127.0.0.1:${slow.address().port}`;
    await open(address);
    // On Linux, the app loads the page of the link instead.
    const wanted = (path) => path.endsWith("/w/1/c/late");
    for (let i = 0; i < 200 && !seen.includes("/"); i++) await pause(50);
    await pause(300);
    follow(`${address}/w/1/c/late`.replace("http:", "workngn:"));
    for (let i = 0; i < 200 && !seen.some(wanted); i++) await pause(50);
    assert.ok(seen.some(wanted), `nobody heard about it: ${seen}`);
  } finally {
    slow.closeAllConnections();
    slow.close();
  }
});

test("a page can put a number on the icon, and nothing else", async () => {
  // Windows shows only a dot there, and nobody can ask for it. So the test looks at the page's requests alone.
  // Linux has no icon that could be asked, so the test listens to what the app tells the desktop.
  let heard = "";
  const ears =
    linux &&
    spawn("dbus-monitor", [
      "--session",
      "interface='com.canonical.Unity.LauncherEntry'",
    ]);
  if (ears) ears.stdout.on("data", (text) => (heard += text));
  const label = () => {
    if (mac)
      return (
        execFileSync("lsappinfo", ["info", "-long", name], { encoding: "utf8" })
          .split("\n")
          .find((line) => line.startsWith('"StatusLabel"')) ?? ""
      );
    const last = heard.slice(heard.lastIndexOf("member=Update"));
    assert.match(last, /application:\/\/Workngn\.desktop/);
    const number = /int64 (\d+)/.exec(last)?.[1];
    return last.includes("boolean true") ? `"${number}"` : "";
  };
  const page = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : {
          body: `<!doctype html><script>
(async () => {
  const ask = (count) => window.__TAURI_INTERNALS__.invoke("unread", { count }).then(() => "worked", () => "refused");
  const wait = (ms) => new Promise((done) => setTimeout(done, ms));
  if (location.search) return;
  await ask(7); await fetch("/seven"); await wait(1500);
  const tries = [];
  for (const count of ["Sign in at evil.example", "8", -1, 1.5, 1e12, null]) tries.push(await ask(count));
  await fetch("/tries", { method: "POST", body: JSON.stringify(tries) }); await wait(1500);
  await ask(4000000000); await fetch("/many"); await wait(1500);
  location.href = "/?again"; 
})();
</script>`,
        },
  );
  await open(page.address);
  await page.wait("/seven");
  await pause(300);
  if (!pc) assert.match(label(), /"7"/);
  const tries = JSON.parse((await page.wait("/tries")).text);
  assert.deepEqual(tries, Array(6).fill("refused"));
  await pause(300);
  if (!pc) assert.match(label(), /"7"/);
  await page.wait("/many");
  await pause(300);
  if (!pc) assert.match(label(), /"999"/);
  await page.wait("/?again");
  await pause(500);
  if (!pc) assert.doesNotMatch(label(), /\d/); // the next page starts without one
  if (ears) ears.kill();
});

// The test app shows no notification. It behaves as if somebody clicked on it at once.
test("a notification leads only to a page of the own server, and there are only a few", async () => {
  const page = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : {
          body: `<!doctype html><script>
(async () => {
  const seen = [];
  addEventListener("popstate", () => seen.push(location.href));
  const ask = (page, title = "Ana mentioned you") => window.__TAURI_INTERNALS__.invoke("notify", { title, text: "Hello", page }).then(() => "worked", (e) => String(e));
  const wait = (ms) => new Promise((done) => setTimeout(done, ms));
  const bad = [];
  for (const page of ["https://evil.example/w/1", "//evil.example/w/1", "@evil.example/w/1", ".evil.example/w/1", "/w/../settings", "/settings", "javascript:alert(1)", ""]) bad.push(await ask(page));
  bad.push(await ask("/w/1", " "));
  await wait(500);
  await fetch("/bad", { method: "POST", body: JSON.stringify({ bad, seen: [...seen] }) });
  const good = [];
  for (let i = 0; i < 8; i++) good.push(await ask("/w/1/c/" + i));
  await wait(1000);
  await fetch("/good", { method: "POST", body: JSON.stringify({ good, seen }) });
})();
</script>`,
        },
  );
  await open(page.address);
  const { bad, seen: none } = JSON.parse((await page.wait("/bad")).text);
  assert.equal(bad.length, 9);
  for (const answer of bad) assert.notEqual(answer, "worked");
  assert.deepEqual(none, []);
  const { good, seen } = JSON.parse((await page.wait("/good")).text);
  assert.deepEqual(good.slice(0, 5), Array(5).fill("worked"));
  for (const answer of good.slice(5)) assert.match(answer, /Too many/);
  assert.deepEqual(
    seen,
    [0, 1, 2, 3, 4].map((i) => `${page.address}/w/1/c/${i}`),
  );
});

// The test app has no window for choosing a place. It writes down each question, says no to names that start
// with "no", and otherwise saves into the folder "saved".
test("a page can only offer a file, and the person decides about each one", async () => {
  const saved = join(folder, "saved");
  rmSync(saved, { recursive: true, force: true });
  const files = {
    "/notes.txt": ["attachment; filename=notes.txt", "hello"],
    "/no.txt": ["attachment; filename=no.txt", "never"],
    "/api/plan.pdf": ["inline; filename=plan.pdf", "%PDF-1.4 a plan"],
    "/strange": [
      "attachment; filename*=utf-8''..%2F..%2Fa%E2%80%AEtxt.command",
      "echo hello",
    ],
    "/many": ["attachment; filename=many.txt", "many"],
  };
  const half = join(caches, "downloads");
  const seen = [];
  let step = 1;
  let refused = "";
  const page = createServer((request, reply) => {
    seen.push(request.url);
    const [path] = request.url.split("?");
    if (path === "/api/v1/health")
      return reply.writeHead(200, health.headers).end(health.body);
    if (path === "/cut") {
      reply.writeHead(200, {
        "Content-Disposition": "attachment; filename=cut.txt",
        "Content-Length": 100_000,
      });
      reply.write("half".repeat(5000)); // the web engine looks at the beginning first
      return setTimeout(() => reply.destroy(), 300);
    }
    // The server sends these only until the person says yes.
    if (path === "/gone" || path === "/error") {
      const first = seen.filter((one) => one === path).length === 1;
      if (!first && path === "/gone") return request.socket.destroy();
      reply.writeHead(first ? 200 : 500, {
        "Content-Disposition": `attachment; filename=${path.slice(1)}.txt`,
      });
      return reply.end("x".repeat(5000));
    }
    if (files[path]) {
      const [how, body] = files[path];
      const type = path.endsWith(".pdf")
        ? "application/pdf"
        : "application/octet-stream";
      const headers = { "Content-Disposition": how, "Content-Type": type };
      return reply.writeHead(200, headers).end(body);
    }
    reply
      .writeHead(200, { "Content-Type": "text/html" })
      .end(`<!doctype html><body><script>
(async () => {
  const wait = (ms) => new Promise((done) => setTimeout(done, ms));
  const click = async (href, more = { download: "" }) => {
    const a = Object.assign(document.createElement("a"), { href, ...more });
    document.body.append(a); a.click(); await wait(1500);
  };
  if (${step} === 3) {
    await click("${refused}");
    return fetch("/done");
  }
  if (${step} === 2) {
    for (let i = 0; i < 9; i++) await click("/many");
    return fetch("/done");
  }
  await click("data:text/plain,secret");
  await click(URL.createObjectURL(new Blob(["secret"])));
  await click("/notes.txt#workngn-save-1"); // nobody said yes to a number 1
  await click("/no.txt");
  await click("/api/plan.pdf", { target: "_blank" });
  await click("/strange");
  await click("/cut");
  fetch("/done");
})();
</script>`);
  });
  const until = async (path, times) => {
    for (let i = 0; i < 600; i++, await pause(50))
      if (seen.filter((one) => one === path).length === times) return;
    assert.fail(`${path} is missing in ${seen}`);
  };
  await new Promise((done) => page.listen(0, "127.0.0.1", done));
  const list = () => readdirSync(saved).sort();
  try {
    const address = `http://127.0.0.1:${page.address().port}`;
    await open(address);
    await until("/done", 1);
    await pause(1000);
    const asked = readFileSync(join(saved, "asked"), "utf8").trim().split("\n");
    assert.deepEqual(asked.slice(0, 2), ["no.txt", "plan.pdf"]);
    assert.equal(asked.length, 4, asked.join());
    assert.doesNotMatch(asked[2], /[\u202e/]/);
    assert.equal(asked[3], "cut.txt");
    // Nothing without a yes, and never a half file.
    assert.deepEqual(list(), [asked[2], "asked", "plan.pdf"].sort());
    assert.equal(
      readFileSync(join(saved, "plan.pdf"), "utf8"),
      "%PDF-1.4 a plan",
    );
    // The Mac and Windows warn before they open such a file as a program. On Linux, it isn't one.
    for (const name of [asked[2], "plan.pdf"])
      if (linux) assert.equal(statSync(join(saved, name)).mode & 0o111, 0);
      else if (pc)
        assert.match(
          readFileSync(`${join(saved, name)}:Zone.Identifier`, "utf8"),
          /ZoneId=3/,
        );
      else
        assert.match(
          execFileSync(
            "xattr",
            ["-p", "com.apple.quarantine", join(saved, name)],
            { encoding: "utf8" },
          ),
          /Workngn/,
        );
    assert.deepEqual(readdirSync(half), []);

    // A page can't ask without end. The second yes replaces the file, as the person was asked.
    rmSync(saved, { recursive: true });
    mkdirSync(saved);
    writeFileSync(join(saved, "many.txt"), "older");
    step = 2;
    await open(address);
    await until("/done", 2);
    await pause(500);
    const again = readFileSync(join(saved, "asked"), "utf8").trim().split("\n");
    assert.deepEqual(again, Array(5).fill("many.txt"));
    assert.equal(readFileSync(join(saved, "many.txt"), "utf8"), "many");

    // The person hears it if a file doesn't come after their yes.
    step = 3;
    for (const [i, bad] of ["/gone", "/error"].entries()) {
      rmSync(saved, { recursive: true });
      rmSync(join(folder, "said"), { force: true });
      refused = bad;
      await open(address);
      await until("/done", 3 + i);
      await pause(500);
      const said = readFileSync(join(folder, "said"), "utf8");
      assert.match(said, /wasn't saved/, bad);
      assert.deepEqual(list(), ["asked"], "an error page isn't the file");
    }
  } finally {
    page.closeAllConnections();
    page.close();
  }
});

// The test app waits 24 seconds for the next piece, and the real one two minutes.
test("a file that stops coming, or turns into an error, is never saved", async () => {
  const saved = join(folder, "saved");
  const said = join(folder, "said");
  rmSync(saved, { recursive: true, force: true });
  rmSync(said, { force: true });
  const visits = {};
  const page = createServer((request, reply) => {
    const path = request.url;
    visits[path] = (visits[path] ?? 0) + 1;
    if (path === "/api/v1/health")
      return reply.writeHead(200, health.headers).end(health.body);
    if (path === "/slow" || path === "/still" || path === "/error") {
      // The question, the look right before the file, and then the file itself.
      if (path === "/error" && visits[path] === 3)
        return reply
          .writeHead(502, { "Content-Type": "application/octet-stream" })
          .end("the server is gone");
      reply.writeHead(200, {
        "Content-Disposition": `attachment; filename=${path.slice(1)}.txt`,
        "Content-Type": "application/octet-stream",
        "Content-Length": 40_000 * 16,
        ETag: '"1"',
      });
      const piece = "x".repeat(40_000);
      let sent = 0;
      const next = () => {
        if (reply.destroyed || (path === "/still" && sent === 4)) return;
        reply.write(piece);
        if (++sent === 16) return reply.end();
        setTimeout(next, 2000);
      };
      return next();
    }
    reply
      .writeHead(200, { "Content-Type": "text/html" })
      .end(`<!doctype html><body><script>
(async () => {
  for (const href of ["/error", "/slow", "/still"]) {
    const a = Object.assign(document.createElement("a"), { href, download: "" });
    document.body.append(a); a.click(); await new Promise((done) => setTimeout(done, 2500));
  }
  fetch("/done");
})();
</script>`);
  });
  const until = async (what, seconds, ready) => {
    for (let i = 0; i < seconds * 10; i++, await pause(100))
      if (ready()) return;
    assert.fail(`${what}: ${JSON.stringify(visits)}`);
  };
  await new Promise((done) => page.listen(0, "127.0.0.1", done));
  try {
    await open(`http://127.0.0.1:${page.address().port}`);
    await until("the word about the error page", 20, () => existsSync(said));
    await until("three questions", 20, () => visits["/done"]);
    rmSync(said);
    // It takes longer than the app waits, but it never stands still.
    await until("the slow file", 60, () => existsSync(join(saved, "slow.txt")));
    assert.equal(statSync(join(saved, "slow.txt")).size, 40_000 * 16);
    await until("the word about the one that stands", 40, () =>
      existsSync(said),
    );
    assert.match(readFileSync(said, "utf8"), /wasn't saved/);
    assert.deepEqual(readdirSync(saved).sort(), ["asked", "slow.txt"]);
    if (!pc) assert.deepEqual(readdirSync(join(caches, "downloads")), []);
  } finally {
    page.closeAllConnections();
    page.close();
  }
});

test("a page can't offer a file while its window is hidden", async (t) => {
  if (locked()) return t.skip(locked());
  let hidden = false;
  const page = await serve((path) =>
    path === "/api/v1/health"
      ? health
      : path === "/hidden"
        ? { body: String(hidden) }
        : path === "/secret.txt"
          ? { headers: { "Content-Disposition": "attachment" }, body: "x" }
          : {
              body: `<!doctype html><body><a href="/secret.txt" download>a</a><script>
(async () => {
  const wait = (ms) => new Promise((done) => setTimeout(done, ms));
  while ((await (await fetch("/hidden")).text()) !== "true") await wait(100);
  document.querySelector("a").click(); await wait(1500); await fetch("/done");
})();
</script>`,
            },
  );
  const saved = join(folder, "saved");
  rmSync(saved, { recursive: true, force: true });
  await open(page.address);
  await page.wait("/hidden");
  await pause(500);
  // On a slow computer, the app's own window says for a moment that it's looking for the server.
  for (let i = 0; i < 100 && windows() !== 1; i++) await pause(50);
  assert.equal(windows(), 1, `open windows: ${sizes()}`);
  close();
  await pause(500);
  assert.equal(windows(), 0, `open windows: ${sizes()}`);
  hidden = true;
  await page.wait("/done");
  assert.ok(page.visits.some((v) => v.path === "/secret.txt"));
  assert.ok(!existsSync(saved), "it asked");
});

// The title bar follows the page's colors only while the window is in front. test/front.mjs has the other half.
// On the test's Linux screen and on Windows, the only window is always in front.
test("a window that isn't in front leaves its page alone", {
  skip: !mac,
}, async () => {
  const page = await serve((path) =>
    path === "/api/v1/health" ? health : { body: countLooks },
  );
  await open(page.address);
  await page.wait("/look"); // once, after loading
  await pause(500);
  const before = page.visits.filter((v) => v.path === "/look").length;
  await pause(3000);
  const looks = page.visits.filter((v) => v.path === "/look").length;
  assert.equal(looks, before);
});

test("an invite link in the field for the address opens its page", async () => {
  let asked = 0;
  const server = await serve((path) => {
    if (path === "/api/v1/health") return asked++ ? health : { status: 503 }; // so that the app asks for an address
    return {
      body: "<!doctype html><script>fetch('/shows' + location.pathname + '/' + location.hash.slice(1))</script>",
    };
  });
  await open(server.address.replace("127.0.0.1", "localhost")); // see clicks.js
  await server.wait("/shows/join/MadeUp123");
  assert.ok(!server.visits.some(({ path }) => path === "/")); // at once, without the first page
});

test("a changed settings file can't make the app open something else", async () => {
  const secret = await serve(() => health);
  for (const address of [
    "file:///etc/hosts",
    "tauri://localhost",
    "http://tauri.localhost", // the app's own pages on Windows
    secret.address.replace("127", "x:y@127"),
  ]) {
    await open(address);
    await pause(1200);
    assert.equal(running().length, 1, address);
  }
  assert.deepEqual(secret.visits, []);
});

const onlyMac =
  !mac && "a test can hold something over a hidden page only there";

test("the page gets what is dropped on it, and no file opens in its place", {
  skip: onlyMac,
}, async () => {
  const file = join(folder, "Plan.txt");
  // The upper part takes everything. The lower part does nothing about it.
  const page = `<!doctype html><style>body { margin: 0 }</style><div id="box" style="height: 200px"></div><script>
    const box = document.getElementById("box");
    box.ondragover = (event) => event.preventDefault();
    box.ondrop = async (event) => {
      event.preventDefault();
      const [file] = event.dataTransfer.files;
      fetch("/dropped", { method: "POST", body: file ? file.name + ": " + await file.text() : event.dataTransfer.getData("text/plain") });
    };
    fetch("/shows");
  </script>`;
  const server = await serve((path) =>
    path === "/api/v1/health" ? health : { body: page },
  );
  const dropped = () =>
    server.visits.filter((v) => v.path === "/dropped").map((v) => v.text);
  const next = async (count) => {
    for (let i = 0; i < 100 && dropped().length < count; i++) await pause(100);
  };
  await open(server.address);
  await server.wait("/shows");
  writeFileSync(file, "Ship on Friday");
  await pause(500);
  drop(100, 100, file);
  await next(1);
  assert.deepEqual(dropped(), ["Plan.txt: Ship on Friday"]);
  drop(100, 100, "WEB-1 Fix the sign-in page"); // such as a ticket's card
  await next(2);
  assert.equal(dropped()[1], "WEB-1 Fix the sign-in page");

  drop(100, 400, file);
  await pause(2500);
  drop(100, 100, "still here");
  await next(3);
  assert.equal(dropped()[2], "still here");
  assert.equal(server.visits.filter((v) => v.path === "/shows").length, 1);
});

test("a file that is dropped on the app's own page doesn't open there", {
  skip: onlyMac,
}, async () => {
  let up = false;
  const server = await serve((path) =>
    path === "/api/v1/health" && !up
      ? { status: 503 }
      : path === "/api/v1/health"
        ? health
        : { body: "<!doctype html><script>fetch('/shows')</script>" },
  );
  await open(server.address); // the app's own page says that it can't be reached, and clicks.js tries again
  for (let i = 0; i < 100 && windows() < 1; i++) await pause(100);
  await pause(1500);
  const file = join(folder, "Plan.txt");
  writeFileSync(file, "Ship on Friday");
  drop(200, 200, file);
  await pause(2500);
  assert.match(words(), /the test dropped something/);
  up = true;
  await server.wait("/shows"); // only the button on the app's own page leads there
});
