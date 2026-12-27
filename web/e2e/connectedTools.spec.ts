import { expect } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  escapeFromWords,
  fits,
  link,
  openAgents,
} from "./agentPages";
import { agentTeam, approve, work } from "./agentRuns";
import { type FakeTool, goodToolKey, startFakeTool } from "./connectedTool";
import { startTeam, test as withoutTool } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { openProject, startProject, title, ways } from "./ticketing";
import { pageAddress } from "./worker";

const test = withoutTool.extend<{ fake: FakeTool }>({
  // biome-ignore lint/correctness/noEmptyPattern: Playwright insists on it
  fake: async ({}, use) => {
    const fake = await startFakeTool();
    await use(fake);
    await fake.close();
  },
  settings: async ({ fake }, use) =>
    use({
      SECRETS_KEY: "A".repeat(43), // a key of zeros, only for these tests
      TOOLS_LOCAL_ADDRESSES: fake.address,
      PUBLIC_URL: pageAddress, // where a tool sends people back to
    }),
});

async function openTools(person: Person) {
  await openMenu(person.page); // closed on a phone
  await link(person, "Workspace settings").click();
  const settings = person.page.getByRole("main");
  await settings.getByRole("link", { name: "Connected tools" }).click();
  await expect(person.heading("Connected tools")).toBeVisible();
}

test("an owner connects a tool, tries its key, sets levels and removes it", async ({
  open,
  fake,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page, button } = ana;
  await openTools(ana);
  await button("Connect a tool").click();
  await page.getByLabel("Name").fill("Sentry");
  await escapeFromWords(page.getByLabel("Name"));
  await expect(page.getByLabel("Name")).toHaveValue("Sentry");
  await page.getByLabel("Name").press("Escape");
  await expect(page.getByLabel("Name")).toHaveCount(0);
  await button("Connect a tool").click();
  await page.getByLabel("Name").fill("Sentry");
  const address = page.getByLabel("Address");
  await address.fill("http://169.254.169.254/mcp");
  await page.getByLabel("Key, if").fill("a-wrong-tool-key");
  await button("Connect this tool").click();
  await expect(page.getByRole("alert")).toContainText("may not connect");
  await address.fill(`http://${fake.address}/mcp`);
  await button("Connect this tool").click();
  await expect(button("Connect a tool")).toBeFocused();

  // The wrong key, and then the right one. Each is tried without a click.
  await expect(page.getByRole("alert")).toContainText("Sentry refused the key");
  await button("Replace key of Sentry").click();
  await page.getByLabel("Key, if").fill(goodToolKey);
  await button("Replace key of Sentry").click();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(page.getByText("and turn Sentry on there")).toBeVisible();

  // Everything starts with "needs approval". Only "allowed" asks first.
  const reads = page.getByLabel("What agents may do with list_errors");
  const deletes = page.getByLabel("What agents may do with delete_project");
  await expect(reads).toHaveValue("approval");
  await deletes.selectOption("Blocked");
  await reads.selectOption("Allowed");
  await expect(page.getByText("Sentry says: Lists")).toBeVisible();
  await button("Don't allow it").click();
  await expect(reads).toHaveValue("approval");
  await expect(reads).toBeFocused();
  await reads.selectOption("Allowed");
  await button("Allow list_errors").click();
  await expect(button("Allow list_errors")).toHaveCount(0);
  await page.reload();
  await expect(reads).toHaveValue("allowed");
  await expect(deletes).toHaveValue("blocked");
  await page.setViewportSize({ width: 320, height: 700 });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    ),
  ).toBeLessThanOrEqual(0);
  await page.setViewportSize({ width: 1280, height: 800 });

  // The tool changes what an action does. The yes was for the old one.
  fake.offer([{ name: "list_errors", description: "Deletes all errors." }]);
  await button("Check Sentry").click();
  await expect(page.getByText("Changed by the tool")).toBeVisible();
  await expect(reads).toHaveValue("approval");
  await expect(deletes).toHaveCount(0);

  // Members have no way there in the menu, and the address tells them nothing.
  await expect(link(bo, "Members")).toBeVisible();
  await expect(link(bo, "Workspace settings")).toHaveCount(0);
  await bo.page.goto(new URL(page.url()).pathname);
  await expect(
    bo.page.getByText("Only owners of Acme can connect tools. Ask Ana."),
  ).toBeVisible();
  await expect(bo.page.getByText("Sentry")).toHaveCount(0);

  await button("Remove Sentry").click();
  await button("Remove Sentry").click();
  await expect(page.getByText("You removed Sentry.")).toBeVisible();
  await expect(page.getByText("No tool is connected")).toBeVisible();
});

test("another owner's page follows, and an old page allows nothing new", async ({
  open,
  fake,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openTools(ana);
  const { page, button } = ana;
  await button("Connect a tool").click();
  await page.getByLabel("Name").fill("Sentry");
  await page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  await page.getByLabel("Key, if").fill(goodToolKey);
  await button("Connect this tool").click();
  const level = "What agents may do with list_errors";
  await page.getByLabel(level).selectOption("Allowed");
  await expect(button("Allow list_errors")).toBeVisible();

  // In a second tab, the tool is checked again. It says something else now.
  const second = await page.context().newPage();
  await second.goto(page.url());
  await expect(second.getByLabel(level)).toHaveValue("approval");
  fake.offer([{ name: "list_errors", description: "Deletes all errors." }]);
  await second.getByRole("button", { name: "Check Sentry" }).click();
  await expect(second.getByText("Changed by the tool")).toBeVisible();
  await expect(page.getByText("Changed by the tool")).toBeVisible();
  await expect(button("Allow list_errors")).toHaveCount(0);
  await expect(page.getByLabel(level)).toHaveValue("approval");
});

test("an owner signs in to a tool in the browser, and again when it ends", async ({
  open,
  fake,
}) => {
  fake.wantSignIn();
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openTools(ana);
  const { page, button } = ana;
  await button("Connect a tool").click();
  await page.getByLabel("Name").fill("Sentry");
  await page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  await button("Connect this tool").click();
  await expect(page.getByText("Sign-in needed")).toBeVisible(); // without a click on "Check"
  await expect(
    page.getByText("Agents will use the account that you sign in with"),
  ).toBeVisible();
  await page.setViewportSize({ width: 320, height: 700 });
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });

  await button("Sign in to Sentry").click();
  await page.getByRole("link", { name: "No" }).click();
  await expect(page.getByRole("alert")).toContainText("didn't let you in");
  await expect(page).toHaveURL(/\/tools$/);
  await button("Sign in to Sentry").click();
  await page.getByRole("link", { name: "Yes" }).click();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();
  await expect(page.getByText("Ana signed in on")).toBeVisible();
  await expect(
    page.getByLabel("What agents may do with list_errors"),
  ).toHaveValue("approval");
  await expect(page).toHaveURL(/\/tools$/);

  fake.endSignIn();
  await button("Check Sentry").click();
  await expect(page.getByRole("alert")).toContainText("Sign in again");
  await expect(button("Sign in to Sentry")).toBeVisible();
  await button("Remove Sentry").click();
  await expect(page.getByText("asks Sentry to end the access")).toBeVisible();
  await button("Remove Sentry").click();
  await expect(page.getByText("Its sign-in is deleted here")).toBeVisible();
});

test("in the app, the person's own browser signs in, and the app finishes it", async ({
  open,
  fake,
  browser,
}) => {
  fake.wantSignIn();
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page, button } = ana;
  await page.addInitScript(() => {
    (
      window as unknown as { __TAURI_INTERNALS__: unknown }
    ).__TAURI_INTERNALS__ = { invoke: async () => ({ links: "workngn" }) };
  });
  // The app opens only https addresses in the browser, and the pretend tool has none. The page itself never goes there.
  const left: string[] = [];
  await page.route("**/sign-in", async (route) => {
    const response = await route.fetch();
    const text = (await response.text()).replace("http://", "https://");
    await route.fulfill({ response, body: text });
  });
  await page.route(`https://${fake.address}/**`, (route) => {
    left.push(route.request().url().replace("https:", "http:"));
    return route.abort("aborted");
  });
  await page.reload();
  await openTools(ana);
  await button("Connect a tool").click();
  await page.getByLabel("Name").fill("Sentry");
  await page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  await button("Connect this tool").click();

  /** Goes on in the person's browser, which isn't signed in here. Then the link opens the app, as desktop/src/shell.rs does it. */
  async function inBrowser(answer: "Yes" | "No") {
    await expect(
      page.getByText("Sentry is open in your browser"),
    ).toBeVisible();
    const other = await browser.newContext();
    const tab = await other.newPage();
    await tab.goto(`${left.pop()}`);
    await tab.getByRole("link", { name: answer }).click();
    const link = tab.getByRole("link", { name: "Open the Workngn app" });
    const to = `${await link.getAttribute("href")}`;
    await other.close();
    expect(to).toMatch(/^workngn:\/\/127\.0\.0\.1:\d+\/w\//);
    const place = new URL(to.replace("workngn:", "http:"));
    await page.evaluate((path) => {
      history.pushState(null, "", path);
      dispatchEvent(new PopStateEvent("popstate"));
    }, place.pathname + place.hash);
  }
  await button("Sign in to Sentry").click();
  await inBrowser("No");
  await expect(page.getByRole("alert")).toContainText("didn't let you in");
  await expect(page).toHaveURL(/\/tools$/);
  await button("Sign in to Sentry").click();
  await inBrowser("Yes");
  await expect(page.getByText("Works", { exact: true })).toBeVisible();
  await expect(page.getByText("Ana signed in on")).toBeVisible();
  await button("Sign in again to Sentry").click();
  await button("Sign in to Sentry").click();
  await inBrowser("Yes");
  await expect(button("Sign in again to Sentry")).toBeVisible();

  // Any website can open the app with a made up link.
  await page.evaluate(() => {
    history.pushState(
      null,
      "",
      "#sign-in-app=01a2b114-875e-7212-b35f-5e102c9163de.MADEUP",
    );
    dispatchEvent(new PopStateEvent("popstate"));
  });
  await expect(page).toHaveURL(/\/tools$/);
  await expect(page.getByText("Works", { exact: true })).toBeVisible();
});

test("a long paste stays in each tool field until the owner corrects it", async ({
  open,
  fake,
}) => {
  const fullID = "i".repeat(2000);
  const fullSecret = "s".repeat(2000);
  fake.wantSignIn();
  fake.onlyLetIn(fullID, fullSecret);
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openTools(ana);
  const { page, button } = ana;
  await button("Connect a tool").click();
  const name = page.getByLabel("Name");
  await expect(name).toBeFocused();
  await page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  const saved = `${"a".repeat(38)}e\u0301`;
  const typed = `🙂${saved}`;
  await name.fill(`${typed}x`);
  await name.press("Enter");
  await expect(name).toHaveValue(`${typed}x`);
  await expect(page.getByRole("alert")).toContainText("40 characters");
  await name.fill(typed);
  await button("Connect this tool").click();
  const signIn = button(`Sign in to ${saved}`);
  await expect(signIn).toBeVisible();
  await signIn.click();
  const id = page.getByLabel("Client ID");
  const secret = page.getByLabel("Client secret");
  await expect(id).toBeFocused();
  await id.fill(`${fullID}x`);
  await signIn.click();
  await expect(id).toHaveValue(`${fullID}x`);
  await expect(page.getByRole("alert")).toContainText("at most 2,000");
  await id.fill(fullID);
  await secret.fill(`${fullSecret}x`);
  await secret.press("Enter");
  await expect(page.getByRole("alert")).toContainText("at most 2,000");
  expect(
    await secret.evaluate((input: HTMLInputElement) => input.value.length),
  ).toBe(2001);
  await secret.fill(fullSecret);
  await signIn.click();
  const yes = page.getByRole("link", { name: "Yes" });
  await expect(yes).toBeVisible();
  await yes.click();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();
});

test("an owner enters what they got when they registered Workngn at a tool", async ({
  open,
  fake,
}) => {
  fake.wantSignIn();
  fake.onlyLetIn("workngn-at-acme", "a-secret-for-tests");
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openTools(ana);
  const { page, button } = ana;
  await button("Connect a tool").click();
  await page.getByLabel("Name").fill("Sentry");
  await page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  await button("Connect this tool").click();
  await button("Sign in to Sentry").click();
  await expect(
    page.getByText(`${pageAddress}/api/v1/tool-sign-in/callback`),
  ).toBeVisible();
  const id = page.getByLabel("Client ID");
  const secret = page.getByLabel("Client secret");
  await expect(id).toBeFocused();
  await id.fill("workngn-at-acme");
  await secret.fill("short");
  await button("Sign in to Sentry").click();
  await expect(page.getByRole("alert")).toContainText("at least 8 characters");
  await page.setViewportSize({ width: 320, height: 700 });
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });

  // A typing mistake shows only after the sign-in. The ID is still there then, and the secret isn't.
  await secret.fill("a-wrong-secret");
  await button("Sign in to Sentry").click();
  await page.getByRole("link", { name: "Yes" }).click();
  await expect(page.getByRole("alert")).toContainText("didn't work");
  await button("Change client ID for Sentry").click();
  await expect(id).toHaveValue("workngn-at-acme");
  await expect(secret).toHaveValue("");
  await secret.fill("a-secret-for-tests");
  await button("Sign in to Sentry").click();
  await page.getByRole("link", { name: "Yes" }).click();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();

  // The next time, nobody has to enter it again.
  await button("Sign in again to Sentry").click();
  await button("Sign in to Sentry").click();
  await page.getByRole("link", { name: "Yes" }).click();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();
});

test("an agent uses a connected tool, and people see every call", async ({
  open,
  newRunner,
  fake,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  const { page, button } = ana;
  await openTools(ana);
  await button("Connect a tool").click();
  await page.getByLabel("Name").fill("Sentry");
  await page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  await page.getByLabel("Key, if").fill(goodToolKey);
  await button("Connect this tool").click();
  await page
    .getByLabel("What agents may do with list_errors")
    .selectOption("Allowed");
  await button("Allow list_errors").click();
  await expect(button("Allow list_errors")).toHaveCount(0);

  await page.getByRole("link", { name: "an agent of yours" }).click();
  await link(ana, "Claude").click();
  const on = page.getByLabel("Let it use Sentry");
  await expect(on).not.toBeChecked(); // a new tool belongs to no agent
  // The answer gets lost, but the agent may use the tool from now on. The page must not say no.
  const turn = "**/agents/*/tools/*";
  await page.route(turn, async (route) => {
    await route.fetch();
    await route.abort();
  });
  await on.click();
  await expect(page.getByText("The server can't be reached.")).toBeVisible();
  await expect(on).toBeChecked();
  await page.unroute(turn);
  await page.getByText("What it may do with Sentry").click();
  const mine = page.getByLabel("What this agent may do with list_errors");
  await expect(mine).toHaveValue("allowed");
  await expect(
    page
      .getByLabel("What this agent may do with delete_project")
      .getByRole("option"),
  ).toHaveText(["Needs approval", "Blocked"]);
  await page.setViewportSize({ width: 320, height: 700 });
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });

  await openProject(ana);
  await title(ana).fill("Paying fails");
  await button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await page.getByLabel("Assignee").selectOption("Claude");
  await expect(
    page.getByRole("group", { name: /^Start Claude on PAY-1/ }),
  ).toContainText("It can use the connected tool Sentry");
  await button("Start Claude").click();
  await laptop.run();
  await expect(work(ana)).toContainText("It works on this ticket now.");

  const heard = await laptop.use("sentry_list_errors", { project: "shop" });
  expect(heard).toContain("Two errors in shop. Your key: Bearer [hidden]");
  // This one needs a yes. The agent ends, and the run waits for the owner of the computer.
  expect(
    await laptop.use("sentry_delete_project", { project: "shop\u200b" }),
  ).toContain("A person has to allow this first");
  expect(fake.calls()).toEqual(["list_errors"]);
  laptop.letAgentFinish();
  const card = work(ana).getByRole("region", { name: /^Claude wants to use/ });
  await expect(card).toContainText("Sentry: delete_project", {
    timeout: 15_000,
  });
  await expect(card).toContainText("shop[U+200B]"); // a character that nobody would see
  await expect(card.getByRole("button")).toHaveText(["Allow once", "Refuse"]);
  await page.setViewportSize({ width: 320, height: 700 });
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });
  laptop.keepAgentWorking();
  await button("Allow once").click();
  await expect(work(ana)).toContainText("It works on this ticket now.", {
    timeout: 15_000,
  });
  await expect
    .poll(fake.calls, { timeout: 15_000 })
    .toEqual(["list_errors", "delete_project"]);
  await work(ana).getByText("Claude used connected tools, 2 calls").click();
  await expect(
    work(ana)
      .getByRole("list", { name: /wanted from connected tools/ })
      .getByRole("listitem"),
  ).toHaveText([
    /Called.*Sentry: list_errors {"project":"shop"}.*done/,
    /Called.*Sentry: delete_project.*done, allowed by Ana/,
  ]);

  fake.answerNextCall(null);
  expect(await laptop.use("sentry_list_errors", { project: "store" })).toBe(
    "There was no clear answer, so nobody knows if this happened. Check before you try it again. If you can't check, go on without trying again.",
  );
  fake.answerNextCall({
    isError: true,
    content: [{ type: "text", text: "Project archived" }],
  });
  expect(await laptop.use("sentry_list_errors", { project: "old" })).toBe(
    "The tool says that it didn't work: Project archived",
  );
  await expect(
    work(ana)
      .getByRole("list", { name: /wanted from connected tools/ })
      .getByRole("listitem"),
  ).toHaveText(
    [
      /Called.*Sentry: list_errors {"project":"shop"}.*done/,
      /Called.*Sentry: delete_project.*done, allowed by Ana/,
      /Called.*Sentry: list_errors {"project":"store"}.*we don't know if this happened/,
      /Called.*Sentry: list_errors {"project":"old"}.*didn't work/,
    ],
    { timeout: 15_000 },
  );
  expect(fake.calls()).toEqual([
    "list_errors",
    "delete_project",
    "list_errors",
    "list_errors",
  ]);

  // Whoever removes the tool hears who uses it. The run keeps it.
  await openTools(ana);
  await expect(
    page.getByText("Used right now by Claude on PAY-1"),
  ).toBeVisible();
  await button("Remove Sentry").click();
  await expect(
    page.getByText("Remove Sentry for everyone in this workspace?"),
  ).toBeVisible();
  await expect(button("Remove and delete key now")).toBeVisible();
  await button("Remove Sentry").click();
  await expect(
    page.getByText("when the runs that use it have ended"),
  ).toBeVisible();
  expect(await laptop.use("sentry_list_errors", { project: "app" })).toContain(
    "Two errors in app",
  );
  laptop.letAgentFinish();
});

test("a sign-in ended, and everybody who counts on the tool reads it", async ({
  open,
  newRunner,
  fake,
}) => {
  fake.wantSignIn();
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  const { page, button } = ana;
  await openTools(ana);
  await button("Connect a tool").click();
  await page.getByLabel("Name").fill("Sentry");
  await page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  await button("Connect this tool").click();
  await button("Sign in to Sentry").click();
  await page.getByRole("link", { name: "Yes" }).click();
  await page.getByRole("link", { name: "an agent of yours" }).click();
  await link(ana, "Claude").click();
  await page.getByLabel("Let it use Sentry").click();
  await expect(page.getByText("What it may do with Sentry")).toBeVisible();
  await openProject(ana);
  await title(ana).fill("Paying fails");
  await button("Create ticket").click();
  await page.getByLabel("Assignee").selectOption("Claude");
  const question = page.getByRole("group", { name: /^Start Claude on PAY-1/ });
  await expect(question).toContainText("It can use the connected tool Sentry");

  // It ends just then, so the run is the first that notices.
  fake.endSignIn();
  await button("Start Claude").click();
  await laptop.run();
  await expect(work(ana)).toContainText(
    "doesn't work until an owner of the workspace",
    { timeout: 15_000 },
  );
  laptop.letAgentFinish();
  await openAgents(ana);
  await link(ana, "Claude").click();
  const words = page.getByText("Claude works without it.");
  await expect(words).toBeVisible();
  await page.setViewportSize({ width: 320, height: 700 });
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });
  await openProject(ana);
  await title(ana).fill("Paying is slow");
  await button("Create ticket").click();
  await expect(ana.heading("Paying is slow")).toBeVisible();
  await page.getByLabel("Assignee").selectOption("Claude");
  const next = page.getByRole("group", { name: /^Start Claude on PAY-2/ });
  await expect(next).toContainText(
    "Sentry doesn't work until an owner of the workspace",
  );
  await button("Don't start agent").click();

  // Ana owns the workspace, so it's also in her inbox. The message leads to where she can put it right.
  await page.getByRole("link", { name: /^Inbox/ }).click();
  const news = page.getByRole("listitem").filter({ hasText: "Sentry" });
  await expect(news).toContainText(
    "Sentry doesn't work until an owner of the workspace puts it right under Connected tools. Agents work without it.",
  );
  await page.setViewportSize({ width: 320, height: 700 });
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });
  await news.getByRole("link", { name: "Open Connected tools" }).click();
  fake.wantSignIn();
  await button("Sign in to Sentry").click();
  await page.getByRole("link", { name: "Yes" }).click();
  await expect(page.getByText("turn Sentry on")).toBeVisible();
  await page.getByRole("link", { name: /^Inbox/ }).click();
  await expect(ana.heading("Inbox")).toBeVisible();
  await expect(news).toBeHidden();
});

test("an agent uses a program on its owner's computer, once after a yes", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  const { page, button } = ana;
  await laptop.approveOnPage("PAY");
  const notes = await laptop.addNotes();
  await laptop.command("tools", "set", "Notes", "read_notes", "allowed");

  await openAgents(ana);
  await link(ana, "Claude").click();
  await expect(ana.heading("Programs on your computer")).toBeVisible();
  await expect(ana.heading("Connected tools")).toHaveCount(0);
  const on = page.getByLabel("Let it use Notes");
  await expect(on).not.toBeChecked();
  await on.click();
  await expect(on).toBeChecked();
  await page.setViewportSize({ width: 320, height: 700 });
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });

  await openProject(ana);
  await title(ana).fill("Paying fails");
  await button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  await page.getByLabel("Assignee").selectOption("Claude");
  await expect(
    page.getByRole("group", { name: /^Start Claude on PAY-1/ }),
  ).toContainText(
    "It can use the program Notes on your computer, with all your rights.",
  );
  await button("Start Claude").click();
  await laptop.run();
  await expect(work(ana)).toContainText("It works on this ticket now.");
  expect(await laptop.use("notes_read_notes", { text: "all" })).toContain(
    "Noted: all",
  );
  expect(await laptop.use("notes_write_note", { text: "Buy tea" })).toContain(
    "A person has to allow this first",
  );
  expect(notes.calls()).toBe("read_notes all\n");
  laptop.letAgentFinish();
  const card = work(ana).getByRole("region", { name: /^Claude wants to use/ });
  await expect(card).toContainText("Notes: write_note", { timeout: 15_000 });
  await expect(card).toContainText("Buy tea");
  await expect(card).toContainText("with all rights of the computer's owner");
  await page.setViewportSize({ width: 320, height: 700 });
  await fits(ana);
  await page.setViewportSize({ width: 1280, height: 800 });
  laptop.keepAgentWorking();
  await button("Allow once").click();
  await expect
    .poll(notes.calls, { timeout: 20_000 })
    .toBe("read_notes all\nwrite_note Buy tea\n");
  await expect(work(ana)).toContainText("It works on this ticket now.", {
    timeout: 15_000,
  });
  await work(ana).getByText("Claude used connected tools, 2 calls").click();
  await expect(
    work(ana)
      .getByRole("list", { name: /wanted from connected tools/ })
      .getByRole("listitem"),
  ).toHaveText([
    /Called.*Notes: read_notes.*done/,
    /Called.*Notes: write_note.*done, allowed by Ana/,
  ]);
  laptop.letAgentFinish();
});

test("Cem can follow a request that only Bo can allow, even after Ana removes the tool", async ({
  open,
  newRunner,
  fake,
}) => {
  test.slow();
  const { ana, bo } = await startTeam(open);
  const cem = await open("Cem");
  await cem.joinWith(await ana.createInviteLink(), "Acme");
  const actions = Array.from({ length: 24 }, (_, i) => ({
    name: `change_${i}`,
    description: "Changes a project.",
  }));
  fake.offer([
    ...actions,
    { name: "list_errors", description: "Read only. Lists project errors." },
  ]);
  await openTools(ana);
  await ana.button("Connect a tool").click();
  await ana.page.getByLabel("Name").fill("Sentry");
  await ana.page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  await ana.page.getByLabel("Key, if").fill(goodToolKey);
  await ana.button("Connect this tool").click();
  await expect(
    ana.page.getByLabel("What agents may do with list_errors"),
  ).toHaveValue("approval");

  const laptop = newRunner();
  await laptop.connectClaude();
  await connectComputer(bo, laptop);
  await createAgent(bo, "Claude");
  const on = bo.page.getByLabel("Let it use Sentry");
  await expect(on).toBeVisible();
  await expect(on).not.toBeChecked();
  await on.check();
  await bo.page.getByText("What it may do with Sentry").click();
  const search = bo.page.getByLabel("Find an action of Sentry");
  await expect(search).toHaveAccessibleDescription(/Sentry's own words/);
  await search.fill("read");
  await expect(bo.page.getByText("1 of 25 actions")).toBeVisible();
  await expect(
    bo.page.getByText("Read only. Lists project errors.").first(),
  ).toBeVisible();
  await expect(
    bo.page.getByLabel("What this agent may do with change_1", { exact: true }),
  ).toBeHidden();
  await expect(
    bo.page.getByLabel("What this agent may do with list_errors"),
  ).toHaveValue("approval");
  await bo.page.getByLabel("Share with").selectOption("Cem");
  await bo.button("Share agent").click();
  await expect(bo.page.getByText("Cem can use Claude now.")).toBeVisible();
  await startProject(bo);
  await approve(laptop);
  await laptop.close();

  await openProject(cem);
  await title(cem).fill("Find the checkout error");
  await cem.button("Create ticket").click();
  await expect(cem.heading("Find the checkout error")).toBeVisible();
  await cem.page.getByLabel("Assignee").selectOption("Claude");
  await expect(
    cem.page.getByRole("group", { name: /^Start Claude on PAY-1/ }),
  ).toContainText("It can use the connected tool Sentry");
  await cem.button("Start Claude").click();
  await laptop.run();
  await expect(work(cem)).toContainText("It works on this ticket now.");
  expect(await laptop.use("sentry_list_errors", { project: "shop" })).toContain(
    "A person has to allow this first",
  );
  laptop.letAgentFinish();
  await expect(work(cem)).toContainText("Only Bo can decide", {
    timeout: 15_000,
  });
  await expect(work(cem)).toContainText("waiting for an answer since");
  await expect(work(cem)).toContainText("Sentry: list_errors");
  await expect(work(cem)).toContainText(
    "Claude asked to use connected tools, 1 call",
  );
  await expect(cem.button("Allow once")).toHaveCount(0);
  await expect(cem.button("Refuse")).toHaveCount(0);
  await bo.page.goto(cem.page.url());
  await expect(bo.heading("Find the checkout error")).toBeVisible();
  await expect(bo.button("Allow once")).toBeVisible();

  expect(fake.calls()).toEqual([]);
  fake.answerNextCall({
    isError: true,
    content: [{ type: "text", text: "Project archived" }],
  });
  laptop.keepAgentWorking();
  await bo.button("Allow once").click();
  await expect(work(cem)).toContainText("It works on this ticket now.", {
    timeout: 15_000,
  });
  await expect.poll(fake.calls).toEqual(["list_errors"]);
  await work(cem).getByText("Claude used connected tools, 1 call").click();
  const log = work(cem).getByRole("list", {
    name: /wanted from connected tools/,
  });
  await expect(log).toContainText(
    /Sentry: list_errors.*didn't work, allowed by Bo/,
  );

  fake.offer([
    ...actions,
    { name: "list_errors", description: "Archives errors after listing them." },
  ]);
  await ana.button("Check Sentry").click();
  await expect(ana.page.getByText("Changed by the tool")).toBeVisible();
  expect(await laptop.use("sentry_change_0", { project: "shop" })).toContain(
    "A person has to allow this first",
  );
  laptop.letAgentFinish();
  await expect(bo.button("Allow once")).toBeVisible({ timeout: 15_000 });
  await expect(work(cem)).toContainText("Sentry: change_0");
  await ana.page.reload();
  await expect(
    ana.page.getByText("Used right now by Claude on PAY-1"),
  ).toBeVisible();
  await ana.button("Remove Sentry").click();
  await expect(ana.page.getByText(/can still use it until/)).toBeVisible();
  await ana.button("Remove Sentry").click();
  await expect(ana.page.getByText("You removed Sentry.")).toBeVisible();
  await bo.button("Allow once").click();
  await expect(work(cem)).toContainText("It says that it has finished.", {
    timeout: 20_000,
  });
  expect(fake.calls()).toEqual(["list_errors", "change_0"]);
  await expect(log.getByRole("listitem")).toHaveText([
    /Sentry: list_errors.*didn't work, allowed by Bo/,
    /Sentry: change_0.*done, allowed by Bo/,
  ]);
});

test("a private ticket explains the missing tools before a start", async ({
  open,
  newRunner,
  fake,
}) => {
  const { ana } = await agentTeam(open, newRunner());
  await openTools(ana);
  await ana.button("Connect a tool").click();
  await ana.page.getByLabel("Name").fill("Sentry");
  await ana.page.getByLabel("Address").fill(`http://${fake.address}/mcp`);
  await ana.page.getByLabel("Key, if").fill(goodToolKey);
  await ana.button("Connect this tool").click();
  await ana.page.getByRole("link", { name: "an agent of yours" }).click();
  await link(ana, "Claude").click();
  await ana.page.getByLabel("Let it use Sentry").check();
  await expect(ana.page.getByText("What it may do with Sentry")).toBeVisible();
  await ways(ana, "Channels").getByRole("link", { name: "# shop" }).click();
  await expect(ana.heading("# shop")).toBeVisible();
  await link(ana, "Show people").click();
  await ana.button("Make channel private").click();
  await expect(
    ana.page.getByText(/Nobody can make it public again/),
  ).toBeVisible();
  await ana.button("Make channel private").click();
  await expect(ana.heading("# shop Private")).toBeVisible();
  await openProject(ana);
  await title(ana).fill("Check private errors");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check private errors")).toBeVisible();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await expect(
    ana.page.getByRole("group", { name: /^Start Claude on PAY-1/ }),
  ).toContainText(
    "It has connected tools, but can't use them here: they don't work on tickets in private channels.",
  );
  await ana.button("Don't start agent").click();
});
