import { expect } from "@playwright/test";
import { test, turnOn } from "./aiHelp";
import { openMore } from "./more";
import { threadsOf } from "./thread";

const topic = "When can we launch?";
const question = "Who will be on call?";

// An open summary leaves little room for the messages below it.
for (const phone of [false, true]) {
  test(`the box to write in doesn't cover the message that somebody opens${phone ? " on a phone" : ""}`, async ({
    open,
    fake,
  }) => {
    const cem = await open("Cem", { phone });
    await cem.signUp();
    await cem.createWorkspace("Acme");
    await turnOn(cem, fake, "summaries");
    await cem.saveAll([topic]);
    const { panel, inThread } = threadsOf(cem);
    const row = cem.message(topic);
    if (phone) await openMore(row);
    else await row.hover();
    await row.getByRole("link", { name: "Reply", exact: true }).click();
    await expect(inThread(topic)).toBeVisible();
    await cem.saveAll([
      ...Array.from({ length: 20 }, (_, i) => `Reply ${i + 1}`),
      question,
    ]);
    await expect(inThread(question)).toBeVisible();

    fake.say(
      JSON.stringify({
        about: [{ text: "Launch date", messages: [1] }],
        decided: [],
        open: [{ text: "On-call cover", messages: [22] }],
      }),
    );
    await panel.getByRole("button", { name: /^Summarize with/ }).click();
    await panel.getByRole("button", { name: "Send thread" }).click();
    const source = (point: string) =>
      panel
        .getByRole("region", { name: "Summary" })
        .getByRole("listitem")
        .filter({ hasText: point })
        .getByRole("button", { name: /message of Cem/ });
    for (const [point, original] of [
      ["Launch date", topic],
      ["On-call cover", question],
    ] as const) {
      await source(point).click();
      const message = inThread(original);
      await expect(message).toBeFocused();
      const end = await message.evaluate(
        (one) => one.getBoundingClientRect().bottom,
      );
      const box = await panel
        .locator(".below")
        .evaluate((below) => below.getBoundingClientRect().top);
      expect(end).toBeLessThanOrEqual(box);
    }
  });
}
