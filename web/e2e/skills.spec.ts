import { mkdirSync, writeFileSync } from "node:fs";
import { expect } from "@playwright/test";
import {
  connectComputer,
  createAgent,
  fits,
  lines,
  link,
  main,
  openAgents,
  warning,
} from "./agentPages";
import { startTeam, test } from "./journey";
import { browserOf, tabKey } from "./keys";
import { openMenu } from "./menu";
import type { Person } from "./person";

async function openSkills(person: Person) {
  await openMenu(person.page); // closed on a phone
  await link(person, "Skills").click();
  await expect(person.heading("Skills")).toBeVisible();
}

test("Bo writes a skill, and two people edit it", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await openSkills(ana);
  await expect(ana.heading("No skills yet")).toBeVisible();
  await openSkills(bo);
  await link(bo, "Write a skill").click();
  await expect(main(bo)).toContainText(warning);
  await bo.page.getByLabel("Name").fill("database-changes");
  await bo.page.getByLabel("When to use it").fill("Changing the database.");
  await bo.page.getByLabel("Instructions").fill("Write a migration.\nTest it.");
  await bo.button("Add a file").click();
  await bo.page.getByLabel("File name").fill("../check.sh");
  await bo.page.getByLabel("Text").fill("echo ok");
  await bo.button("Save skill").click();
  await expect(main(bo)).toContainText('"../check.sh" needs another name');
  await bo.page.getByLabel("File name").fill("scripts/check.sh");

  // What Bo typed is still there after a look at another page.
  await openSkills(bo);
  await link(bo, "Write a skill").click();
  await bo.button("Save skill").click();
  await expect(bo.heading("database-changes")).toBeFocused();
  await expect(main(bo)).toContainText("You wrote database-changes.");

  // Ana hears about it at once, and edits it although Bo wrote it.
  await expect(lines(ana)).toContainText("Changing the database.");
  await link(ana, /^database-changes/).click();
  await ana.page.getByText("scripts/check.sh").click();
  await expect(main(ana)).toContainText("echo ok");
  await link(ana, "Edit skill").click();
  await link(bo, "Edit skill").click();
  await bo.page.getByLabel("Instructions").fill("Bo's way.");
  await ana.page.getByLabel("Instructions").fill("Ana's way.");
  await ana.button("Save new version").click();
  await expect(main(ana)).toContainText("Version 2 is saved.");

  // Bo isn't interrupted, sees both, and keeps their own text.
  await expect(main(bo)).toContainText("Ana saved version 2 while you were");
  await expect(bo.page.getByLabel("Instructions")).toHaveValue("Bo's way.");
  await bo.page.getByText("See version 2").click();
  await expect(main(bo)).toContainText("Ana's way.");
  await bo.button("Use version 2").click();
  await bo.button("Keep editing").click();
  await expect(bo.page.getByLabel("Instructions")).toHaveValue("Bo's way.");
  await bo.button("Keep my text").click();
  await bo.button("Save new version").click();
  await expect(main(bo)).toContainText("Version 3 is saved.");

  // Going back makes a new version. Nothing is lost.
  await link(ana, "Version 1").click();
  await expect(main(ana)).toContainText("This is version 1.");
  await expect(main(ana)).toContainText("Write a migration.");
  await expect(main(ana)).toContainText("The newest is version 3");
  await ana.button("Restore version 1").click();
  await expect(main(ana)).toContainText("Version 4 has the content of version");
  await expect(main(bo)).toContainText("Same content as version 1");

  await ana.button("Archive skill").click();
  await ana.button("Archive skill").click();
  await expect(main(ana)).toContainText("You archived database-changes.");
  await expect(link(bo, "Edit skill")).toHaveCount(0);
  await bo.button("Restore skill").click();
  await expect(link(ana, "Edit skill")).toBeVisible();
});

test("Bo imports a skill from a folder, after a look at its script", async ({
  open,
}, testInfo) => {
  const { bo } = await startTeam(open);
  const folder = testInfo.outputPath("release-notes");
  mkdirSync(`${folder}/scripts`, { recursive: true });
  const header =
    "---\nname: release-notes\ndescription: Writing release notes.\nallowed-tools: Bash\n---\n";
  writeFileSync(`${folder}/SKILL.md`, `${header}Keep it short.\n`);
  writeFileSync(`${folder}/scripts/list.sh`, "git log --oneline\n");
  writeFileSync(`${folder}/.env`, "KEY=1");

  await openSkills(bo);
  await link(bo, "Import a skill").click();
  const pick = async () => {
    const chooser = bo.page.waitForEvent("filechooser");
    await main(bo)
      .getByRole("button", { name: /^Choose a/ })
      .click();
    await (await chooser).setFiles(folder);
  };
  await pick();
  await expect(bo.page.getByLabel("Name")).toHaveValue("release-notes");
  await expect(main(bo)).toContainText("allowed-tools");
  // WebKit leaves hidden files out before the page sees them.
  if (browserOf(bo.page) !== "webkit")
    await expect(main(bo)).toContainText(".env (hidden)");
  await expect(bo.button("Save skill")).toBeDisabled();
  await bo.page.getByText("scripts/list.sh", { exact: true }).click();
  await expect(main(bo)).toContainText("git log --oneline");
  await bo.button("Save skill").click();
  await expect(bo.heading("release-notes")).toBeFocused();
  await expect(main(bo)).toContainText(
    "Imported from the folder release-notes",
  );
  await expect(main(bo)).not.toContainText("allowed-tools");

  // The same name again is a new version.
  writeFileSync(`${folder}/SKILL.md`, `${header}Keep it very short.\n`);
  await openSkills(bo);
  await link(bo, "Import a skill").click();
  await pick();
  await expect(main(bo)).toContainText("Saving adds version 2.");
  await bo.page.getByText("scripts/list.sh", { exact: true }).click();
  await bo.button("Save new version").click();
  await expect(main(bo)).toContainText("Version 2 is saved.");
});

// The server's part is tested in Go, against a pretend GitHub. No test asks the real one.
test("Bo imports a skill from GitHub, after a look at its script", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const source = `https://github.com/acme/tools/tree/${"0123456789".repeat(4)}/skills/notes`;
  const typed: unknown[] = [];
  await bo.page.route("**/skill-imports", async (route) => {
    typed.push(route.request().postDataJSON());
    if (typed.length === 1) return route.continue();
    await route.fulfill({
      json: {
        folder: "notes",
        source,
        files: [
          {
            path: "SKILL.md",
            text: "---\ndescription: Notes.\n---\nWrite.\u{e0041}",
          },
          { path: "list.sh", text: "git log" },
        ],
        leftOut: [{ path: "link.md", why: "not_plain" }],
      },
    });
  });
  await openSkills(bo);
  await link(bo, "Import a skill").click();
  const address = bo.page.getByLabel("Or an address on GitHub");
  await address.fill("https://example.com/acme/tools");
  await bo.button("Read from GitHub").click();
  await expect(main(bo)).toContainText("Use the address of a folder on GitHub");
  await address.fill("https://github.com/acme/tools/tree/main/skills/notes");
  await bo.button("Read from GitHub").click();
  await expect(bo.page.getByLabel("Name")).toHaveValue("notes");
  expect(typed).toHaveLength(2);
  await expect(main(bo)).toContainText("link.md (a link, or something");
  await expect(main(bo)).toContainText("Write.[U+E0041]");
  await expect(bo.button("Save skill")).toBeDisabled();
  await bo.page.getByText("list.sh", { exact: true }).click();
  await bo.button("Save skill").click();
  await expect(bo.heading("notes")).toBeFocused();
  await expect(main(bo)).toContainText(`Imported from ${source}`);
});

test("Bo reads a skill before their agent gets it, and again when it changes", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  await openSkills(ana);
  await link(ana, "Write a skill").click();
  await ana.page.getByLabel("Name").fill("tests");
  await ana.page.getByLabel("When to use it").fill("Before you commit.");
  await ana.page.getByLabel("Instructions").fill("Run all tests.");
  await ana.button("Add a file").click();
  await ana.page.getByLabel("File name").fill("run.sh");
  await ana.page.getByLabel("Text").fill("make test");
  await ana.button("Save skill").click();
  await expect(main(ana)).toContainText("You wrote tests.");

  await connectComputer(bo, newRunner());
  await createAgent(bo, "Claude");
  await bo.page.getByLabel("Give a skill").selectOption("tests");
  await bo.button("Read it").click();
  await expect(bo.heading("tests, version 1")).toBeFocused();
  await expect(bo.page.getByText("make test", { exact: true })).toBeVisible();
  await bo.button("Give it to Claude").click();
  await expect(main(bo)).toContainText("Claude has version 1 of tests.");
  await expect(main(ana)).toContainText("Version 1. The agent belongs to Bo.");

  // Ana's edit reaches the agent only after Bo's yes.
  await link(ana, "Edit skill").click();
  await ana.page.getByLabel("Text").fill("make check");
  await ana.button("Save new version").click();
  await expect(main(bo)).toContainText("Version 2 is waiting for your yes.");
  await bo.button("Read version 2 of tests").click();
  await expect(bo.heading("Use version 2 of tests?")).toBeFocused();
  await expect(main(bo)).toContainText("Different from version 1: run.sh.");
  await expect(bo.page.getByText("make check", { exact: true })).toBeVisible();
  await openAgents(ana);
  await link(ana, "Claude").click();
  await expect(main(ana)).toContainText(
    "Version 2 is waiting for a yes from Bo.",
  );
  await expect(main(ana).getByRole("button")).toHaveCount(0); // she owns the workspace, not the agent
  await bo.button("Use version 2").click();
  await expect(main(bo)).toContainText("Claude has version 2 of tests.");
  await expect(main(ana)).not.toContainText("is waiting");
  await bo.button("Take away tests").click();
  await expect(main(bo)).toContainText("Claude has no skills.");
  await expect(main(ana)).toContainText("Claude has no skills.");
});

test("the pages about skills fit on a phone", { tag: "@webkit" }, async ({
  open,
}) => {
  const { bo, ana } = await startTeam(open, { phone: true });
  await openSkills(bo);
  await link(bo, "Write a skill").click();
  await bo.page.getByLabel("Name").fill(`${"a-very-long-name-".repeat(3)}end`);
  await bo.page.getByLabel("When to use it").fill("Always.");
  await bo.page.getByLabel("Instructions").fill("x".repeat(300));
  await bo.button("Add a file").click();
  await bo.page.getByLabel("File name").fill("scripts/a-long-file-name.sh");
  await bo.page.getByLabel("Text").fill("y".repeat(300));
  await fits(bo);
  await bo.button("Save skill").click();
  await expect(main(bo)).toContainText("You wrote");
  await bo.page.getByText("scripts/a-long-file-name.sh").click();
  await fits(bo);
  await openSkills(ana);
  await expect(lines(ana)).toHaveCount(1);
  await fits(ana);
});

test("only unsaved skill changes need confirmation", async ({ open }) => {
  const { ana } = await startTeam(open);
  await openSkills(ana);
  await link(ana, "Write a skill").click();
  await ana.button("Add a file").click();
  await ana.button("Remove file 1").click();
  await expect(ana.page.getByLabel("File name")).toHaveCount(0);
  await ana.button("Add a file").click();
  await ana.page.getByLabel("Text").fill("Keep this");
  await ana.button("Remove file 1").click();
  await ana.button("Keep file").click();
  await expect(ana.page.getByLabel("Text")).toHaveValue("Keep this");
  await link(ana, "Cancel").click();
  await ana.button("Keep editing").click();
  await expect(ana.page.getByLabel("Text")).toHaveValue("Keep this");
  await ana.button("Remove file 1").click();
  await ana.button("Remove file 1").click();
  await expect(ana.page.getByLabel("File name")).toHaveCount(0);
  await link(ana, "Cancel").click();
  await expect(ana.heading("No skills yet")).toBeVisible();
});

test("A new skill appears while Bo is choosing one for an agent", async ({
  open,
  newRunner,
}) => {
  const { ana, bo } = await startTeam(open);
  await connectComputer(bo, newRunner());
  await createAgent(bo, "Claude");
  await expect(main(bo)).toContainText("This workspace has no skills yet.");

  await openSkills(ana);
  await link(ana, "Write a skill").click();
  await ana.page.getByLabel("Name").fill("tests");
  await ana.page.getByLabel("When to use it").fill("Before you commit.");
  await ana.page.getByLabel("Instructions").fill("Run all tests.");
  await ana.button("Save skill").click();

  await bo.page.getByLabel("Give a skill").selectOption("tests");
  await bo.button("Read it").click();
  await expect(bo.heading("tests, version 1")).toBeFocused();
});

test("a skill keeps oversized instructions and file text", async ({ open }) => {
  const { ana } = await startTeam(open);
  await openSkills(ana);
  await link(ana, "Write a skill").click();
  const { page } = ana;
  await expect(main(ana)).toContainText("1,000,000 bytes");
  await expect(main(ana)).toContainText("50 files");
  const large = "é".repeat(100_001);
  const instructions = page.getByLabel("Instructions");
  await instructions.fill(large);
  await expect(instructions).toHaveValue(large);
  await expect(instructions).toHaveAccessibleDescription(/200,002 bytes/);
  await expect(ana.button("Save skill")).toBeDisabled();
  await instructions.fill("Write notes.");
  await ana.button("Add a file").click();
  const file = page.getByLabel("Text", { exact: true });
  await file.fill(large);
  await expect(file).toHaveAccessibleDescription(/200,002 bytes/);
  await expect(ana.button("Save skill")).toBeDisabled();
});

const skillPath = (person: Person) =>
  `/workspaces/${new URL(person.page.url()).pathname.split("/")[2]}/skills`;

test("find a skill with the keyboard and return to its row after a reload", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  for (let n = 1; n <= 25; n++) {
    await ana.ask("POST", skillPath(ana), {
      id: crypto.randomUUID(),
      name: `notes-${String(n).padStart(2, "0")}`,
      content: {
        description: n === 1 ? "Archive this." : "Café notes.",
        instructions: "Write.",
        files: [],
      },
    });
  }
  await link(ana, "Skills").press("Enter");
  await expect(lines(ana)).toHaveCount(25);
  await link(ana, /^notes-01/).press("Enter");
  await ana.button("Archive skill").press("Enter");
  await ana.button("Archive skill").press("Enter");
  await expect(ana.button("Restore skill")).toBeVisible();
  await page.goBack();
  const find = page.getByLabel("Find a skill");
  await find.pressSequentially("nothing");
  await expect(main(ana)).toContainText("No skills found.");
  await ana.button("Clear filters").press("Enter");
  await expect(find).toBeFocused();
  await page.keyboard.type("archive");
  await expect(main(ana)).toContainText("1 of 25 skills");
  await ana.button("Show archived skills (1)").press("Enter");
  await expect(link(ana, /^notes-01/)).toBeVisible();
  await find.press("ControlOrMeta+a");
  await page.keyboard.type("CAFE");
  await expect(lines(ana)).toHaveCount(24);
  await page.keyboard.press(tabKey(page));
  const sort = page.getByLabel("Sort by");
  await expect(sort).toBeFocused();
  await sort.selectOption("recent"); // on a Mac, an arrow key opens the choice first
  await expect(lines(ana).first()).toContainText("notes-25");
  for (let n = 0; n < 21; n++) await page.keyboard.press(tabKey(page));
  const row = link(ana, /^notes-06/);
  await expect(row).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(ana.heading("notes-06")).toBeFocused();
  await page.reload();
  await expect(ana.heading("notes-06")).toBeVisible();
  await page.goBack();
  await expect(row).toBeFocused();
  await page.reload();
  await expect(row).toBeFocused();
  await expect(row).toBeInViewport();
  await expect(find).toHaveValue("CAFE");
  await expect(sort).toHaveValue("recent");
  expect(page.url()).not.toContain("CAFE");
  await find.press("ControlOrMeta+a");
  await page.keyboard.press("Backspace");
  await expect(ana.button("Hide archived skills")).toBeVisible();
  await expect(lines(ana)).toHaveCount(25);
});

test("compare files on a phone while someone saves another version", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const { page } = bo;
  await page.setViewportSize({ width: 320, height: 640 });
  const id = crypto.randomUUID();
  const content = {
    description: "Write notes.",
    instructions: "Keep it short.",
    files: [
      { path: "old.txt", text: "old" },
      { path: "keep.txt", text: "before" },
    ],
  };
  await ana.ask("POST", skillPath(ana), { id, name: "notes", content });
  const versions = `${skillPath(ana)}/${id}/versions`;
  const edited = {
    ...content,
    files: [
      { path: "new.txt", text: "added" },
      { path: "keep.txt", text: "x".repeat(500) },
    ],
  };
  await ana.ask("POST", versions, { from: 1, content: edited });
  await openSkills(bo);
  await link(bo, /^notes/).click();
  await link(bo, "See what changed in version 2").press("Enter");
  const title = bo.heading("notes, version 2 compared with version 1");
  await expect(title).toBeFocused();
  await expect(bo.heading("Added new.txt")).toBeVisible();
  await expect(bo.heading("Changed keep.txt")).toBeVisible();
  await expect(bo.heading("Removed old.txt")).toBeVisible();
  const long = main(bo)
    .locator("pre")
    .filter({ hasText: "x".repeat(500) });
  expect(await long.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(
    true,
  );
  await fits(bo);
  const address = page.url();
  await page.reload();
  await expect(title).toBeFocused();
  await expect(long).toBeVisible();
  await ana.ask("POST", versions, {
    from: 2,
    content: { ...edited, instructions: "Later." },
  });
  await expect(main(bo)).toContainText("There is a newer version.");
  await expect(long).toBeVisible();
  expect(page.url()).toBe(address);
  await page.getByLabel("Compare with").selectOption("3");
  await expect(main(bo)).toContainText("Later.");
  await page.goBack();
  await expect(bo.heading("notes")).toBeVisible();
  await expect(main(bo)).toContainText("This is version 2.");
  await expect(main(bo)).toContainText("Keep it short.");
});

test("skill history comes back without leaving the instructions", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const id = crypto.randomUUID();
  await bo.ask("POST", skillPath(bo), {
    id,
    name: "proofread",
    content: {
      description: "Before publishing",
      instructions: "Check spelling.",
      files: [],
    },
  });
  await openSkills(bo);
  const history = `**/api/v1${skillPath(bo)}/${id}`;
  await bo.page.route(history, (route) => route.fulfill({ status: 503 }));
  await link(bo, /^proofread/).click();
  const problem = bo.heading("The skill history can't be shown");
  await expect(problem).toBeVisible();
  await expect(main(bo)).toContainText("Check spelling.");
  await bo.page.unroute(history);
  await expect(bo.heading("Versions")).toBeVisible();
  await expect(problem).toHaveCount(0);
});

test("an oversized SKILL.md explains the limit before saving", async ({
  open,
}, testInfo) => {
  const { bo } = await startTeam(open);
  const folder = testInfo.outputPath("notes");
  mkdirSync(folder, { recursive: true });
  writeFileSync(`${folder}/SKILL.md`, "a".repeat(200_001));
  await openSkills(bo);
  await link(bo, "Import a skill").click();
  const chooser = bo.page.waitForEvent("filechooser");
  await bo.button("Choose a folder").click();
  await (await chooser).setFiles(folder);
  await expect(main(bo)).toContainText("SKILL.md is larger than 200 kB.");
  await expect(bo.button("Save skill")).toHaveCount(0);
});

test("a different commit needs a new review of each script", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const project = "https://github.com/acme/notes";
  let revision = "a";
  await bo.page.route("**/skill-imports", (route) =>
    route.fulfill({
      json: {
        folder: "notes",
        source: `${project}/tree/${revision.repeat(40)}`,
        files: [
          { path: "SKILL.md", text: "---\ndescription: Notes.\n---\nWrite." },
          { path: "list.sh", text: `echo ${revision}` },
          { path: "check.sh", text: "echo check" },
          { path: "empty.txt", text: "" },
        ],
        leftOut: [
          { path: "odd?.txt", why: "name" },
          { path: "picture", why: "not_text" },
          { path: "huge", why: "large" },
        ],
      },
    }),
  );
  await openSkills(bo);
  await link(bo, "Import a skill").click();
  await bo.page.getByLabel("Or an address on GitHub").fill(project);
  for (const commit of ["a", "b"]) {
    revision = commit;
    await bo.button("Read from GitHub").click();
    await expect(main(bo)).toContainText(
      `${project}/tree/${commit.repeat(40)}`,
    );
    await expect(main(bo)).toContainText(
      "odd?.txt (its name doesn't work on every computer)",
    );
    await expect(main(bo)).toContainText("picture (not text)");
    await expect(main(bo)).toContainText("huge (larger than 200 kB)");
    await bo.page.getByText("empty.txt", { exact: true }).click();
    await expect(main(bo)).toContainText("This file is empty.");
    await expect(bo.button("Save skill")).toBeDisabled();
    await bo.page.getByText("list.sh", { exact: true }).click();
    await expect(
      bo.page.getByText(`echo ${commit}`, { exact: true }),
    ).toBeVisible();
    await expect(bo.button("Save skill")).toBeDisabled();
    await bo.page.getByText("check.sh", { exact: true }).click();
    await expect(
      bo.page.getByText("echo check", { exact: true }),
    ).toBeVisible();
    await expect(bo.button("Save skill")).toBeEnabled();
  }
  await bo.button("Save skill").click();
  await expect(bo.heading("notes")).toBeFocused();
  await expect(main(bo)).toContainText(
    `Imported from ${project}/tree/${"b".repeat(40)}`,
  );
  await bo.page.getByText("list.sh", { exact: true }).click();
  await expect(bo.page.getByText("echo b", { exact: true })).toBeVisible();
});
