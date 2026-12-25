import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { threadsOf } from "./thread";

const train = ["In the tunnel", "Still in the tunnel", "Nearly there"];

test("what Bo writes without a connection goes out by itself, once and in order", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  await bo.say("On my way");
  await bo.hasSentAll();
  // The first one is saved, but the answer gets lost. The computer doesn't say so.
  const lost = bo.loseConnection("before an answer", false);
  await bo.say(train[0] ?? "");
  await lost;
  await bo.sayAll(train.slice(1));
  await expect(bo.page.getByText(/goes out by itself/).first()).toBeVisible();
  await expect(bo.page.getByRole("link", { name: /^# general/ })).toContainText(
    "Not sent",
  );
  await bo.getConnectionBack();
  await bo.hasSentAll(); // without pressing anything
  const lines = ana.page.getByRole("main").getByRole("listitem");
  await expect(lines.filter({ hasText: "Nearly there" })).toHaveCount(1);
  const texts = (await lines.allInnerTexts()).join("\n");
  const places = train.map((text) => texts.indexOf(text));
  expect(places).toEqual([...places].sort((a, b) => a - b));
  for (const text of train) expect(texts.split(text)).toHaveLength(2);
});

test("a phone that threw the page away brings back what wasn't sent", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  bo.page.on("dialog", (dialog) => dialog.accept()); // a phone doesn't ask
  await bo.say("Lunch?");
  await bo.hasSentAll();
  await threadsOf(bo).open("Lunch?");
  // Until the replies have loaded, losing the connection takes the box away.
  await expect(threadsOf(bo).inThread("Lunch?")).toBeVisible();
  await bo.loseConnection("now", false);
  await threadsOf(bo).reply("At twelve");
  await expect(bo.page.getByText(/goes out by itself/).first()).toBeVisible();
  await bo.writeBox.fill("And then we could");
  await bo.getConnectionBack();
  await bo.page.reload();
  await expect(bo.writeBox).toHaveValue("And then we could");
  await bo.hasSentAll();
  await threadsOf(ana).open("Lunch?");
  await expect(threadsOf(ana).panel.getByText("At twelve")).toHaveCount(1);
});
