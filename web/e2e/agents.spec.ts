import { expect } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  fits,
  lines,
  link,
  main,
  notYet,
  openAgents,
  warning,
} from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { openProject, startProject, title } from "./ticketing";

test("Bo prepares an agent, and Ana sees its state change", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  const runner = newRunner();
  await openAgents(ana);
  await expect(ana.heading("No agents yet")).toBeVisible();
  await openAgents(bo);
  await expect(main(bo)).toContainText(notYet);

  // An agent needs a computer first.
  await expect(main(bo)).toContainText("Connect your computer first");
  await expect(link(bo, "Create an agent")).toHaveCount(0);
  await expect(link(bo, "Connect a computer")).toBeVisible();
  await connectComputer(bo, runner);
  await openAgents(bo);
  await link(bo, "Create an agent").click();
  await expect(bo.heading("Create an agent")).toBeFocused();
  await expect(main(bo)).toContainText(notYet);
  await expect(bo.page.getByLabel("Computer")).not.toHaveValue(""); // his only one
  const instructions = bo.page.getByLabel("Instructions");
  await expect(instructions).toHaveAccessibleDescription(warning);
  await bo.page.getByLabel("Name").fill("Claude");
  await instructions.fill("Run the tests.\nBe kind.");
  await bo.button("Create agent").click();

  // The word is read aloud with the name. The drawing is only for the eyes.
  await expect(bo.heading("Claude Agent")).toBeFocused();
  await expect(main(bo)).toContainText("You created Claude.");
  await expect(main(bo)).toContainText("Run the tests.\nBe kind.", {
    useInnerText: true,
  });
  await expect(main(bo)).toContainText(warning);

  // Ana sees it at once, with its owner, and can only read.
  await expect(lines(ana)).toHaveText(/Claude.*Agent.*Bo.*Online/);
  await runner.close();
  await expect(lines(ana)).toContainText("Computer is offline");
  await expect(lines(ana)).toContainText(/Last seen \d?\d:\d\d/);
  await expect(main(bo)).toContainText("Computer is offline");
  await link(ana, "Claude").click();
  await expect(ana.heading("Claude Agent")).toBeFocused();
  await expect(main(ana)).toContainText("Be kind.");
  await expect(main(ana)).toContainText("Claude can't use the workspace.");
  await expect(main(ana).getByRole("button")).toHaveCount(0);
  await expect(link(ana, "Edit agent")).toHaveCount(0);
  const { pathname } = new URL(ana.page.url());
  await ana.page.goto(`${pathname}/edit`); // she can't get there by hand either
  await expect(ana.heading("Claude Agent")).toBeVisible();
  await expect(ana.page).toHaveURL(new RegExp(`${pathname}$`));
  await expect(main(ana)).toContainText("Only Bo can edit this agent.");

  await link(bo, "Edit agent").click();
  await expect(bo.heading("Edit Claude")).toBeFocused();
  await expect(bo.page.getByLabel("Name")).toHaveValue("Claude");
  await bo.page.getByLabel("Instructions").fill("Write small changes.");
  await bo.button("Save changes").click();
  await expect(main(bo)).toContainText("You changed Claude.");
  await expect(main(ana)).toContainText("Write small changes.");
});

test("an agent outlives its computer, and can be archived", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await bo.page.setViewportSize({ width: 320, height: 640 }); // the narrowest phone
  await connectComputer(bo, newRunner());
  await openAgents(bo);
  await fits(bo);
  await link(bo, "Create an agent").click();
  await fits(bo);
  const long = "W".repeat(80);
  await bo.page.getByLabel("Name").fill(long);
  await bo.button("Create agent").click();
  await expect(bo.heading(`${long} Agent`)).toBeVisible();
  await fits(bo);
  await link(bo, "Edit agent").click();
  await bo.page.getByLabel("Name").fill("Claude");
  await bo.button("Save changes").click();
  await openAgents(ana);

  // Ana disconnects the computer. The agent stays, and waits for another one.
  await link(ana, "Computers").click();
  const disconnect = lines(ana).getByRole("button", { name: /^Disconnect/ });
  await disconnect.click();
  await disconnect.click();
  await expect(main(bo)).toContainText("Needs a computer");
  await openAgents(ana);
  await expect(lines(ana)).toContainText("Needs a computer");
  await expect(link(ana, /^Choose a computer/)).toHaveCount(0); // it isn't hers
  await openAgents(bo);
  await fits(bo);
  await link(bo, /^Choose a computer/).click();
  await expect(main(bo)).toContainText("Connect a computer"); // he has no other
  await connectComputer(bo, newRunner());
  await openAgents(bo);
  await link(bo, /^Choose a computer/).click();
  const choice = bo.page.getByLabel("Computer");
  await expect(choice).toHaveValue(""); // nothing moves unless he says where
  const move = "If Claude moves, a run that waits for an answer stops";
  await expect(main(bo)).not.toContainText(move);
  await choice.selectOption({ index: 1 });
  await expect(main(bo)).toContainText(move);
  await fits(bo);
  await bo.button("Save changes").click();
  await expect(main(bo)).toContainText("Online");
  await expect(lines(ana)).toContainText("Online");

  const archive = bo.button("Archive agent");
  await expect(main(bo)).toContainText("You changed Claude.");
  await archive.click();
  await expect(main(bo)).not.toContainText("You changed Claude."); // old news
  const keep = bo.button("Keep agent");
  await expect(keep).toBeFocused(); // so that Enter does no harm
  await fits(bo);
  await keep.click();
  await expect(archive).toBeFocused();
  await archive.click();
  await archive.click(); // now it's the answer
  await expect(main(bo)).toContainText("You archived Claude.");
  await expect(bo.heading("Claude Agent")).toBeFocused();
  await expect(link(bo, "Edit agent")).toHaveCount(0);
  await expect(ana.heading("No agents in use")).toBeVisible();
  await expect(lines(ana)).toHaveCount(0);
  await ana.button("Show archived agents (1)").click();
  await expect(lines(ana)).toHaveText(/Claude.*Agent.*Bo.*Archived/);
  await bo.button("Restore agent").click();
  await expect(main(bo)).toContainText("You restored Claude.");
  await expect(lines(ana)).toContainText("Online");
  await expect(ana.button("Show archived agents (1)")).toHaveCount(0);
});

test("the list hears about removed people, and catches up after a gap", async ({
  open,
  newRunner,
  server,
}) => {
  const { ana, bo } = await startTeam(open);
  const [anas, bos] = [newRunner(), newRunner()];
  await connectComputer(ana, anas);
  await connectComputer(bo, bos);
  await createAgent(bo, "Bo's");
  await openAgents(ana);
  await openAgents(bo);
  await expect(lines(bo)).toContainText("Online");

  // Nobody announces that the computers didn't come back. The page has to look by itself.
  await Promise.all([server.kill(), anas.kill(), bos.kill()]);
  await server.start();
  await expect(lines(bo)).toContainText("offline", { timeout: 30_000 });

  await createAgent(ana, "Ana's");
  await openAgents(ana);
  await expect(lines(ana)).toHaveCount(2);
  const removal = await ana.page.context().newPage();
  await removal.goto(ana.page.url().replace(/agents$/, "members"));
  await removal.getByRole("button", { name: "Remove Bo" }).click();
  await removal.getByRole("button", { name: "Remove Bo" }).click();
  await expect(lines(ana)).toHaveCount(1);
  await expect(ana.button("Show archived agents (1)")).toBeVisible();
});

/** The people under "Who may use it". */
const users = (person: Person) =>
  person.page
    .getByRole("region", { name: "Who may use it" })
    .getByRole("listitem");

test("Bo shares his agent with Ana, and takes it back", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await connectComputer(bo, newRunner());
  await createAgent(bo, "Claude");
  await openAgents(ana);
  await expect(lines(ana)).toContainText("Ask Bo to use it");

  const choice = bo.page.getByLabel("Share with");
  await expect(choice).toHaveAccessibleDescription(/can't change it/);
  await bo.button("Share agent").click();
  await expect(main(bo)).toContainText("Choose a person first.");
  await choice.selectOption("Ana");
  await bo.button("Share agent").press("Enter");
  await expect(main(bo)).toContainText("Ana can use Claude now.");
  await expect(bo.heading("Who may use it")).toBeFocused();
  await expect(main(bo)).toContainText("Everyone in this workspace may use it");
  await expect(lines(ana)).toContainText("You can use it");
  const unshare =
    "If you stop sharing with someone, their runs with this agent stop too.";
  await expect(main(bo)).toContainText(unshare);

  // Ana sees who may use it, and can't change that. Not even as an owner of the workspace.
  await link(ana, "Claude").click();
  await expect(main(ana)).not.toContainText(unshare);
  await expect(users(ana)).toHaveText([/Bo, owner/, /Ana \(you\)/]);
  await expect(main(ana).getByRole("button")).toHaveText([
    "Make it your default", // only for herself
  ]);

  await fits(bo);
  await bo.page.setViewportSize({ width: 320, height: 640 }); // the narrowest phone
  await fits(bo);
  await bo.button("Stop sharing with Ana").click();
  await expect(main(bo)).toContainText("Ana can't use Claude any more.");
  await expect(bo.heading("Who may use it")).toBeFocused();
  await expect(users(ana)).toHaveCount(1); // her open page hears it

  // While it's archived, he can still take it back, and share it with nobody.
  await choice.selectOption("Ana");
  await bo.button("Share agent").click();
  await expect(users(bo)).toHaveCount(2);
  await bo.button("Archive agent").click();
  await bo.button("Archive agent").click();
  await expect(main(bo)).toContainText("Nobody can use it while it's archived");
  await bo.button("Stop sharing with Ana").click();
  await expect(users(bo)).toHaveCount(1);
  await expect(choice).toHaveCount(0); // although Ana could be chosen now
  await bo.button("Restore agent").click();

  // Ana leaves while she is chosen. Then nobody is.
  await choice.selectOption("Ana");
  const others = await ana.page.context().newPage();
  await others.goto(ana.page.url().replace(/agents.*/, "members"));
  await others.getByRole("button", { name: "Make owner Bo" }).click();
  await others.getByRole("button", { name: "Make owner Bo" }).click(); // confirm
  await others.getByRole("button", { name: "Leave workspace" }).click();
  await others.getByRole("button", { name: "Leave workspace" }).click();
  await expect(main(bo)).toContainText("Nobody else is in this workspace yet");
  await expect(choice).toHaveCount(0);
});

test("Bo reads why Claude stopped after Ana took it back, and who can go on", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana, bo } = await agentTeam(open, laptop);
  await openAgents(ana);
  await link(ana, "Claude").click();
  await ana.page.getByLabel("Share with").selectOption("Bo");
  await ana.button("Share agent").click();
  await expect(main(ana)).toContainText("Bo can use Claude now.");
  await laptop.run();
  await openProject(bo);
  await title(bo).fill("Refund twice");
  await bo.button("Create ticket").click();
  await bo.page.getByLabel("Assignee").selectOption("Claude");
  await bo.button("Start Claude").click();
  await expect(work(bo)).toContainText("It works on this ticket now.");
  await ana.button("Stop sharing with Bo").click();
  await expect(work(bo)).toContainText(
    "It was stopped, because you may no longer use Claude. Ana can let it continue or start again. To go on without it, choose somebody else as the assignee.",
  );
  await openProject(ana);
  await main(ana).getByRole("link", { name: "PAY-1 Refund twice" }).click();
  await expect(work(ana)).toContainText("because Bo may no longer use Claude.");
  await expect(ana.button("Retry with Claude")).toBeVisible();
  await link(bo, "Inbox 2 waiting for you").click();
  await expect(lines(bo)).toHaveText([
    /Claude isn't shared with you any more, so it was stopped on PAY-1: Refund twice/,
    /Ana stopped sharing Claude with you/,
  ]);
});

test("Ana's default agent is suggested on a ticket, and another one helps this time", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await startTeam(open);
  await connectComputer(ana, laptop);
  await createAgent(ana, "Max");
  await createAgent(ana, "Rex");
  await ana.button("Make it your default").click();
  await expect(main(ana)).toContainText("Rex is your default agent.");
  await openAgents(ana);
  await expect(lines(ana).filter({ hasText: "Rex" })).toContainText(
    "Your default agent",
  );

  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  const assignee = ana.page.getByLabel("Assignee");
  await expect(assignee.locator("optgroup option")).toHaveText([
    "Rex (your default)",
    "Max",
  ]);
  await ana.button("Give to Rex").click();
  await expect(ana.heading("Start Rex on PAY-1?")).toBeVisible();
  await ana.button("Don't start agent").click();
  await expect(ana.button("Give to Rex")).toBeFocused();
  await ana.button("Give to Rex").click();
  await ana.page.getByText("Use another agent this time").click();
  await ana.button("Max").click();
  await expect(ana.heading("Start Max on PAY-1?")).toBeVisible();
  await ana.button("Start Max").click();
  await expect(assignee.locator("option:checked")).toHaveText("Max");
  await expect(ana.button("Give to Rex")).toBeHidden();

  // It was only for this ticket. An archived agent is never suggested, and none takes its place.
  await openAgents(ana);
  await link(ana, "Rex").click();
  await expect(main(ana)).toContainText("Rex is your default agent.");
  await ana.button("Archive agent").click();
  await ana.button("Archive agent").click();
  await openAgents(ana);
  await expect(main(ana)).not.toContainText("Your default agent");
});

test("a ticket says that its agent is archived, once its owner has left", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  await connectComputer(bo, newRunner());
  await createAgent(bo, "Rex");
  await startProject(bo);
  await title(bo).fill("Paying fails");
  await bo.button("Create ticket").click();
  await bo.page.getByLabel("Assignee").selectOption("Rex");
  await bo.button("Start Rex").click();
  const chosen = (person: Person) =>
    person.page.getByLabel("Assignee").locator("option:checked");
  await expect(chosen(bo)).toHaveText("Rex");
  await ana.page.goto(bo.page.url());
  await expect(chosen(ana)).toHaveText("Rex");

  await bo.page.getByRole("link", { name: "Members" }).click();
  await bo.button("Leave workspace").click();
  await bo.button("Leave workspace").click();
  // Ana's open page hears about it.
  await expect(chosen(ana)).toHaveText("Rex (archived)");
  await expect(main(ana)).toContainText(
    "Rex is archived, so choose somebody else.",
  );
  await ana.page.getByRole("link", { name: "PAY Checkout" }).first().click();
  await expect(main(ana)).toContainText("Rex (archived)");
});

test("sharing and taking back both open the agent from the inbox", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  await connectComputer(bo, newRunner());
  await createAgent(bo, "Claude");
  await bo.page.getByLabel("Share with").selectOption("Ana");
  await bo.button("Share agent").click();
  const inbox = link(ana, "Inbox 1 waiting for you");
  await inbox.click();
  await expect(lines(ana)).toHaveText([/Bo shared Claude with you/]);
  await link(ana, "Open agent").press("Enter");
  await expect(ana.heading("Claude Agent")).toBeVisible();
  await bo.button("Stop sharing with Ana").click();
  await expect(users(ana)).toHaveCount(1);
  await inbox.click();
  await expect(lines(ana)).toHaveText([/Bo stopped sharing Claude with you/]);
  await link(ana, "Open agent").click();
  await expect(ana.heading("Claude Agent")).toBeVisible();
});
