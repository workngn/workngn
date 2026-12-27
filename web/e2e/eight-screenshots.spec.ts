import { expect, type Locator } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMore } from "./more";
import { threadsOf } from "./thread";

for (const phone of [false, true]) {
  test(`Eight screenshots in one reply on a ${phone ? "phone" : "wide page"}`, async ({
    open,
  }) => {
    const { ana: sender, bo: reader } = await startTeam(open, {
      phone,
      cable: true,
    });
    const { page } = reader;
    const author = threadsOf(sender);
    const thread = threadsOf(reader);
    const question = "Where does it stop?";
    await sender.say(question);
    await author.open(question);
    await reader.sees(question);
    async function openThread() {
      if (phone) {
        const row = thread.inChannel(question);
        await openMore(row);
        await row.getByRole("link", { name: "Reply", exact: true }).tap();
        await expect(thread.box).toBeVisible();
      } else await thread.open(question);
      await thread.standsStill();
    }
    await openThread();

    const buffer = await sender.page.screenshot();
    async function send(text: string, names: string[]) {
      const chooser = sender.page.waitForEvent("filechooser");
      await author.panel.getByRole("button", { name: "Add files" }).click();
      await (await chooser).setFiles(
        names.map((name) => ({ name, mimeType: "image/png", buffer })),
      );
      const files = author.panel.getByRole("list", {
        name: "Files of this message",
      });
      await expect(files.getByRole("listitem")).toHaveCount(names.length);
      await expect(files.getByRole("progressbar")).toHaveCount(0);
      await author.reply(text);
      await expect(thread.inThread(text)).toBeVisible();
    }
    const sentence = "Look at the sixth step.";
    const name = (n: number) => `step-${n}.png`;
    await send("Before the change", ["before.png"]);
    await send(
      sentence,
      Array.from({ length: 8 }, (_, i) => name(i + 1)),
    );
    const third = thread.panel.getByRole("link", { name: name(3) });
    const view = page.getByRole("dialog", { name: /step-/ });
    const button = (label: string) =>
      view.getByRole("button", { name: label, exact: true });
    const press = (target: Locator) => (phone ? target.tap() : target.click());
    async function at(n: number) {
      await expect(view).toHaveAccessibleName(name(n));
      await expect(view.getByText(new RegExp(`^${n} of 8,`))).toBeVisible();
    }
    async function returned() {
      await expect(view).toBeHidden();
      await expect(third).toBeFocused();
      await expect(third).toBeInViewport();
    }
    const steps = () => page.evaluate(() => history.length);
    const before = await steps();
    await third.press("Enter");
    await at(3);
    for (const n of [2, 1]) {
      await page.keyboard.press("ArrowLeft");
      await at(n);
    }
    await expect(button("Previous")).toBeDisabled();
    for (let n = 2; n <= 8; n++) {
      await page.keyboard.press("ArrowRight");
      await at(n);
    }
    await expect(button("Next")).toBeDisabled();
    expect(await steps()).toBe(before + 1);
    await page.keyboard.press("Escape");
    await returned();
    await expect(thread.inThread(sentence)).toBeVisible();

    await press(third);
    await at(3);
    await press(button("Next"));
    await at(4);
    const image = view.getByRole("img");
    await image.dispatchEvent("error");
    const retry = view.getByRole("button", { name: /Try again with step-4/ });
    await expect(retry).toContainText("This picture couldn't load.");
    await press(retry);
    await expect
      .poll(() => image.evaluate((img: HTMLImageElement) => img.naturalWidth))
      .toBeGreaterThan(0);
    await press(button("Next"));
    await at(5);
    await image.dispatchEvent("error");
    await expect(view.getByText("Try again", { exact: true })).toBeVisible();
    await press(button("Next"));
    await at(6);
    const download = page.waitForEvent("download");
    await press(view.getByRole("link", { name: `Download ${name(6)}` }));
    expect((await download).suggestedFilename()).toBe(name(6));
    // The dialog makes the rest of the page inert. Read the underlying row directly.
    const row = page.locator(".thread .message").filter({ hasText: name(3) });
    const top = () => row.evaluate((el) => el.getBoundingClientRect().top);
    const start = await top();
    async function still() {
      await at(6);
      expect(Math.abs((await top()) - start)).toBeLessThan(2);
    }
    await author.reply("One more detail");
    await expect(page.locator(".thread")).toContainText("One more detail");
    await still();
    const sent = author.inThread(sentence);
    await sent.hover();
    await sent.getByRole("button", { name: "Edit", exact: true }).click();
    const edit = author.panel.getByLabel("Edit message");
    await edit.fill("Check step six.");
    await edit.press("Enter");
    await expect(row).toContainText("Check step six.");
    await still();
    await reader.loseConnection("now", true);
    await author.reply("Sent while offline");
    await expect(author.inThread("Sent while offline")).toBeVisible();
    await still();
    await reader.getConnectionBack();
    await expect(page.locator(".thread")).toContainText("Sent while offline");
    await still();
    await page.goBack();
    await returned();

    await press(third);
    await at(3);
    await button("Close").evaluate((el: HTMLButtonElement) => {
      el.click();
      el.click();
    });
    await returned();
    await press(third);
    await at(3);
    await page.reload();
    await expect(third).toBeVisible();
    await expect(view).toBeHidden();
    await page.goBack();
    await expect(thread.panel).toBeHidden();
    await expect(thread.inChannel(question)).toBeVisible();

    await openThread();
    await expect(third).toBeVisible();
    await press(third);
    await at(3);
    const corrected = author.panel
      .locator(".message")
      .filter({ hasText: name(3) });
    await corrected.hover();
    await corrected
      .getByRole("button", { name: "Delete", exact: true })
      .click();
    await sender.button("Delete message").click();
    await expect(view).toBeHidden();
    await expect(
      thread.panel.getByText("The picture you opened is no longer here."),
    ).toBeInViewport();
    await expect(
      thread.panel.getByRole("link", { name: "before.png" }),
    ).toBeVisible();
    await expect
      .poll(() => page.evaluate(() => Boolean(history.state?.largePicture)))
      .toBe(false);
    await page.goBack();
    await expect(thread.panel).toBeHidden();
    await expect(thread.inChannel(question)).toBeVisible();
  });
}
