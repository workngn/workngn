import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { moreOf } from "./more";
import { threadsOf } from "./thread";
import { checkLayout } from "./writeLayout";

// Only Chromium has this setting. It counts for media queries too, like a person's own text size.
test.use({ launchOptions: { args: ["--blink-settings=defaultFontSize=32"] } });
test.skip(
  ({ browserName }) => browserName !== "chromium",
  "only Chromium has this setting",
);

test("messages and replies get the whole line", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.setViewportSize({ width: 400, height: 900 });
  await checkLayout(ana.writeBox, true);
  await bo.say("Lunch");
  const thread = threadsOf(ana);
  const message = thread.inChannel("Lunch");
  await moreOf(message).press("Enter");
  await message.getByRole("link", { name: "Reply" }).press("Enter");
  await expect(thread.box).toBeVisible();
  await thread.standsStill();
  await checkLayout(thread.box, true);
});
