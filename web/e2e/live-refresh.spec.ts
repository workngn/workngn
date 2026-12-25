import { expect, type Page } from "@playwright/test";
import { connectComputer, link, openAgents } from "./agentPages";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import { title } from "./ticketing";

/** Send one kind of news at a time, without other updates from the server. */
async function controlNews(page: Page) {
  let number = 0;
  let send: (kind: string, channelId?: string) => void;
  await page.routeWebSocket(/\/live/, (socket) => {
    send = (kind, channelId) =>
      socket.send(
        JSON.stringify({
          kind,
          number: ++number,
          channelId,
          messageId: "2",
        }),
      );
    send("ready");
  });
  await page.reload();
  await expect.poll(() => number).toBeGreaterThan(0);
  return async (kind: string, path: RegExp, channelId?: string) => {
    const answer = page.waitForResponse(path);
    send(kind, channelId);
    expect((await answer).ok()).toBe(true);
  };
}

test("an open run updates what the agent received and keeps the reply", async ({
  open,
  newRunner,
}) => {
  const laptop = newRunner();
  const { ana } = await agentTeam(open, laptop);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await ana.page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await laptop.run();
  await expect(work(ana).getByText("What Claude received")).toBeVisible();
  const projects = ana.page.waitForResponse(/\/projects$/);
  const news = await controlNews(ana.page);
  const home = (await (await projects).json()).projects[0].homeChannelId;
  const sent = /\/runs\/[^/]+\/sent$/;
  let text = "Original text";
  await ana.page.route(sent, (route) =>
    route.fulfill({
      json: { parts: [{ kind: "instructions", text }] },
    }),
  );
  await work(ana).getByText("What Claude received").click();
  await expect(work(ana).getByText(text, { exact: true })).toBeVisible();
  const reply = ana.page.getByLabel("Reply", { exact: true });
  await reply.fill("Still writing");
  for (const kind of [
    "message_deleted",
    "tickets_changed",
    "channels_changed",
  ]) {
    text = `Updated after ${kind}`;
    await news(kind, sent, home);
    await expect(work(ana).getByText(text, { exact: true })).toBeVisible();
  }
  await expect(reply).toHaveValue("Still writing");
  laptop.letAgentFinish();
});

test("channel news refreshes both folder lists and keeps the question open", async ({
  open,
  newRunner,
}) => {
  const { ana } = await agentTeam(open, newRunner());
  await openAgents(ana);
  await link(ana, "Claude").click();
  await expect(ana.heading("Claude Agent")).toBeVisible();
  const news = await controlNews(ana.page);
  await ana.button("Remove the folder for PAY").click();
  let reads = 0;
  ana.page.on("response", (answer) => {
    if (answer.url().endsWith("/folders") && answer.ok()) reads++;
  });
  await news("channels_changed", /\/folders$/);
  await expect.poll(() => reads).toBe(2);
  await expect(ana.button("Keep approval")).toBeVisible();
});

test("My work checks both lists when agents or members change", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await link(ana, "My work").click();
  await expect(ana.heading("My work")).toBeVisible();
  const news = await controlNews(ana.page);
  await expect(ana.heading("Nothing is assigned to you")).toBeVisible();
  for (const kind of ["agents_changed", "members_changed"]) {
    const runs = ana.page.waitForResponse(/\/my-runs$/);
    await news(kind, /\/my-tickets$/);
    expect((await runs).ok()).toBe(true);
  }
});

test("member news refreshes computers and keeps the question open", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  await connectComputer(ana, newRunner());
  await link(ana, "Computers").click();
  await expect(ana.heading("Computers")).toBeVisible();
  const news = await controlNews(ana.page);
  await ana.page.getByRole("button", { name: /^Disconnect/ }).click();
  await news("members_changed", /\/computers$/);
  await expect(ana.button("Keep computer")).toBeVisible();
});

test("skill history checks agents and members and keeps the question open", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await link(ana, "Skills").click();
  await link(ana, "Write a skill").click();
  await ana.page.getByLabel("Name").fill("database-changes");
  await ana.page.getByLabel("When to use it").fill("Changing the database.");
  await ana.page.getByLabel("Instructions").fill("Write a migration.");
  await ana.button("Save skill").click();
  await expect(ana.heading("database-changes")).toBeVisible();
  const news = await controlNews(ana.page);
  await expect(ana.heading("Versions")).toBeVisible();
  await ana.button("Archive skill").click();
  for (const kind of ["agents_changed", "members_changed"])
    await news(kind, /\/skills\/[^/]+$/);
  await expect(ana.button("Keep skill")).toBeVisible();
});
