import { expect } from "@playwright/test";
import { fits } from "./agentPages";
import { numbered } from "./conversation";
import { test } from "./journey";
import { refuse } from "./refusal";

test("Ana sees the last Try again without scrolling", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.sayAll(numbered(ana, 1, 12)); // more than fits on the screen
  await ana.hasSentAll();

  // Sending only starts to fail when all three are on the page. Then each one grows.
  let fail = () => {};
  const allWritten = new Promise<void>((done) => {
    fail = done;
  });
  await ana.page.route("**/messages", async (request) => {
    await allWritten;
    await refuse(request);
  });
  await ana.sayAll(numbered(ana, 13, 15));
  await expect(ana.page.getByText("Sending…")).toHaveCount(3);
  fail();
  const tryAgain = ana.button("Try again");
  await expect(tryAgain).toHaveCount(3);
  await expect(ana.message("Ana 15")).toContainText(
    "Not sent. Something went wrong here.",
  );

  // Playwright's own click would scroll to the button, so compare the places instead.
  const button = await tryAgain.last().boundingBox();
  const box = await ana.writeBox.boundingBox();
  if (!button || !box) throw new Error("The button or the write box is gone");
  expect(
    button.y + button.height,
    "the button ends above the box to write in",
  ).toBeLessThanOrEqual(box.y);

  await ana.page.unroute("**/messages");
  await tryAgain.last().click();
  await expect(tryAgain).toHaveCount(2);
  await expect(ana.message("Ana 15")).toContainText("Edit"); // only saved messages have it
});

test("the browser asks before Ana leaves with something unsent", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page } = ana;
  let asked = 0;
  page.on("dialog", async (dialog) => {
    if (dialog.type() === "beforeunload") asked++;
    await dialog.dismiss(); // she stays
  });
  let count = 0;
  const asks = async (why: string) => {
    await page.close({ runBeforeUnload: true });
    await expect.poll(() => asked, { message: why }).toBe(++count);
  };

  await ana.writeBox.fill("Half a thought");
  await asks("a message that isn't finished");
  await expect(ana.writeBox).toHaveValue("Half a thought");

  let answer = () => {};
  const held = new Promise<void>((go) => {
    answer = go;
  });
  await page.route("**/messages", async (route) => {
    await held;
    await refuse(route);
  });
  await ana.writeBox.press("Enter");
  await expect(page.getByText("Sending…")).toBeVisible();
  await asks("a message on its way");
  answer();
  await expect(ana.button("Try again")).toBeVisible();
  await asks("a message that couldn't be sent");
  await page.unroute("**/messages");
  await ana.button("Try again").click();
  await ana.hasSentAll();

  await page.getByRole("link", { name: "Workspace settings" }).click();
  const name = page.getByLabel("Name");
  await name.fill("Acme and friends");
  await asks("a form that isn't saved");
  await name.fill("Acme");

  const closed = page.waitForEvent("close");
  await page.close({ runBeforeUnload: true });
  await closed;
  expect(asked, "nothing is open any more").toBe(count);
});

test("the menu shows where a message wasn't sent, until it is", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page } = ana;
  const wide = page.viewportSize() ?? { width: 1280, height: 720 };
  await page.route("**/messages", refuse);
  await ana.say("Written on the train");
  await expect(ana.button("Try again")).toBeVisible();
  await page.getByRole("link", { name: "My work" }).click();
  await expect(ana.heading("My work")).toBeVisible();
  const channel = page.getByRole("link", { name: "# general" });
  await expect(channel).toContainText("Not sent");
  // On a phone the menu is closed, so its button says it.
  await page.setViewportSize({ width: 320, height: 640 });
  const menu = page.getByRole("button", { name: /^Menu/ });
  await expect(menu).toContainText("Not sent");
  await fits(ana);
  await page.setViewportSize(wide);

  await page.unroute("**/messages");
  await channel.click();
  await ana.button("Try again").click();
  await ana.hasSentAll();
  await expect(channel).not.toContainText("Not sent");
});

test("each unsent message names its retry and discard buttons", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.page.route("**/messages", refuse);
  await ana.sayAll(["First", "Second"]);
  for (const text of ["First", "Second"]) {
    const button = (action: string) =>
      ana.page.getByRole("button", { name: `${action}: ${text}`, exact: true });
    await expect(button("Try again")).toBeVisible();
    await button("Discard").click();
    await expect(button("Discard message")).toBeVisible();
  }
});
