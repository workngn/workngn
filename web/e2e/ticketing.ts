import { expect } from "@playwright/test";
import { openMenu } from "./menu";
import type { Person } from "./person";

export const main = (person: Person) => person.page.getByRole("main");
export const ways = (person: Person, name: string) =>
  person.page.getByRole("navigation", { name });
export const title = (person: Person) => person.page.getByLabel("Title");
export const description = (person: Person) =>
  person.page.getByLabel("Description");

/** Ana creates the channel #shop, and in it the project Checkout with the prefix PAY. */
export async function startProject(ana: Person) {
  const { page } = ana;
  await page.getByRole("link", { name: "All channels" }).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await ana.button("Create channel").click();
  await page.getByLabel("Name").fill("shop");
  await ana.button("Create channel").click();
  await expect(ana.heading("# shop")).toBeVisible();
  await page.getByRole("link", { name: "All projects" }).click();
  await expect(ana.heading("All projects")).toBeVisible();
  await ana.button("Create project").click();
  await page.getByLabel("Name").fill("Checkout");
  await page.getByLabel("Prefix").fill("PAY");
  await page.getByLabel("Home channel").selectOption("# shop");
  await ana.button("Create project").click();
  await expect(ana.heading("Checkout")).toBeVisible();
  await openForm(ana);
}

/** Opens the form for a new ticket, unless it's open because something is still in it. */
export async function openForm({ page }: Person) {
  const opener = page.locator("button[aria-expanded=false]", {
    hasText: "Create ticket",
  });
  if (await opener.isVisible()) await opener.click();
}

export async function openProject(person: Person) {
  await openMenu(person.page); // closed on a phone
  await ways(person, "Projects")
    .getByRole("link", { name: "PAY Checkout" })
    .click();
  await expect(person.heading("Checkout")).toBeVisible();
  await openForm(person);
}
