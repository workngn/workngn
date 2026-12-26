import {
  type Browser,
  type BrowserContext,
  test as base,
  devices,
  expect,
} from "@playwright/test";
import { createCable } from "./cable";
import { createPerson, type Person } from "./person";
import { createRunner, type Runner } from "./runner";
import { createServer, type Server } from "./server";
import { pageAddress, pagePort } from "./worker";

// To add a journey, create a file such as members.spec.ts here:
//
//   import { startTeam, test } from "./journey";
//
//   test("an owner removes someone", async ({ open }) => {
//     const { ana, bo } = await startTeam(open);
//     ...
//   });
//
// Every test starts with an empty database, so their order doesn't matter,
// and several can run at the same time.
// Put what several journeys need in person.ts.

type Options = {
  cable?: boolean; // the test can pull it out
  phone?: boolean;
};
/** Opens a separate browser session, as if on someone's own computer. */
export type Open = (name: string, options?: Options) => Promise<Person>;

/** Gives someone a computer of their own, with the real runner and nothing connected yet. */
export type NewRunner = (options?: {
  other?: "codex" | "opencode" | "kimi";
}) => Runner;

export const test = base.extend<{
  settings: Record<string, string>;
  server: Server;
  open: Open;
  newRunner: NewRunner;
}>({
  baseURL: pageAddress,
  // More settings for the server, such as SECRETS_KEY.
  // biome-ignore lint/correctness/noEmptyPattern: Playwright insists on it
  settings: async ({}, use) => use({}),
  server: [
    async ({ settings }, use, testInfo) => {
      const server = createServer(settings);
      server.emptyDatabase();
      try {
        await server.start();
        await use(server);
      } finally {
        await server.kill();
      }
      if (testInfo.status !== testInfo.expectedStatus) {
        await testInfo.attach("what the server said", { body: server.log() });
      }
    },
    { auto: true },
  ],
  open: async ({ browser, server }, use) => {
    const closers: (() => unknown)[] = [];
    const unsigned: string[] = [];
    await use((name, options = {}) =>
      openPerson(browser, server, name, options, closers, unsigned),
    );
    for (const close of closers) await close();
    expect(
      unsigned,
      "requests that don't say whose page they are from",
    ).toEqual([]);
  },
  // biome-ignore lint/correctness/noEmptyPattern: Playwright insists on it
  newRunner: async ({}, use) => {
    const runners: Runner[] = [];
    await use((options) => {
      const runner = createRunner(options);
      runners.push(runner);
      return runner;
    });
    for (const runner of runners) await runner.kill();
  },
});

// Only these work without signing in, or ask who is.
const forEveryone = [
  "GET /health",
  "GET /me",
  "POST /session",
  "POST /accounts",
  "POST /one-time-sign-in",
  "POST /password-resets",
  "POST /password-resets/use",
  "POST /invitations/look-up",
];

/**
 * Every test also watches that no page forgets to say whose it is. Otherwise an old tab could
 * act as the person who signed in last.
 */
function watchRequests(context: BrowserContext, unsigned: string[]) {
  const pathOf = (url: string) => new URL(url).pathname.split("/api/v1")[1];
  context.on("request", (request) => {
    const path = pathOf(request.url());
    if (path === undefined) return;
    const what = `${request.method()} ${path}`;
    if (forEveryone.includes(what)) return;
    // The browser loads pictures and downloads by itself. It can't say more than its cookie.
    if (/^GET \/workspaces\/[^/]+\/(files\/[^/]+|export)$/.test(what)) return;
    // Here a browser comes from another website, not from our page.
    if (path === "/tool-sign-in/callback") return;
    if (!request.headers()["workbench-account"]) unsigned.push(what);
  });
  context.on("page", (page) =>
    page.on("websocket", (socket) => {
      const path = pathOf(socket.url());
      if (path === undefined) return;
      if (!new URL(socket.url()).searchParams.get("account"))
        unsigned.push(`live ${path}`);
    }),
  );
}

async function openPerson(
  browser: Browser,
  server: Server,
  name: string,
  { cable: withCable, phone }: Options,
  closers: (() => unknown)[],
  unsigned: string[],
) {
  const cable = withCable ? await createCable(pagePort) : undefined;
  const context = await browser.newContext(phone ? devices["Pixel 7"] : {});
  closers.push(async () => {
    // Closing the context can interrupt a route.fetch() in any tab.
    for (const page of context.pages())
      await page.unrouteAll({ behavior: "ignoreErrors" });
    await context.close();
  });
  watchRequests(context, unsigned);
  if (cable) closers.push(cable.close);
  return createPerson(
    name,
    await context.newPage(),
    cable,
    server.setupCode,
    phone,
  );
}

/**
 * Ana has the first account and the workspace Acme, and Bo has joined it. Both look at #general.
 * Most tests start like this, so it happens with requests. arrival.spec.ts does it through the pages.
 */
export async function startTeam(open: Open, bosOptions?: Options) {
  const ana = await open("Ana");
  const bo = await open("Bo", bosOptions);
  await ana.createAccount({ setupCode: ana.setupCode() });
  const { id } = await ana.ask("POST", "/workspaces", { name: "Acme" });
  const acme = `/workspaces/${id}`;
  const invitation = await ana.ask("POST", `${acme}/invitations`);
  await bo.createAccount({ invitation: invitation.code });
  const { channels } = await ana.ask("GET", `${acme}/channels`);
  const general = `/w/${id}/c/${channels[0].id}`;
  await Promise.all([ana.arriveAt(general), bo.arriveAt(general)]);
  return { ana, bo };
}
