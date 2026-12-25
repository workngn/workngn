// Opens every page of a workspace as one person, and prints how long each took and what it asked for.
// For a workspace that scripts/much-data.sql filled, on a server that has the page (make start):
//
//   node web/e2e/measurePages.mjs http://127.0.0.1:8080 person2@example.com <password>
//
// Each page is opened three times from its address, and the middle time counts. "ready" is when nothing
// was asked or drawn any more, "slowest" is the answer that took longest, and "kB" is before compression.
import { chromium } from "@playwright/test";

const [address = "", email = "", password = ""] = process.argv.slice(2);
const quiet = 150; // milliseconds without a request or a change on the page
const longest = 30_000; // then it goes on, and "ready" is the last change

const browser = await chromium.launch();
const context = await browser.newContext();
const page = await context.newPage();
await page.goto(address);
await page.getByLabel("Email").fill(email);
await page.getByLabel("Password").fill(password);
await page.getByRole("button", { name: "Sign in", exact: true }).click();
await page.waitForURL(/\/w\//);
const base = /\/w\/([^/]+)/.exec(page.url())?.[0] ?? "";
const api = `${address}/api/v1/workspaces/${base.slice(3)}`;
const get = async (path) => (await context.request.get(api + path)).json();

const { channels } = await get("/channels");
const { projects } = await get("/projects");
const general = channels.find((one) => one.general).id;
const project = projects.find((one) => one.prefix === "APP").id;
const { messages } = await get(`/channels/${general}/messages`);
const { tickets } = await get(`/projects/${project}/tickets`);
const thread = messages.find((one) => one.replies)?.id ?? messages[0].id;

const search = (state) => ({ path: "/search", state: { search: state } });
const pages = {
  "#general": { path: `/c/${general}` },
  "a thread": { path: `/c/${general}/t/${thread}` },
  "people of #general": { path: `/c/${general}/people` },
  inbox: { path: "/inbox" },
  "done items": { path: "/inbox/done" },
  "search, a common word": search({ words: "the" }),
  "search, a rare word": search({ words: "vowintering" }),
  "search, nothing fits": search({ words: "xyzzy" }),
  "search, a name of files": search({ words: "docx" }),
  "search, one person": search({ person: messages[0].author.id }),
  "my work": { path: "/my-work" },
  notifications: { path: "/notifications" },
  "direct messages": { path: "/direct" },
  "all channels": { path: "/channels" },
  "all projects": { path: "/projects" },
  "a project's list": { path: `/p/${project}` },
  "a project's board": { path: `/p/${project}/board` },
  "a ticket": { path: `/p/${project}/t/${tickets[0].id}` },
  members: { path: "/members" },
  agents: { path: "/agents" },
  skills: { path: "/skills" },
  computers: { path: "/computers" },
};

// In the page, because only it sees when something is drawn.
await context.addInitScript(() => {
  window.lastChange = 0;
  new MutationObserver(() => {
    window.lastChange = performance.now();
  }).observe(document, { subtree: true, childList: true, characterData: true });
});

let answers = [];
const open = new Set(); // requests without a whole answer
const isApi = (request) =>
  request.url().includes("/api/v1/") && request.resourceType() !== "websocket";
page.on("request", (request) => isApi(request) && open.add(request));
page.on("requestfailed", (request) => open.delete(request));
page.on("requestfinished", async (request) => {
  if (!open.has(request)) return;
  const response = await request.response();
  const body = await response?.body().catch(() => undefined);
  const { requestStart, responseEnd } = request.timing();
  if (open.delete(request))
    answers.push({
      path: new URL(request.url()).pathname.replace(
        /.*\/workspaces\/[^/]+/,
        "",
      ),
      took: responseEnd - requestStart,
      size: body?.length ?? 0,
    });
});

async function measure({ path, state }) {
  await page.goto("about:blank");
  open.clear();
  answers = [];
  if (state) {
    // The words of a search aren't in its address, but beside it in the browser's history.
    await page.goto(address + base + path);
    await page.evaluate(
      (usr) => history.replaceState({ usr, key: "measured", idx: 0 }, ""),
      state,
    );
    open.clear();
    answers = [];
    await page.reload();
  } else await page.goto(address + base + path);
  let last = 0;
  for (let waited = 0; waited < longest; waited += 25) {
    await page.waitForTimeout(25);
    const { change, now } = await page.evaluate(() => ({
      change: window.lastChange,
      now: performance.now(),
    }));
    last = change;
    if (open.size === 0 && now - change > quiet && answers.length > 0) break;
  }
  const parts = await page.evaluate(
    () => document.querySelectorAll("*").length,
  );
  return { ready: last, parts, answers };
}

const short = (path) => path.replace(/[0-9a-f]{8}-[0-9a-f-]{27}/g, "…");
const rows = [];
for (const [name, one] of Object.entries(pages)) {
  const runs = [];
  for (let n = 0; n < 3; n++) runs.push(await measure(one));
  console.error(name, ...runs.map(({ ready }) => Math.round(ready)));
  const middle = runs.sort((a, b) => a.ready - b.ready)[1];
  const slowest = middle.answers.toSorted((a, b) => b.took - a.took)[0];
  const largest = middle.answers.toSorted((a, b) => b.size - a.size)[0];
  const kB = (size) => Math.round(size / 1000);
  rows.push({
    page: name,
    "ready ms": Math.round(middle.ready),
    asked: middle.answers.length,
    kB: kB(middle.answers.reduce((sum, { size }) => sum + size, 0)),
    parts: middle.parts,
    slowest: `${Math.round(slowest.took)} ms ${short(slowest.path)}`,
    largest: `${kB(largest.size)} kB ${short(largest.path)}`,
  });
}
console.table(rows);
await browser.close();
