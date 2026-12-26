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

test("day headings and times follow a change of zone without reloading", async ({
  open,
  browserName,
}) => {
  test.skip(browserName !== "chromium", "Changing zone needs a CDP session.");
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await ana.say("Which Tuesday?");
  await bo.sees("Which Tuesday?");
  const time = page
    .locator(".message")
    .filter({ hasText: "Which Tuesday?" })
    .locator("time");
  const session = await page.context().newCDPSession(page);
  for (const timezoneId of [
    "Pacific/Honolulu",
    "Pacific/Kiritimati",
    "Asia/Kolkata",
  ]) {
    await session.send("Emulation.setTimezoneOverride", { timezoneId });
    const expected = await time.evaluate((element: HTMLTimeElement) => {
      window.dispatchEvent(new Event("focus"));
      const sent = new Date(element.dateTime);
      return {
        day: sent.toLocaleDateString(undefined, { dateStyle: "full" }),
        title: sent.toLocaleString(undefined, {
          dateStyle: "full",
          timeStyle: "short",
        }),
      };
    });
    await expect(page.locator(".messages .day").last()).toHaveText(
      expected.day,
    );
    await expect(time).toHaveAttribute("title", expected.title);
  }
  await session.detach();
});
