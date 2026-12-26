import { expect, type Locator } from "@playwright/test";
import { openMenu } from "./menu";
import type { Person } from "./person";
import type { Runner } from "./runner";

// What every journey about agents needs.

export const link = (person: Person, name: string | RegExp) =>
  person.page.getByRole("link", { name, exact: true });
export const main = (person: Person) => person.page.getByRole("main");
export const lines = (person: Person) => main(person).getByRole("listitem");
export const notYet = "Agents can't work yet. You can prepare them.";
export const warning =
  "Everyone here can read this, so don't write passwords or anything private. Earlier runs keep the text they got, even after a change.";

export async function openAgents(person: Person) {
  await openMenu(person.page); // closed on a phone
  await link(person, "Agents").click();
  await expect(person.heading("Agents")).toBeVisible();
  await expect(person.page).toHaveTitle("Agents of Acme – Workngn");
}

export async function connectComputer(person: Person, runner: Runner) {
  await openMenu(person.page);
  await link(person, "Computers").click();
  await link(person, "Connect a computer").click();
  await person.page.getByLabel("Code").fill(await runner.startConnecting());
  await person.button("Check code").click();
  await person.button("Connect computer").click();
  await runner.answer("yes");
  await expect(main(person)).toContainText("is connected");
}

/** Escape as it arrives while a Japanese word is picked. Safari sends it as the second one. */
export async function escapeFromWords(field: Locator) {
  const key = { key: "Escape", bubbles: true };
  await field.dispatchEvent("keydown", { ...key, isComposing: true });
  await field.dispatchEvent("keydown", { ...key, keyCode: 229 });
}

/** Nothing may stick out at the side. */
export async function fits({ page }: Person) {
  const tooWide = await page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide, "pixels that stick out").toBeLessThanOrEqual(0);
}

/** Fills in the form for a new agent, and saves it. */
export async function createAgent(person: Person, name: string) {
  await openAgents(person);
  await link(person, "Create an agent").click();
  await person.page.getByLabel("Name").fill(name);
  await person.button("Create agent").click();
  await expect(person.heading(`${name} Agent`)).toBeVisible();
}

/** Lets an agent look things up, comment and create tickets while it works. */
export async function letUseWorkspace(person: Person, name: string) {
  await openAgents(person);
  await link(person, name).click();
  const allow = person.page.getByLabel("Let it use the workspace");
  await expect(allow).not.toBeChecked();
  const saved = person.page.waitForResponse(/\/agents\/[^/]+$/); // it shows the choice before that
  await allow.click();
  await expect(allow).toBeChecked();
  await saved;
}
