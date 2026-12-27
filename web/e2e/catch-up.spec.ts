import { expect } from "@playwright/test";
import { request, test, turnOn } from "./aiHelp";
import { startTeam } from "./journey";
import type { Person } from "./person";
import { ways } from "./ticketing";

const answer = JSON.stringify({
  about: [{ text: "Paying fails with old cards", messages: [1] }],
  decided: [{ text: "Ana tells the customers", messages: [30] }],
  open: [],
});

/** Sends messages without the page, because there are many. */
async function sayMany({ page }: Person, channelId: string, count: number) {
  for (let n = 1; n <= count; n++)
    await request(page, "POST", `channels/${channelId}/messages`, {
      id: crypto.randomUUID(),
      text: `News ${n}`,
    });
}

test("Bo catches up on what is new in a channel", async ({ open, fake }) => {
  fake.say(answer);
  const { ana, bo } = await startTeam(open);
  await turnOn(ana, fake, "summaries");
  await bo.say("Before");
  await bo.hasSentAll(); // otherwise it can arrive after what is new
  const channelId = String(new URL(bo.page.url()).pathname.split("/")[4]);
  const { page } = bo;
  const channel = page.locator(".channel");
  const offer = channel.getByRole("button", {
    name: /^Summarize new messages/,
  });
  await expect(offer).toHaveCount(0); // nothing is new

  await page.getByRole("link", { name: "All channels" }).click();
  await expect(bo.heading("All channels")).toBeVisible();
  await sayMany(ana, channelId, 60); // more than the page loads at once
  await ways(bo, "Channels").getByRole("link", { name: "# general" }).click();
  await expect(bo.message("News 1")).toBeInViewport();
  await offer.click();
  await expect(
    channel.getByRole("group", { name: /^Send what is new/ }),
  ).toContainText(
    "It gets the text of 60 messages, and the names of their writers and of attached files.",
  );
  await expect(channel.getByRole("button", { name: "Cancel" })).toBeFocused();
  expect(fake.asked).toHaveLength(0);
  await channel.getByRole("button", { name: "Send messages" }).click();
  const text = channel.getByRole("region", { name: "Summary" });
  await expect(text).toContainText("It can be wrong. Only you can see it.");
  await expect(text).toContainText("60 messages were sent to");
  expect(fake.asked[0]).not.toContain("Before");

  // A point leads to its message, also if the page had to load it first.
  await text
    .getByRole("button", { name: /message of Ana/ })
    .first()
    .click();
  const first = channel
    .getByRole("listitem")
    .filter({ has: page.getByText("News 1", { exact: true }) });
  await expect(first).toBeFocused();
  await expect(first).toBeInViewport({ ratio: 1 });

  // It stays while Bo is elsewhere, although everything may be read by then.
  await channel.getByRole("button", { name: "Hide summary" }).click();
  await page.getByRole("link", { name: "All channels" }).click();
  await ways(bo, "Channels").getByRole("link", { name: "# general" }).click();
  await channel.getByRole("button", { name: "Show summary" }).click();
  await expect(text).toContainText("Paying fails with old cards");
  expect(fake.asked).toHaveLength(1);
});
