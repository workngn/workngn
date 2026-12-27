import { expect } from "@playwright/test";
import { connectComputer, link } from "./agentPages";
import { startTeam, test } from "./journey";

test("the computer shows a newer Claude Code after a check", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  const runner = newRunner();
  runner.installClaude("strange");
  await connectComputer(ana, runner);
  await link(ana, "See all computers").click();
  await expect(ana.heading("Computers")).toBeVisible();
  const main = ana.page.getByRole("main");
  await expect(main).toContainText(
    "can't use Claude Code on this computer yet",
    {
      timeout: 20_000,
    },
  );
  await runner.connectClaude();
  await main.getByRole("button", { name: /^Check again/ }).click();
  await expect(main).toContainText(
    "Git and Claude Code 2.1.400 are installed.",
    {
      timeout: 20_000,
    },
  );
  await expect(main).toContainText(
    "Claude Code is newer than the version that Workngn knows. You don't need to do anything.",
  );
});
