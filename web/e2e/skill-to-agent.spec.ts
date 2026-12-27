import { expect, type Page } from "@playwright/test";
import { connectComputer, createAgent, fits, link, main } from "./agentPages";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import { createPerson, type Person } from "./person";

async function startApp(page: Page, address = page.url()) {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.addInitScript(() => {
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async (request: string) =>
          request === "about" ? { connected: true } : null,
      },
    });
  });
  await page.goto(address);
  await openMenu(page);
}

async function write(ana: Person) {
  await link(ana, "Skills").press("Enter");
  await expect(ana.heading("Skills")).toBeVisible();
  await link(ana, "Write a skill").press("Enter");
  await expect(ana.heading("Write a skill")).toBeVisible();
  await ana.page.getByLabel("Name").fill("naming");
  await ana.page.getByLabel("When to use it").fill("Naming files.");
  await ana.page.getByLabel("Instructions").fill("Use underscores.");
  await ana.button("Save skill").press("Enter");
  await expect(ana.heading("naming")).toBeFocused();
}

async function edit(bo: Person, number: number, text: string) {
  await link(bo, "Edit skill").press("Enter");
  await expect(bo.heading("Edit naming")).toBeVisible();
  await bo.page.getByLabel("Instructions").fill(text);
  await bo.button("Save new version").press("Enter");
  await expect(bo.heading("naming")).toBeFocused();
  await expect(main(bo)).toContainText(`Version ${number} is saved.`);
}

const skills = (person: Person) =>
  main(person).getByRole("region", { name: "Skills", exact: true });

async function readFirst(person: Person) {
  await person.page.getByLabel("Give a skill").selectOption("naming");
  await person.button("Read it").press("Enter");
  await expect(person.heading("naming, version 1")).toBeFocused();
  await expect(skills(person)).toContainText("Use underscores.");
}

async function result(person: Person, message: string) {
  await expect(person.heading("Skills")).toBeFocused();
  const section = skills(person);
  await expect(section.getByText(message, { exact: true })).toHaveCount(1);
  await expect(
    section.locator('[aria-live="polite"], [role="status"]').filter({
      hasText: message,
    }),
  ).toHaveCount(1);
  await expect(section.getByRole("alert")).toHaveCount(0);
}

test("Ana decides which of Bo's changes Finch uses", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana, bo } = await startTeam(open);
  await Promise.all([startApp(ana.page), startApp(bo.page)]);
  await write(ana);
  await link(bo, "Skills").press("Enter");
  await expect(bo.heading("Skills")).toBeVisible();
  await link(bo, /^naming/).press("Enter");
  await expect(bo.heading("naming")).toBeVisible();

  await connectComputer(ana, newRunner());
  await createAgent(ana, "Finch");
  await readFirst(ana);
  await ana.button("Give it to Finch").press("Enter");
  await result(ana, "Finch has version 1 of naming.");

  async function both(version: number) {
    const row = skills(ana).getByRole("listitem");
    await expect(row.getByRole("link", { name: "naming" })).toHaveAttribute(
      "href",
      new RegExp(`/versions/${version}$`),
    );
    await expect(
      row.getByText(`Version ${version}`, { exact: true }),
    ).toBeVisible();
    const agents = main(bo).getByRole("region", {
      name: "Agents that have it",
    });
    await expect(agents.getByRole("link", { name: "Finch" })).toBeVisible();
    await expect(agents).toContainText(
      `Version ${version}. The agent belongs to Ana.`,
    );
  }
  await both(1);
  await edit(bo, 2, "Use hyphens.");
  await expect(skills(ana)).toContainText("Version 2 is waiting for your yes.");
  await both(1);
  await ana.button("Read version 2 of naming").press("Enter");
  await expect(ana.heading("Use version 2 of naming?")).toBeFocused();
  await expect(ana.heading("Changed Instructions")).toBeVisible();
  await expect(skills(ana).locator(".changes-removed")).toContainText(
    "Use underscores.",
  );
  await expect(skills(ana).locator(".changes-added")).toContainText(
    "Use hyphens.",
  );
  await ana.button("Keep version 1").press("Enter");
  await expect(ana.heading("Skills")).toBeFocused();
  await both(1);
  await ana.button("Read version 2 of naming").press("Enter");
  await expect(ana.heading("Use version 2 of naming?")).toBeFocused();
  await edit(bo, 3, "Use dots.");
  await expect(skills(ana)).toContainText(
    "Version 3 is newer. Your yes only covers version 2.",
  );
  await expect(skills(ana)).not.toContainText("Use dots.");
  await both(1);
  await fits(ana);
  await ana.button("Use version 2").press("Enter");
  await result(ana, "Finch has version 2 of naming.");
  await both(2);
  await expect(skills(ana)).toContainText("Version 3 is waiting for your yes.");

  await edit(bo, 4, "Use lowercase.");
  await ana.button("Read version 4 of naming").press("Enter");
  await expect(ana.heading("Use version 4 of naming?")).toBeFocused();
  await expect(skills(ana)).toContainText(
    "Different from version 2: instructions.",
  );
  await both(2);
  await bo.button("Archive skill").press("Enter");
  await expect(bo.button("Keep skill")).toBeFocused();
  await bo.button("Archive skill").press("Enter");
  await expect(bo.button("Restore skill")).toBeVisible();
  await expect(ana.heading("Skills")).toBeFocused();
  await expect(skills(ana)).toContainText(
    "Finch keeps version 2. You can still take it away.",
  );
  await expect(ana.button("Use version 4")).toHaveCount(0);
  await ana.button("Take away naming").press("Enter");
  await result(ana, "Finch doesn't have naming any more.");
  await expect(skills(ana)).toContainText("Finch has no skills.");
  await expect(bo.heading("Agents that have it")).toHaveCount(0);
});

test("two windows give and take away the same skill", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  const { ana, bo } = await startTeam(open);
  await Promise.all([startApp(ana.page), startApp(bo.page)]);
  await write(ana);
  await connectComputer(ana, newRunner());
  await createAgent(ana, "Finch");
  const tab = await ana.page.context().newPage();
  await startApp(tab, ana.page.url());
  const other = createPerson("Ana", tab);
  await readFirst(ana);
  await readFirst(other);
  for (const person of [ana, other]) {
    await person.button("Give it to Finch").press("Enter");
    await result(person, "Finch has version 1 of naming.");
    await expect(skills(person).getByRole("listitem")).toHaveCount(1);
  }
  await bo.page.goto(ana.page.url());
  await expect(bo.heading("Finch Agent")).toBeVisible();
  await expect(skills(bo)).toContainText(
    "Only Ana can decide which skills Finch uses.",
  );
  await expect(skills(bo).getByRole("button")).toHaveCount(0);

  // Hold the second window's request until the first one has succeeded.
  const path = "**/agents/*/skills/*";
  const pending = tab.waitForRequest(path);
  let resume!: () => void;
  const held = new Promise<void>((done) => {
    resume = done;
  });
  await tab.route(path, async (route) => {
    await held;
    await route.continue();
  });
  await other.button("Take away naming").press("Enter");
  await pending;
  try {
    await ana.button("Take away naming").press("Enter");
    await result(ana, "Finch doesn't have naming any more.");
  } finally {
    resume();
  }
  await result(other, "Finch doesn't have naming any more.");
  await expect(skills(bo)).toContainText("Finch has no skills.");
  await tab.close();
});
