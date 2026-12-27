import { execFileSync } from "node:child_process";
import { expect } from "@playwright/test";
import { connectComputer, createAgent, link, openAgents } from "./agentPages";
import { work } from "./agentRuns";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { main, openProject, startProject, title } from "./ticketing";

// Only the checkout and the test runner's home, even on a computer with its own Git settings.
function git(folder: string, ...args: string[]) {
  return String(
    execFileSync("git", ["-C", folder, ...args], {
      env: {
        HOME: `${folder}/..`,
        GIT_CONFIG_NOSYSTEM: "1",
        PATH: process.env.PATH,
      },
    }),
  ).trim();
}

async function start(person: Person, agent: string, subject: string) {
  await title(person).fill(subject);
  await person.button("Create ticket").click();
  await expect(person.heading(subject)).toBeVisible();
  await person.page.getByLabel("Assignee").selectOption(agent);
  await person.button(`Start ${agent}`).click();
}

async function review(person: Person) {
  await expect(person.page.getByLabel("Status")).toHaveValue("in_review", {
    timeout: 30_000,
  });
}

test("two computers keep their work separate through a stop and feedback", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  test.slow();
  const { ana, bo } = await startTeam(open);
  const claude = newRunner();
  const codex = newRunner({ other: "codex" });
  codex.installPretendCodex();
  await connectComputer(ana, claude);
  await createAgent(ana, "Claude");
  await claude.connectClaude();
  await connectComputer(bo, codex);
  expect(await codex.command("coding-tools", "connect")).toContain(
    "Connected: Codex.",
  );
  await openAgents(bo);
  await link(bo, "Create an agent").click();
  await bo.page.getByLabel("Name").fill("Rex");
  await bo.page.getByLabel("Coding tool").selectOption("Codex");
  await bo.button("Create agent").click();
  await expect(bo.heading("Rex Agent")).toBeVisible();

  await startProject(ana);
  await openProject(bo);
  const left = claude.newProject("checkout");
  const right = codex.newProject("checkout");
  expect(left).not.toBe(right);
  const originals = () =>
    [left, right].map((folder) => git(folder, "rev-parse", "main"));
  const before = originals();
  expect(await claude.command("allow", "PAY", left)).toContain("Allowed.");
  expect(await codex.command("allow", "PAY", right)).toContain("Allowed.");
  await codex.allowOther("PAY");

  // Claude waits for our signal while Rex changes the same file in another copy.
  const first = "agent/PAY-1-1";
  const second = "agent/PAY-2-1";
  await start(ana, "Claude", "Keep the receipt");
  await expect(work(ana).getByRole("log")).toContainText("go test ./...");
  await start(bo, "Rex", "Limit retries");
  await review(bo);
  await expect(work(ana)).toContainText("It works on this ticket now.");
  for (const [folder, branch] of [
    [left, first],
    [right, second],
  ] as const) {
    expect(
      git(folder, "worktree", "list", "--porcelain").split("\n"),
    ).toContain(`branch refs/heads/${branch}`);
  }
  expect(git(right, "show", `${second}:retry.txt`)).toBe("Try again");
  await ana.button("Stop Claude").click();
  await claude.shows("The agent has ended: stopped");
  await expect(ana.button("Continue with Claude")).toBeVisible();

  // Bo accepts the revision while Ana's ticket is stopped.
  const changes = main(bo).getByRole("link", { name: "Read the changes" });
  await changes.click();
  await bo.page
    .getByLabel("Comment on the whole result")
    .fill("Twice is enough.");
  await bo.button("Add comment").click();
  await bo.button("Send back to Rex").click();
  await bo.button("Send back").click();
  await main(bo).getByRole("link", { name: "See run 2" }).click();
  await review(bo);
  expect(git(right, "show", `${second}:retry.txt`)).toBe("Try twice");
  const revised = git(right, "rev-parse", second);
  await changes.first().click();
  await expect(main(bo)).toContainText("Try twice");
  await bo.button("Accept result").click();
  await bo.page
    .getByRole("group", { name: /^Accept the result/ })
    .getByRole("button", { name: "Accept result" })
    .click();
  await expect(bo.heading("Accepted by Bo")).toBeVisible();
  await expect(main(bo)).toContainText(`commit ${revised.slice(0, 7)}`);

  await ana.button("Continue with Claude").click();
  await ana.button("Continue run").click();
  await expect(work(ana)).toContainText("It goes on from run 1");
  claude.letAgentFinish();
  await review(ana);
  expect(git(left, "show", `${first}:retry.txt`)).toBe("Try again");
  expect(git(right, "rev-parse", second)).toBe(revised);
  for (const [folder, branch] of [
    [left, first],
    [right, second],
  ] as const) {
    expect(
      git(folder, "branch", "--format=%(refname:short)", "--list", "agent/*"),
    ).toBe(branch);
  }
  expect(originals()).toEqual(before);
});
