import { expect } from "@playwright/test";
import { link } from "./agentPages";
import { goodToolKey, startFakeTool } from "./connectedTool";
import { test as plain, startTeam } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";

const test = plain.extend({
  settings: async ({ settings: _ }, use) =>
    use({ SECRETS_KEY: "A".repeat(43) }), // a key of zeros, only for these tests
});

const main = (person: Person) => person.page.getByRole("main");

async function lookAtGeneral(person: Person) {
  await person.page
    .getByRole("navigation")
    .getByRole("link", { name: /general/ })
    .first()
    .click();
  await expect(person.heading("# general")).toBeVisible();
}

test("a new name for the workspace waits while its owner looks at another page", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, button } = ana;
  const name = main(ana).getByLabel("Name", { exact: true });
  await link(ana, "Workspace settings").click();
  await name.fill("Acme Berlin");
  await lookAtGeneral(ana);
  await link(ana, "Workspace settings").click();
  await expect(name).toHaveValue("Acme Berlin");
  await expect(main(ana)).toContainText(
    "Everyone in this workspace sees the new name.",
  );

  // Another owner is faster. Ana sees both names when she comes back, and decides.
  await lookAtGeneral(ana);
  const other = await page.context().newPage();
  await other.goto(page.url());
  await other.getByRole("link", { name: "Workspace settings" }).click();
  const second = other.getByRole("main").getByLabel("Name", { exact: true });
  await expect(second).toHaveValue("Acme"); // only the tab where she typed has it
  await second.fill("Acme Paris");
  await other.getByRole("button", { name: "Rename workspace" }).click();
  await expect(other.getByText("Workspace renamed.")).toBeVisible();
  await other.close();
  await link(ana, "Workspace settings").click();
  await expect(main(ana)).toContainText("Someone else changed the name");
  await expect(main(ana).getByLabel("Your name for it")).toHaveValue(
    "Acme Berlin",
  );
  await button("Keep mine").click();
  await button("Rename workspace").click();
  await expect(page.getByText("Workspace renamed.")).toBeVisible();

  // What is saved doesn't wait any more.
  await lookAtGeneral(ana);
  await link(ana, "Workspace settings").click();
  await expect(name).toHaveValue("Acme Berlin");
  await expect(main(ana)).not.toContainText("Someone else");
});

test("the words for an invitation wait, and go once the link is made", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { button } = ana;
  const words = main(ana).getByLabel("What should they know first?");
  await link(ana, "Members").click();
  await words.fill("We plan the summer party here.");
  await lookAtGeneral(ana);
  await link(ana, "Members").click();
  await expect(words).toBeVisible();
  await expect(words).toHaveValue("We plan the summer party here.");
  await button("Create invite link").click();
  await expect(main(ana).getByLabel("New invite link")).toBeVisible();
  await lookAtGeneral(ana);
  await link(ana, "Members").click();

  await expect(words).toHaveValue("");

  // On a phone, the form is folded if there is a link, unless something waits in it.
  await ana.page.setViewportSize({ width: 390, height: 800 });
  await expect(words).toBeHidden();
  await button("Invite people").click();
  await words.fill("Bring a friend.");
  await openMenu(ana.page);
  await lookAtGeneral(ana);
  await openMenu(ana.page);
  await link(ana, "Members").click();
  await expect(words).toBeVisible();
  await expect(words).toHaveValue("Bring a friend.");
});

test("the name and address of a new tool wait, but never its key", async ({
  open,
}) => {
  const fake = await startFakeTool();
  try {
    const { ana } = await startTeam(open);
    const { page, button } = ana;
    const openTools = async () => {
      await link(ana, "Workspace settings").click();
      await main(ana).getByRole("link", { name: "Connected tools" }).click();
      await expect(ana.heading("Connected tools")).toBeVisible();
    };
    const address = `http://${fake.address}/mcp`;
    await openTools();
    await button("Connect a tool").click();
    await page.getByLabel("Name").fill("Sentry");
    await page.getByLabel("Address").fill(address);
    await page.getByLabel("Key, if").fill(goodToolKey);
    await lookAtGeneral(ana);
    await openTools();
    await expect(page.getByLabel("Name")).toHaveValue("Sentry");
    await expect(page.getByLabel("Address")).toHaveValue(address);
    await expect(page.getByLabel("Key, if")).toHaveValue("");
    await expect(main(ana)).toContainText("A key isn't kept");

    await page.getByLabel("Address").fill(`${address}?key=private`);
    await lookAtGeneral(ana);
    await openTools();
    await expect(page.getByLabel("Name")).toHaveValue("Sentry");
    await expect(page.getByLabel("Address")).toHaveValue("");

    // "Cancel" throws it away, as before.
    await button("Cancel").click();
    await lookAtGeneral(ana);
    await openTools();
    await expect(page.getByLabel("Address")).toHaveCount(0);
    await button("Connect a tool").click();
    await expect(page.getByLabel("Name")).toHaveValue("");
    await expect(page.getByLabel("Name")).toBeFocused();
  } finally {
    await fake.close();
  }
});

test("a member who becomes an owner again starts with an empty invitation", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await link(ana, "Members").click();
  await link(bo, "Members").click();
  const words = main(bo).getByLabel("What should they know first?");
  async function change(role: "owner" | "member") {
    await ana.button(`Make ${role} Bo`).click();
    await ana.button(`Make ${role} Bo`).click();
  }
  await change("owner");
  await words.fill("Bring a friend.");
  await change("member");
  await expect(words).toHaveCount(0);
  await change("owner");
  await expect(words).toHaveValue("");
});
