import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { moreOf } from "./more";

// As if somebody chose very large text in the browser's settings.
test.use({
  launchOptions: { args: ["--blink-settings=defaultFontSize=32"] },
});

test("names and a picture fit into a low window with large text", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, writeBox } = ana;
  await page.setViewportSize({ width: 640, height: 360 });
  // More people than fit into the window.
  await page.route(/\/workspaces\/[^/]+\/members$/, async (route) => {
    const response = await route.fetch();
    const all = await response.json();
    const bo = all.members.find(({ name }: { name: string }) => name === "Bo");
    for (const name of ["Cem", "Dana", "Eli", "Fay", "Gus", "Hana"])
      all.members.push({
        ...bo,
        id: `${bo.id.slice(0, -4)}${name.length}${name.charCodeAt(0)}`,
        name,
      });
    await route.fulfill({ response, json: all });
  });
  await page.reload();
  await writeBox.pressSequentially("@");
  const list = page.getByRole("listbox", { name: "People to mention" });
  const names = list.getByRole("option");
  await expect(names).toHaveCount(8);
  await expect(names.first()).toBeInViewport({ ratio: 1 });
  // A click arrives only if nothing lies over the name, such as the head of the channel.
  await names.first().click({ trial: true });
  await writeBox.press("ArrowUp"); // from the first to the last
  await expect(names.last()).toHaveAttribute("aria-selected", "true");
  await expect(names.last()).toBeInViewport({ ratio: 0.9 });
  await writeBox.press("Escape");
  await writeBox.fill("");

  const buffer = await page.screenshot();
  const chooser = page.waitForEvent("filechooser");
  await ana.button("Add files").click();
  await (await chooser).setFiles(
    ["first.png", "second.png"].map((name) => ({
      name,
      mimeType: "image/png",
      buffer,
    })),
  );
  await expect(page.getByText("2 files are ready to send.")).toBeAttached();
  await writeBox.press("Enter");
  const first = page
    .locator(".messages")
    .getByRole("link", { name: "first.png" });
  await first.focus();
  await page.keyboard.press("Enter");
  const view = page.getByRole("dialog", { name: "first.png" });
  const picture = view.getByRole("img");
  await expect(picture).toBeVisible();
  expect((await picture.boundingBox())?.height).toBeGreaterThan(150);
  await view.getByRole("button", { name: "Next" }).click();
  await expect(page.getByRole("dialog", { name: "second.png" })).toBeVisible();
});

test("messages and replies stay readable in a low window with large text", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.setViewportSize({ width: 640, height: 360 });
  await ana.sayAll(["First", "Second", "Third"]);

  async function read(area: string, text: string) {
    const words = page.locator(area).getByText(text, { exact: true });
    await words.evaluate((node) => node.scrollIntoView({ block: "center" }));
    await expect(page.locator(`${area} header`).first()).not.toBeInViewport();
    await expect(words).toBeInViewport({ ratio: 1 });
    await words.click({ trial: true });
  }

  await read(".channel", "Third");
  const message = ana.message("Third");
  await moreOf(message).click();
  await message.getByRole("link", { name: "Reply" }).click();
  // A thread goes to its place once its messages are there, also away from the box.
  await expect(
    page.locator(".thread").getByText("Third", { exact: true }),
  ).toBeInViewport();
  const reply = page.getByRole("textbox", { name: "Reply" });
  await reply.fill("Answer");
  await expect(reply).toBeInViewport({ ratio: 1 });
  await reply.press("Enter");
  await read(".thread", "Answer");
});
