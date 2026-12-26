import { execFileSync } from "node:child_process";
import { expect } from "@playwright/test";
import { agentTeam, work } from "./agentRuns";
import { test } from "./journey";
import { title } from "./ticketing";
import { databaseName } from "./worker";

// The same private copy that the server fixture made for this test.
function refuseWrites(table: "messages" | "runs") {
  const database = new URL(process.env.E2E_MAIN_DATABASE_URL ?? "");
  database.pathname = `/${databaseName}`;
  const sql = (statement: string) =>
    execFileSync("psql", ["-X", "-q", database.href, "-c", statement], {
      stdio: "pipe",
    });
  const change = table === "runs" ? "UPDATE OF state" : "INSERT";
  sql(`
    CREATE FUNCTION no_space() RETURNS trigger LANGUAGE plpgsql AS $$
    BEGIN RAISE EXCEPTION 'could not extend /private/data' USING ERRCODE = '53100'; END $$;
    CREATE TRIGGER full_disk BEFORE ${change} ON ${table}
    FOR EACH ROW EXECUTE FUNCTION no_space();
  `);
  return () => sql(`DROP TRIGGER full_disk ON ${table};`);
}

test("A message stays ready to send when the server fills up", async ({
  open,
  server,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const free = refuseWrites("messages");
  await ana.say("Meet by the river");
  const message = ana.message("Meet by the river");
  await expect(message).toContainText(
    "Not sent. The server's disk is full, so nothing can be saved. Make space on it, or ask its administrator, then try again.",
  );
  await expect(message).not.toContainText("/private");
  await expect.poll(server.log).toContain('cause="server disk is full');
  expect(server.log()).toContain('next="free disk space and try again"');
  expect(server.log()).not.toContain("Meet by the river");
  expect(server.log()).not.toContain("/private/data");
  await expect(
    message.getByRole("button", { name: "Copy details" }),
  ).toBeVisible();
  free();
  await ana.button("Try again").press("Enter");
  await ana.hasSentAll();
  await ana.page.reload();
  await expect(ana.message("Meet by the river")).toHaveCount(1);
});

test("A finished run reports itself when there is space again", async ({
  open,
  newRunner,
  server,
}) => {
  test.setTimeout(90_000);
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  const output = work(ana).getByRole("log").getByText("Output");
  await expect(output).toBeVisible({ timeout: 30_000 });
  const free = refuseWrites("runs");
  laptop.letAgentFinish();
  await expect.poll(server.log, { timeout: 20_000 }).toContain("disk is full");
  expect(server.log()).not.toContain("/private/data");
  await expect(work(ana)).toContainText("It works on this ticket now.");
  free();
  await expect(work(ana)).toContainText("It says that it has finished.", {
    timeout: 45_000,
  });
});
