import { expect } from "@playwright/test";
import { escapeFromWords, fits, link, openAgents } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { type FakeTool, goodToolKey, startFakeTool } from "./connectedTool";
import { startTeam, test as withoutTool } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { openProject, title } from "./ticketing";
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
  await expect(page.getByText("You connected Sentry.")).toBeVisible();
  await expect(button("Connect a tool")).toBeFocused();

  // The wrong key, and then the right one.
  await button("Check Sentry").click();
  await expect(page.getByRole("alert")).toContainText("Sentry refused the key");
  await button("Replace key of Sentry").click();
  await page.getByLabel("Key, if").fill(goodToolKey);
  await button("Replace key of Sentry").click();
  await expect(page.getByText("Not checked")).toBeVisible();
  await button("Check Sentry").click();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();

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
  await button("Check Sentry").click();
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
  await button("Check Sentry").click();
  await page
    .getByLabel("What agents may do with list_errors")
    .selectOption("Allowed");
  await button("Allow list_errors").click();
  await expect(button("Allow list_errors")).toHaveCount(0);

  await openAgents(ana);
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

  // Whoever removes the tool hears who uses it. The run keeps it.
  await openTools(ana);
  await expect(
    page.getByText("Used right now by Claude on PAY-1"),
  ).toBeVisible();
  await button("Remove Sentry").click();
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
