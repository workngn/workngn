import { expect, type Page, type Route } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  fits,
  lines,
  link,
  main,
  openAgents,
} from "./agentPages";
import { type NewRunner, type Open, startTeam, test } from "./journey";
import type { Person } from "./person";
import { missSignOut, signIn, signOut } from "./signing";
import { afterAnswer } from "./wait";

// What someone types about an agent is never lost, cut or silently replaced.

const nameOf = ({ page }: Person) => page.getByLabel("Name");
const textOf = ({ page }: Person) =>
  page.getByRole("textbox", { name: "Instructions" });

/** Ana, alone in Acme, with one computer. */
async function startAlone(open: Open, newRunner: NewRunner) {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const runner = newRunner();
  await connectComputer(ana, runner);
  return { ana, runner };
}
async function openNew(person: Person) {
  await openAgents(person);
  await link(person, "Create an agent").click();
  await expect(person.heading("Create an agent")).toBeVisible();
}

/** The next change reaches the server, but its answer only comes when the test says so. */
async function holdAnswer(page: Page) {
  let release = (_: "answer" | "lose") => {};
  const decided = new Promise<"answer" | "lose">((go) => {
    release = go;
  });
  let arrived = () => {};
  const held = new Promise<void>((go) => {
    arrived = go;
  });
  let done = false;
  const hold = async (route: Route) => {
    if (done || route.request().method() === "GET") return route.fallback();
    done = true;
    const response = await route.fetch();
    arrived();
    const lost = (await decided) === "lose";
    await (lost ? route.abort() : route.fulfill({ response })).catch(() => {});
  };
  const address = /\/agents(\/[^/]+)?$/;
  await page.route(address, hold);
  return { held, release: (how: "answer" | "lose") => release(how) };
}

test("a draft waits while someone looks at other pages", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startAlone(open, newRunner);
  await openNew(ana);
  const tool = ana.page.getByLabel("Coding tool");
  await expect(tool.locator("option:checked")).toHaveText("Claude Code");
  await expect(tool.locator("option:disabled")).toHaveCount(2); // Codex and OpenCode
  await expect(tool).not.toContainText("Kimi"); // only where a computer can start it
  await expect(
    ana.page.getByLabel("Model", { exact: true }).locator("option:checked"),
  ).toHaveText("Tool's default");
  await nameOf(ana).fill("Claude");
  await textOf(ana).fill("Be brief.");
  await link(ana, "Members").click();
  await openNew(ana);
  await expect(nameOf(ana)).toHaveValue("Claude");
  await ana.page.goBack();
  await expect(ana.heading("Agents")).toBeVisible();
  await ana.page.goForward();
  await expect(textOf(ana)).toHaveValue("Be brief.");
  const model = ana.page.getByLabel("Model", { exact: true });
  const fullName = ana.page.getByLabel("Full name of the model");
  await model.selectOption("Another one, by its full name");
  await ana.page.getByLabel("Thinking level").selectOption("High");
  await ana.button("Create agent").click(); // the name isn't there yet
  await expect(main(ana)).toContainText("has no model with this name");
  await fullName.fill("claude-opus-5-6");
  await ana.button("Create agent").click();
  await expect(main(ana)).toContainText("You created Claude.");
  await expect(main(ana)).toContainText("claude-opus-5-6");
  await expect(main(ana)).toContainText("High");

  // The same for a change.
  await link(ana, "Edit agent").click();
  await textOf(ana).fill("Be kind.");
  await link(ana, "Computers").click();
  await openAgents(ana);
  await link(ana, "Claude").click();
  await expect(main(ana)).toContainText("changes to this agent that aren't");
  await expect(link(ana, "See your changes")).toBeInViewport(); // without scrolling
  await link(ana, "See your changes").click();
  await expect(textOf(ana)).toHaveValue("Be kind.");
  await link(ana, "Cancel").click(); // the one way to throw it away
  await ana.button("Keep editing").click();
  await expect(textOf(ana)).toHaveValue("Be kind.");
  await link(ana, "Cancel").click();
  await ana.button("Discard changes").click();
  await expect(ana.heading("Claude Agent")).toBeVisible();
  await expect(main(ana)).not.toContainText("aren't saved");
  await link(ana, "Edit agent").click();
  await link(ana, "Cancel").click();
  await expect(ana.heading("Claude Agent")).toBeVisible();
  await openNew(ana);
  await expect(nameOf(ana)).toHaveValue("");
});

test("losing the only computer keeps the form, and says what to do", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await connectComputer(bo, newRunner());
  await openNew(bo);
  await nameOf(bo).fill("Claude");
  await link(ana, "Computers").click();
  const disconnect = lines(ana).getByRole("button", { name: /^Disconnect/ });
  await disconnect.click();
  await disconnect.click();
  await expect(main(bo)).toContainText("You have no connected computer.");
  await expect(nameOf(bo)).toHaveValue("Claude");
  await bo.button("Create agent").click();
  await expect(main(bo)).toContainText("Connect a computer first.");
  await fits(bo);

  // The form's own link leads away, and he finds his text again afterwards.
  await link(bo, "Connect a computer").click();
  await connectComputer(bo, newRunner());
  await openNew(bo);
  await expect(nameOf(bo)).toHaveValue("Claude");
  await bo.button("Create agent").click();
  await expect(main(bo)).toContainText("You created Claude.");
});

test("an old tab doesn't overwrite what a newer one saved", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startAlone(open, newRunner);
  await createAgent(ana, "Claude");
  await link(ana, "Edit agent").click();
  await expect(textOf(ana)).toBeVisible();
  const other = await ana.page.context().newPage();
  const saveThere = async (text: string) => {
    await other.goto(ana.page.url());
    await other.getByLabel("Instructions").fill(text);
    await other.getByRole("button", { name: "Save changes" }).click();
    await expect(other.getByText("You changed")).toBeVisible();
  };
  // She only changes the name here, so the new instructions stay.
  await nameOf(ana).fill("Zoe");
  await saveThere("From the other tab");
  await ana.button("Save changes").click();
  await expect(main(ana)).toContainText("You changed Zoe.");
  await expect(main(ana)).toContainText("From the other tab");

  // Both changed the instructions. This tab doesn't know until it is refused.
  await link(ana, "Edit agent").click();
  await textOf(ana).fill("From this tab");
  const isList = /\/agents$/;
  const workspace = new URL(ana.page.url()).pathname.split("/")[2];
  const old = await ana.page.request.get(
    `/api/v1/workspaces/${workspace}/agents`,
  );
  const body = await old.text();
  const json = "application/json";
  await ana.page.route(isList, (route) =>
    route.fulfill({ body, contentType: json }),
  );
  const looked = ana.page.waitForResponse(isList);
  await saveThere("Newer");
  await looked;
  await ana.page.unroute(isList);
  await ana.button("Save changes").click();
  await expect(main(ana)).toContainText("Nothing was saved.");
  const versions = ana.page.getByRole("group", {
    name: "Two versions of the instructions",
  });
  await expect(versions).toContainText("Newer");
  await expect(textOf(ana)).toHaveValue("From this tab");
  await ana.button("Use the saved instructions").click();
  await ana.button("Keep editing").click();
  await expect(textOf(ana)).toHaveValue("From this tab");
  await ana.button("Use the saved instructions").click();
  await ana.button("Use the saved instructions").click();
  await expect(textOf(ana)).toHaveValue("Newer");
  await expect(ana.button("Save changes")).toBeFocused();
  await expect(main(ana)).not.toContainText("Nothing was saved.");

  // This time it hears about it while she types, and she wants her own text.
  await textOf(ana).fill("Mine");
  await saveThere("Newest");
  await expect(versions).toContainText("Newest");
  await ana.button("Keep my instructions").click();
  await expect(versions).toHaveCount(0);
  await ana.button("Save changes").click();
  await expect(main(ana)).toContainText("You changed Zoe.");
  await ana.page.reload();
  await expect(main(ana)).toContainText("Mine");
  await expect(main(ana)).not.toContainText("You changed"); // that was before
});

test("a long text is never cut", async ({ open, newRunner }) => {
  const { ana } = await startAlone(open, newRunner);
  await openNew(ana);
  await nameOf(ana).fill("Claude");
  await textOf(ana).fill("a".repeat(10_001));
  await ana.button("Create agent").click();
  await expect(main(ana)).toContainText("That's 10,001 characters.");
  await expect(textOf(ana)).toHaveValue("a".repeat(10_001));
  await textOf(ana).fill("😀".repeat(10_000)); // each counts once
  await ana.button("Create agent").click();
  await expect(main(ana)).toContainText("You created Claude.");
});

test("trying again after a lost answer finds the same agent", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startAlone(open, newRunner);
  await openNew(ana);
  await nameOf(ana).fill("Claude");
  const creating = await holdAnswer(ana.page);
  await ana.button("Create agent").click();
  await creating.held;
  creating.release("lose");
  await expect(main(ana)).toContainText("The server can't be reached.");
  await textOf(ana).fill("Be brief."); // the agent that is there doesn't have this
  await ana.button("Create agent").click();
  await expect(ana.heading("Edit Claude")).toBeVisible();
  await expect(main(ana)).toContainText("aren't saved yet");
  await expect(textOf(ana)).toHaveValue("Be brief.");
  await ana.button("Save changes").click();
  await expect(main(ana)).toContainText("You changed Claude.");
  await expect(main(ana)).toContainText("Be brief.");
  await openAgents(ana);
  await expect(lines(ana)).toHaveCount(1);
});

test("a refusal waits for someone who left during the save", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startAlone(open, newRunner);
  await createAgent(ana, "Claude");
  await openNew(ana);
  await nameOf(ana).fill("claude");
  const creating = await holdAnswer(ana.page);
  await ana.button("Create agent").click();
  await creating.held;
  await link(ana, "Members").click();
  creating.release("answer");
  await openNew(ana);
  await expect(main(ana)).toContainText("You already have an agent");
  await expect(nameOf(ana)).toHaveValue("claude");

  // If it works, she stays where she is by then.
  await nameOf(ana).fill("Reviewer");
  const again = await holdAnswer(ana.page);
  await ana.button("Create agent").click();
  await again.held;
  await openAgents(ana);
  await afterAnswer(
    ana.page,
    ana.page.waitForResponse(
      (reply) =>
        reply.request().method() === "POST" && reply.url().endsWith("/agents"),
    ),
    () => again.release("answer"),
  );
  await expect(ana.heading("Agents")).toBeVisible();
  await link(ana, "Reviewer").click();

  await link(ana, "Edit agent").click();
  await nameOf(ana).fill("Claude");
  const changing = await holdAnswer(ana.page);
  await ana.button("Save changes").click();
  await changing.held;
  await openAgents(ana);
  changing.release("answer");
  await link(ana, "Reviewer").click();
  await expect(main(ana)).toContainText("You already have an agent");
});

test("a half-finished agent comes back only to its writer", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  await connectComputer(ana, newRunner());
  const { page } = ana;
  await page.routeWebSocket(/\/live/, () => {}); // so nothing warns this tab
  await missSignOut(page);
  await page.reload();
  await openNew(ana);
  await nameOf(ana).fill("Secret plan");
  const other = await page.context().newPage();
  await other.goto(new URL("/", page.url()).href);
  await signOut(other);
  await signIn(other, "bo");

  // Bo owns this browser now. Ana's page can't create anything in his name.
  const refused = page.waitForResponse(
    (response) => response.request().method() === "POST",
  );
  await ana.button("Create agent").click();
  expect((await refused).status()).toBe(401);
  await expect(page.getByText("Ana has unsent text here.")).toBeVisible();
  await ana.button("Continue as Bo").click();
  // Bo has no computer, so his page offers no "Create an agent". He goes to the form's
  // address, without loading the page again: what Ana typed is still in this tab.
  await openAgents(ana);
  await page.evaluate(() => {
    history.pushState(null, "", `${location.pathname}/new`);
    dispatchEvent(new PopStateEvent("popstate"));
  });
  await expect(page.getByText("Secret plan")).toHaveCount(0);
  await expect(ana.heading("Connect a computer first")).toBeVisible();
  await openAgents(bo);
  await expect(bo.heading("No agents yet")).toBeVisible();

  await signOut(page);
  await signIn(page, "ana");
  await openNew(ana);
  await expect(nameOf(ana)).toHaveValue("Secret plan");
  await expect(main(ana)).toContainText("You were signed out.");
  await ana.button("Create agent").click();
  await expect(main(ana)).toContainText("You created Secret plan.");
});

test("archiving in another tab keeps the draft and keyboard focus", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startAlone(open, newRunner);
  await createAgent(ana, "Scout");
  const other = await ana.page.context().newPage();
  await other.goto(ana.page.url());
  await link(ana, "Edit agent").click();
  const instructions = textOf(ana);
  await instructions.fill("Check the tests.");
  const archive = other.getByRole("button", { name: "Archive agent" });
  await archive.click();
  await archive.click();
  const notice = main(ana).getByRole("alert");
  await expect(notice).toContainText("This agent was archived.");
  await expect(instructions).toBeFocused();
  await expect(instructions).toHaveValue("Check the tests.");
  await expect(ana.button("Save changes")).toHaveCount(0);
  await other.getByRole("button", { name: "Restore agent" }).click();
  await expect(notice).toHaveCount(0);
  await expect(ana.button("Save changes")).toBeEnabled();
  await expect(instructions).toHaveValue("Check the tests.");
  await other.close();
});
