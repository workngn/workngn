import { expect, type Locator } from "@playwright/test";
import { tabKey } from "./keys";

function bounds(locator: Locator) {
  return locator.evaluate((node) => {
    const { left, right, top, bottom, width } = node.getBoundingClientRect();
    return { left, right, top, bottom, width };
  });
}

export async function checkLayout(box: Locator, stacked: boolean) {
  await expect(box).toBeVisible();
  const tab = tabKey(box.page());
  const form = box.locator("xpath=ancestor::form");
  const add = form.getByRole("button", { name: "Add files" });
  const send = form.getByRole("button", { name: "Send", exact: true });
  // The page draws the box again a moment after its width changed.
  const spare = async () =>
    (await bounds(form)).width - (await bounds(box)).width;
  if (stacked) await expect.poll(spare).toBeLessThan(1);
  else await expect.poll(spare).toBeGreaterThan(1);
  const field = await bounds(box);
  const clip = await bounds(add);
  const button = await bounds(send);
  if (stacked) {
    expect(clip.top).toBeGreaterThanOrEqual(field.bottom);
    expect(button.top).toBeGreaterThanOrEqual(field.bottom);
    await box.press(tab);
    await expect(add).toBeFocused();
    await add.press(tab);
  } else {
    expect(clip.right).toBeLessThanOrEqual(field.left);
    expect(field.right).toBeLessThanOrEqual(button.left);
    await add.press(tab);
    await expect(box).toBeFocused();
    await box.press(tab);
  }
  await expect(send).toBeFocused();
}
