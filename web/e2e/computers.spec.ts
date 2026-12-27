import { expect } from "@playwright/test";
import { connectComputer } from "./agentPages";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import type { Runner } from "./runner";

const link = (person: Person, name: string) =>
  person.page.getByRole("link", { name, exact: true });
const listOf = (person: Person) =>
  person.page.getByRole("main").getByRole("listitem");

/** The part of the page that a screen reader reads aloud as soon as it changes. */
const readAloud = (person: Person) =>
  person.page.locator("main [aria-live=polite]:not(.ai-notice)");
/** The drawing of a computer's state, for people who can't tell the colors apart. */
const signOf = (person: Person) =>
  listOf(person).locator(".w-label svg").innerHTML();

async function openComputers(person: Person) {
  await openMenu(person.page); // closed on a phone
  await link(person, "Computers").click();
  await expect(person.heading("Computers")).toBeVisible();
  await expect(person.page).toHaveTitle("Computers of Acme – Workngn");
}

/** Goes from the list to the page that asks for a code, and enters one. */
async function enterCode(person: Person, code: string) {
  await link(person, "Connect a computer").click();
  await person.page.getByLabel("Code").fill(code);
  await person.button("Check code").click();
}

/** Connects a computer on the page, up to the question in the runner's window. */
async function connect(person: Person, runner: Runner) {
  await enterCode(person, await runner.startConnecting());
  await expect(person.heading("Is this your computer?")).toBeVisible();
  await person.button("Connect computer").click();
  await expect(person.heading("Now type yes on the computer")).toBeVisible();
}

test("Ana can find the runner for her server's release", async ({ open }) => {
  const ana = await open("Ana");
  await ana.page.route("**/api/v1/health", (route) =>
    route.fulfill({ json: { database: "ok", version: "0.1.0" } }),
  );
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openComputers(ana);
  await link(ana, "Connect a computer").click();
  await ana.page.getByText("How to get the runner").click();
  const release = link(ana, "the release");
  await expect(release).toBeVisible();
  await expect(release).toHaveAttribute(
    "href",
    "https://github.com/workngn/workngn/releases/tag/v0.1.0",
  );
  await expect(release).toHaveAttribute("target", "_blank");
  await expect(ana.page.getByRole("main")).toContainText(
    "Download the file for your computer from the release",
  );
});

test("Ana connects her computer, closes it, comes back and disconnects it", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const runner = newRunner();
  await openComputers(bo);
  await expect(bo.heading("No computers yet")).toBeVisible();
  await openComputers(ana);

  // This server isn't a release, so the page must not name a file to get.
  await link(ana, "Connect a computer").click();
  await ana.page.getByText("How to get the runner").click();
  const main = ana.page.getByRole("main");
  await expect(main).toHaveText(
    /How to get the runner[\s\S]*go build[\s\S]*workngn-runner connect/,
  );
  await expect(main).toContainText("There is no download yet.");
  await expect(main).toContainText(
    "git clone https://github.com/workngn/workngn.git",
  );
  await expect(main).toContainText("go build -o bin/workngn-runner");
  await expect(main).not.toContainText("tar.gz");
  await link(ana, "See all computers").click();

  await enterCode(ana, await runner.startConnecting());
  await expect(ana.heading("Is this your computer?")).toBeFocused();
  await expect(ana.page.getByText("can include source code")).toBeVisible();
  await expect(
    ana.page.getByText("Connect only your own computer"),
  ).toBeVisible();
  await ana.button("Connect computer").click();
  await expect(ana.heading("Now type yes on the computer")).toBeFocused();
  await expect(listOf(bo)).toHaveCount(0); // not without the yes

  await runner.answer("yes");
  await expect(ana.page.getByRole("heading", { level: 1 })).toHaveText(
    /is connected$/,
  );
  await expect(readAloud(ana)).toContainText("is connected");
  await expect(link(ana, "Create an agent")).toBeVisible();
  await link(ana, "See all computers").click();

  // Bo sees all of it live, but can't disconnect Ana's computer.
  await expect(listOf(ana)).toContainText("Online");
  await expect(listOf(bo)).toContainText("Online");
  await expect(listOf(bo)).toContainText("Ana");
  await expect(listOf(bo).getByRole("button")).toHaveCount(0);
  const online = await signOf(ana);

  await runner.close();
  await expect(listOf(ana)).toContainText("Offline");
  await expect(listOf(ana)).toContainText(/Last seen \d?\d:\d\d/);
  await expect(listOf(bo)).toContainText("Offline");
  expect(await signOf(ana), "the sign for offline").not.toBe(online);
  await runner.run();
  await expect(listOf(ana)).toContainText("Online");
  await expect(listOf(bo)).toContainText("Online");

  const disconnect = listOf(ana).getByRole("button", { name: /^Disconnect/ });
  await disconnect.click();
  await expect(listOf(ana)).toContainText("only come back with a new code");
  const question = listOf(ana).getByRole("group", {
    name: /^Disconnect \S+\? It can only/, // a screen reader says it before the buttons
  });
  const keep = question.getByRole("button", {
    name: "Keep computer",
    exact: true,
  });
  await expect(keep).toBeFocused(); // so that Enter does no harm
  await expect(disconnect).toHaveAccessibleName(/^Disconnect \S+$/);
  const places = [await disconnect.boundingBox(), await keep.boundingBox()];
  expect(places[0]?.y, "a long name keeps them in one row").toBe(places[1]?.y);
  await keep.click();
  await expect(disconnect).toBeFocused();
  await disconnect.click();
  await ana.page.keyboard.press("Escape");
  await expect(keep).toHaveCount(0);
  await expect(disconnect).toBeFocused();
  await expect(listOf(ana)).toContainText("Online");
  await disconnect.click();
  await disconnect.click(); // now it's the answer
  await expect(listOf(ana)).toContainText("Disconnected");
  await expect(listOf(ana).getByRole("button")).toHaveCount(0);
  await expect(ana.heading("Computers")).toBeFocused();
  await expect(readAloud(ana)).toContainText("You disconnected");
  await expect(listOf(bo)).toContainText("Disconnected");
  await runner.hasEnded();
  await runner.shows(
    "This computer was disconnected. To connect it again, run: workngn-runner connect <address>.",
  );
});

test("the page says what a computer needs for agents, and Bo lets it look again", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const runner = newRunner();
  runner.installClaude("strange");
  runner.installCodex();
  await openComputers(ana);
  await openComputers(bo);
  await connect(bo, runner);
  await runner.answer("yes");
  await link(bo, "See all computers").click();
  // The computer answers only after it has tried each program, and a busy one is slow at that.
  await expect(listOf(ana)).toContainText(
    "can't use Claude Code on this computer yet",
    {
      timeout: 20_000,
    },
  );
  await expect(listOf(ana)).toContainText("We found Codex.");
  await expect(listOf(ana)).toContainText("No coding tool is connected");
  await expect(listOf(ana)).toContainText(/Checked \d?\d:\d\d/);
  await expect(listOf(ana)).not.toContainText("installed");
  await expect(listOf(ana).getByRole("link")).toHaveCount(0);

  // Ana owns the workspace, but starting programs on Bo's computer is up to him.
  const again = { name: /^Check again/ };
  await expect(listOf(ana).getByRole("button", again)).toHaveCount(0);
  runner.installClaude("pretend");
  await listOf(bo).getByRole("button", again).click();
  await expect(listOf(bo).locator(".w-late")).toHaveCount(0); // the button has its answer
  await expect(listOf(bo).getByRole("status")).toHaveText("Checking…");
  await expect(listOf(bo)).toContainText("Claude Code isn't connected.", {
    timeout: 20_000,
  });
  await expect(listOf(bo).getByRole("status")).toHaveText(/^Checked/);
  await runner.connectClaude(); // the page hears it without a click
  const good = "Git and Claude Code 2.1.400 are installed.";
  await expect(listOf(bo)).toContainText(good, { timeout: 20_000 });
  await expect(listOf(bo).getByRole("status")).toHaveText(/^Checked/);
  await expect(listOf(bo).getByRole("status")).toContainText(good);
  await expect(listOf(ana)).toContainText(good);

  await runner.close();
  await expect(listOf(bo)).toContainText("were installed at the last check");
  await expect(listOf(bo).getByRole("button", again)).toHaveCount(0);
});

test("Bo connects on a phone, and Ana disconnects it as a workspace owner", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const runner = newRunner();
  await bo.page.setViewportSize({ width: 320, height: 640 }); // the narrowest phone
  await openComputers(ana);
  await openComputers(bo);

  /** Nothing may stick out at the side. */
  async function fits() {
    const tooWide = await bo.page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(tooWide, "pixels that stick out").toBeLessThanOrEqual(0);
  }
  await fits();
  await link(bo, "Connect a computer").click();
  await fits();
  await bo.page.goBack();
  await connect(bo, runner);
  await fits();
  await runner.answer("yes");
  await link(bo, "See all computers").click();
  await expect(listOf(bo)).toContainText("Online");
  await fits();
  await listOf(bo)
    .getByRole("button", { name: /^Disconnect/ })
    .tap();
  await fits();

  const disconnect = listOf(ana).getByRole("button", { name: /^Disconnect/ });
  await disconnect.click();
  await expect(listOf(ana)).toContainText("It belongs to Bo.");
  await disconnect.click();
  await expect(listOf(bo)).toContainText("Disconnected"); // also while he is asked
  await expect(listOf(bo).getByRole("button")).toHaveCount(0);
  await expect(bo.heading("Computers")).toBeFocused(); // his button is gone
  await runner.hasEnded();
});

test("Enter cancels the connection on the computer", async ({
  open,
  newRunner,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const runner = newRunner();
  await openComputers(ana);
  await connect(ana, runner);
  await runner.answer("");
  await expect(ana.page.getByText("Nothing was connected.")).toBeVisible();
  await runner.hasEnded();
  await runner.shows(
    "Nothing was connected. Run workngn-runner connect <address> for a new code.",
  );
});

test("a no on the computer connects nothing", async ({ open, newRunner }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const runner = newRunner();
  await openComputers(ana);
  await connect(ana, runner);
  await runner.answer("no");
  await expect(ana.heading("The answer was no")).toBeVisible();
  await expect(ana.page.getByText("Nothing was connected.")).toBeVisible();
  await runner.hasEnded();

  // The next try starts with an empty field.
  await ana.button("Enter another code").click();
  await expect(ana.heading("Connect a computer")).toBeFocused();
  await expect(ana.page.getByLabel("Code")).toHaveValue("");
  await link(ana, "Computers").click();
  await expect(ana.heading("No computers yet")).toBeVisible();
});

test("a slow answer doesn't bring back a computer that was left", async ({
  open,
  newRunner,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openComputers(ana);
  await enterCode(ana, await newRunner().startConnecting());

  let answer = () => {};
  const slow = new Promise<void>((done) => {
    answer = done;
  });
  await ana.page.route("**/pairings/claim", async (request) => {
    await slow;
    await request.continue();
  });
  const answered = ana.page.waitForResponse("**/pairings/claim");
  await ana.button("Connect computer").click();
  await ana.button("Enter another code").click();
  await ana.page.getByLabel("Code").fill("BKTM");
  answer();
  await (await answered).finished();
  await ana.page.evaluate(() => new Promise(requestAnimationFrame));
  await expect(ana.page.getByLabel("Code")).toHaveValue("BKTM");
});

test("a wrong code says so, and an answer can come too late", async ({
  open,
  newRunner,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openComputers(ana);
  await enterCode(ana, "BBBB-BBBB");
  await expect(ana.page.getByRole("alert")).toContainText("code");
  await expect(ana.page.getByLabel("Code")).toHaveValue("BBBB-BBBB"); // to correct it

  // Small letters and spaces are fine. The person can also go back before connecting.
  const code = await newRunner().startConnecting();
  await ana.page.getByLabel("Code").fill(` ${code.toLowerCase()} `);
  await ana.button("Check code").click();
  await ana.button("Enter another code").click();
  await ana.page.getByLabel("Code").fill(code);
  await ana.button("Check code").click();
  await ana.button("Connect computer").click();
  await expect(ana.heading("Now type yes on the computer")).toBeVisible();

  // While the server can't be reached, the page says so and keeps asking.
  await ana.page.route("**/pairings/*", (request) => request.abort());
  await expect(ana.page.getByText("can't be reached")).toBeVisible();
  await expect(ana.heading("Now type yes on the computer")).toBeVisible();
  // Nobody wants to wait 10 minutes here, so the test gives the server's last answer itself.
  await ana.page.unroute("**/pairings/*");
  await ana.page.route("**/pairings/*", (request) =>
    request.fulfill({ json: { id: "1", state: "ended" } }),
  );
  await expect(ana.heading("Too late")).toBeVisible();
});

test("the page shows Offline after the server and the runner were killed together", async ({
  open,
  server,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const runner = newRunner();
  await openComputers(bo);
  await openComputers(ana);
  await connect(ana, runner);
  await runner.answer("yes");
  await link(ana, "See all computers").click();
  await expect(listOf(ana)).toContainText("Online");
  await expect(listOf(bo)).toContainText("Online");

  await Promise.all([server.kill(), runner.kill()]);
  await server.start();
  // Nobody announces that the computer didn't come back. The page has to look by itself.
  for (const person of [ana, bo]) {
    await expect(listOf(person)).toContainText("Offline", { timeout: 20_000 });
  }

  // The same loss, but this time the computer survives and comes back.
  await runner.run();
  await expect(listOf(bo)).toContainText("Online");
  await server.kill();
  await server.start();
  await runner.shows("Online again.");
  for (const person of [ana, bo]) {
    await expect(listOf(person)).toContainText("Online", { timeout: 20_000 });
  }
});

test("a list that can't load says so, and comes by itself", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.page.route("**/computers", (request) =>
    request.request().resourceType() === "fetch"
      ? request.abort()
      : request.continue(),
  );
  await openComputers(ana);
  await expect(ana.page.getByRole("alert")).toContainText("can't be reached");
  await expect(ana.heading("No computers yet")).toHaveCount(0); // nobody knows
  await ana.page.unroute("**/computers");
  await expect(ana.heading("No computers yet")).toBeVisible();
  await expect(ana.page.getByRole("alert")).toHaveCount(0);
});

test("Bo's runner says why it stops when Ana removes him", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const runner = newRunner();
  await connectComputer(bo, runner);
  await link(ana, "Members").click();
  await ana.button("Remove Bo").click();
  await ana.button("Remove Bo").click(); // the question
  await runner.shows(
    `because you aren't in the workspace "Acme" any more. To connect it again, join with a new invite link`,
  );
});

test("Bo knows who can set up Ana's computer", async ({ open }) => {
  const { bo } = await startTeam(open);
  await bo.page.route("**/workspaces/*/computers", (route) =>
    route.fulfill({
      json: {
        computers: [
          {
            id: "desk",
            name: "Desk",
            ownerId: "ana",
            ownerName: "Ana",
            system: "Linux",
            status: "online",
            lastSeenAt: "",
            tools: {
              checkedAt: "2027-01-01T12:00:00Z",
              git: "missing",
              tools: [],
            },
          },
        ],
      },
    }),
  );
  await openComputers(bo);
  await expect(listOf(bo)).toContainText("Git isn't installed.");
  await expect(listOf(bo)).toContainText(
    "Ask Ana to finish setting up this computer.",
  );
  await expect(link(bo, "Install Git")).toHaveCount(0);
  await expect(listOf(bo)).not.toContainText("Check again");
});
