import { expect } from "@playwright/test";
import type { Person } from "./person";

/** What someone does and sees in threads. The channel and the open thread are told apart. */
export function threadsOf({ name, page }: Person) {
  const panel = page.getByRole("complementary", { name: "Thread in #general" });
  const body = panel.locator(".w-panel-body");
  const channel = page.locator(".channel");
  const box = panel.getByRole("textbox", { name: "Reply" });
  const withText = (text: string) => ({
    has: page.getByText(text, { exact: true }),
  });

  return {
    panel,
    /** The part of the panel that scrolls. */
    body,
    channel,
    box,
    /** A message in the channel. */
    inChannel: (text: string) =>
      channel.getByRole("listitem").filter(withText(text)),
    /** A message in the open thread. */
    inThread: (text: string) =>
      panel.getByRole("listitem").filter(withText(text)),
    /** Waits until the panel stands still, because it slides in. */
    async standsStill() {
      await panel.evaluate((element) =>
        Promise.all(element.getAnimations().map((one) => one.finished)),
      );
    },
    async open(text: string) {
      const message = channel.getByRole("listitem").filter(withText(text));
      await message.hover();
      await message.getByRole("link", { name: "Reply", exact: true }).click();
      await expect(box, `${name} can reply at once`).toBeFocused();
    },
    async reply(text: string, alsoInChannel = false) {
      if (alsoInChannel) await panel.getByRole("checkbox").check();
      await box.fill(text);
      await box.press("Enter");
    },
  };
}
