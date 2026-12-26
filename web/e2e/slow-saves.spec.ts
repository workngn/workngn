import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";

async function refuse(
  page: Page,
  path: string,
  press: () => Promise<void>,
  waiting: () => Promise<void>,
) {
  let release!: () => void;
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  let sent = 0;
  await page.route(path, async (route) => {
    if (route.request().method() === "GET") return route.fallback();
    sent++;
    await held;
    await route.fulfill({
      status: 409,
      json: {
        code: "changed_meanwhile",
        message: "Something changed. Try again.",
      },
    });
  });
  try {
    await press();
    await waiting();
  } finally {
    release();
  }
  await expect(page.getByText("Something changed. Try again.")).toBeVisible();
  expect(sent).toBe(1);
  await page.unroute(path);
}

test("a slow channel or project keeps the submitted fields after a refusal", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, button } = ana;
  for (const kind of ["channel", "project"]) {
    await page
      .getByRole("link", { name: `All ${kind}s`, exact: true })
      .first()
      .click();
    const create = button(`Create ${kind}`);
    await create.click();
    const name = page.getByLabel("Name", { exact: true });
    await name.fill("notes");
    const other = page.getByLabel(
      kind === "channel" ? "Who can see it" : "Home channel",
    );
    await other.selectOption(kind === "channel" ? "private" : "# general");
    await refuse(
      page,
      `**/${kind}s`,
      () => create.click(),
      async () => {
        await expect(page.getByText("Creating…")).toBeVisible();
        await expect(name).not.toBeEditable();
        await expect(other).toBeDisabled();
        await expect(button("Cancel")).toBeDisabled();
        await button("Cancel").click({ force: true });
        await expect(name).toBeVisible();
        if (kind === "project")
          await expect(page.getByLabel("Prefix")).not.toBeEditable();
        await create.click({ force: true });
      },
    );
    await expect(name).toHaveValue("notes");
    await expect(name).toBeEditable();
    await expect(other).toBeEnabled();
    await expect(button("Cancel")).toBeEnabled();
    await expect(create).toBeEnabled();
  }
});

test("a lost skill reply keeps later instructions for review", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page, button } = ana;
  await page.getByRole("link", { name: "Skills", exact: true }).click();
  await page.getByRole("link", { name: "Write a skill" }).click();
  const name = page.getByLabel("Name");
  await name.fill("notes");
  await page.getByLabel("When to use it").fill("Before release.");
  const text = page.getByLabel("Instructions");
  await text.fill("Test.");
  await refuse(
    page,
    "**/skills",
    () => button("Save skill").click(),
    async () => {
      await expect(name).not.toBeEditable();
      await expect(text).toBeEditable();
      await expect(page.getByText("Saving…")).toBeVisible();
    },
  );
  await page.route("**/skills", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await route.fetch();
    await route.abort();
  });
  await button("Save skill").click();
  await expect(
    page.getByRole("alert").filter({ hasText: "can't be reached" }).first(),
  ).toBeVisible();
  await page.unroute("**/skills");
  await expect(name).not.toBeEditable();
  await text.fill("Test twice.");
  await button("Save skill").click();
  await expect(ana.heading("Edit notes")).toBeVisible();
  await expect(text).toHaveValue("Test twice.");
  await button("Save new version").click();
  await expect(page.getByText("Version 2 is saved.")).toBeVisible();
  await refuse(
    page,
    "**/archive",
    async () => {
      await button("Archive skill").click();
      await button("Archive skill").click();
    },
    async () => {
      await expect(page.getByText("Waiting for a reply…")).toBeVisible();
      await expect(button("Archive skill")).toBeDisabled();
    },
  );
});

test("an imported skill keeps both fields after a slow refusal", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, button } = ana;
  await page.getByRole("link", { name: "Skills", exact: true }).click();
  await page.getByRole("link", { name: "Import a skill" }).click();
  const source = "https://github.com/example/tools/tree/main/notes";
  await page.route("**/skill-imports", (route) =>
    route.fulfill({
      json: {
        source,
        folder: "notes",
        files: [
          { path: "SKILL.md", text: "---\ndescription: Notes.\n---\nWrite." },
        ],
        leftOut: [],
      },
    }),
  );
  await page.getByLabel("Or an address on GitHub").fill(source);
  await button("Read from GitHub").click();
  const description = page.getByLabel("When to use it");
  await description.fill("Before release.");
  await refuse(
    page,
    "**/skills",
    () => button("Save skill").click(),
    async () => {
      await expect(page.getByLabel("Name")).not.toBeEditable();
      await expect(description).not.toBeEditable();
      await expect(page.getByText("Saving…")).toBeVisible();
    },
  );
  await expect(description).toBeEditable();
  await expect(description).toHaveValue("Before release.");
  // The server saves it, and the answer gets lost. The page doesn't hear of it either.
  await page.route("**/skills", (route) =>
    route.request().method() === "GET" ? route.abort() : route.fallback(),
  );
  await page.route(
    "**/skills",
    async (route) => {
      if (route.request().method() !== "POST") return route.fallback();
      await route.fetch();
      await route.abort();
    },
    { times: 1 },
  );
  await button("Save skill").click();
  await expect(page.getByText("can't be reached").first()).toBeVisible();
  await description.fill("Before every release.");
  await button("Save skill").click();
  await page.unroute("**/skills");
  await expect(ana.heading("notes")).toBeVisible();
  await expect(page.getByText("Before every release.").first()).toBeVisible();
});
