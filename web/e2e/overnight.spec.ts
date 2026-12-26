import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

for (const place of ["channel", "inbox"]) {
  test(`yesterday's message shows its date in the ${place}`, async ({
    open,
  }) => {
    const { ana, bo } = await startTeam(open);
    const { page, writeBox } = bo;
    await ana.say("<@channel> Tomorrow works");
    await ana.hasSentAll();
    if (place === "inbox")
      await page.getByRole("link", { name: /^Inbox/ }).click();
    const row = page
      .getByRole("listitem")
      .filter({ hasText: "Tomorrow works" });
    const time = row.locator("time");
    const { evening, today, tomorrow } = await time.evaluate((element) => {
      const sent = new Date((element as HTMLTimeElement).dateTime);
      const evening = new Date(sent).setHours(23, 59, 30, 0);
      const next = new Date(evening + 60_000);
      return {
        evening,
        today: sent.toLocaleTimeString(undefined, { timeStyle: "short" }),
        tomorrow: sent.toLocaleString(undefined, {
          day: "numeric",
          month: "short",
          year:
            sent.getFullYear() === next.getFullYear() ? undefined : "numeric",
          hour: "numeric",
          minute: "2-digit",
        }),
      };
    });
    // Start the page with the pretend clock already in place.
    await page.clock.install({ time: evening });
    await page.reload();
    await expect(time).toHaveText(today);
    if (place === "channel") {
      await writeBox.fill("See you then");
      await writeBox.selectText();
    }

    await page.clock.fastForward(31_000);
    await expect(time).toHaveText(tomorrow);
    if (place === "channel") {
      await expect(writeBox).toHaveValue("See you then");
      await expect(writeBox).toHaveJSProperty("selectionStart", 0);
      await expect(writeBox).toHaveJSProperty("selectionEnd", 12);
    }
  });
}
