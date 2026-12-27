import { expect } from "@playwright/test";
import { choose } from "./choosing";
import { startTeam, test } from "./journey";

const uploads = "**/api/v1/workspaces/*/files";

test("eight photos keep their channel and order when the third finishes first", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page, writeBox } = ana;
  await page.getByRole("link", { name: "All channels" }).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await ana.button("Create channel").click();
  await page.getByLabel("Name").fill("other");
  await ana.button("Create channel").click();
  await expect(ana.heading("# other")).toBeVisible();
  await page.getByRole("link", { name: /^# general/ }).click();
  await expect(ana.heading("# general")).toBeVisible();

  const buffer = await page.screenshot();
  const photos = Array.from({ length: 8 }, (_, i) => ({
    name: `${i + 1}.png`,
    mimeType: "image/png",
    buffer,
  }));
  let release = () => {};
  const held = new Promise<void>((done) => {
    release = done;
  });
  await page.route(uploads, async (route) => {
    const name = route.request().headers()["workbench-file-name"];
    if (name !== "3.png") await held;
    await route.continue();
  });
  const list = page.getByRole("list", { name: "Files of this message" });
  const sentence = "The roof is finished";
  try {
    await choose(ana, photos.slice(0, 3));
    await expect(list.getByRole("listitem").nth(2)).toContainText(
      "Ready to send",
    );
    await writeBox.fill(sentence);
    await choose(ana, photos.slice(3));
    await expect(list.getByRole("listitem")).toHaveCount(8);
    await expect(list.getByRole("progressbar")).toHaveCount(3);
    await expect(list.getByText("Waiting to upload")).toHaveCount(4);
    await ana.button("Remove 2.png").press("Enter");
    await expect(list.getByRole("listitem")).toHaveCount(7);
    await page.getByRole("link", { name: /^# other/ }).click();
    await expect(ana.heading("# other")).toBeVisible();
    await expect(list).toBeHidden();
  } finally {
    release();
  }
  await page.getByRole("link", { name: /^# general/ }).click();
  await expect(ana.heading("# general")).toBeVisible();
  await expect(writeBox).toHaveValue(sentence);
  await expect(page.getByText("7 files are ready to send.")).toBeAttached();
  await ana.button("Send").click();
  await expect(list).toBeHidden();
  const received = bo.message(sentence);
  await expect(received).toHaveCount(1);
  await expect(received.locator(".w-file-name")).toHaveText(
    photos.filter((one) => one.name !== "2.png").map((one) => one.name),
  );
});

test("a phone announces one waiting group and names interrupted photos after reload", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open, { phone: true, cable: true });
  const { page, writeBox } = bo;
  const list = page.getByRole("list", { name: "Files of this message" });
  const buffer = await page.screenshot();
  const photo = (name: string) => ({ name, mimeType: "image/png", buffer });
  await choose(bo, [photo("first.png")]);
  await expect(page.getByText("first.png is ready to send.")).toBeAttached();
  await writeBox.fill("Before lunch");
  await bo.loseConnection("now", false);
  await choose(bo, [photo("second.png"), photo("third.png")]);
  await expect(
    page.getByText(/2 of 3 waiting for the connection/),
  ).toBeVisible();
  await expect(list.getByRole("alert")).toHaveCount(0);
  await expect(
    page.getByRole("status").filter({ hasText: "2 files are waiting" }),
  ).toHaveCount(1);
  await bo.button("Send").tap();
  await expect(page.getByText(/Nothing was sent. Wait for/)).toBeVisible();
  await expect(writeBox).toHaveValue("Before lunch");
  await page.route(uploads, (route) => route.abort());
  await bo.getConnectionBack();
  await expect(bo.button("Try again with second.png")).toBeVisible();
  await expect(bo.button("Try again with third.png")).toBeVisible();
  await expect(page.getByText(/Nothing was sent. Wait for/)).toBeHidden();
  page.on("dialog", (dialog) => dialog.accept());
  await page.reload();
  await expect(bo.heading("# general")).toBeVisible();
  await expect(writeBox).toHaveValue("Before lunch");
  const rows = list.getByRole("listitem");
  await expect(rows.first()).toContainText("Ready to send");
  for (const name of ["second.png", "third.png"]) {
    await expect(rows.filter({ hasText: name })).toContainText("add it again");
    await expect(bo.button(`Try again with ${name}`)).toHaveCount(0);
  }
});

test("a duplicate can be removed by keyboard without losing its namesake", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const first = {
    name: "roof.png",
    mimeType: "image/png",
    buffer: await page.screenshot(),
  };
  await choose(ana, [first]);
  await expect(page.getByText("roof.png is ready to send.")).toBeAttached();
  const next = { ...first, buffer: await page.screenshot() };
  await choose(ana, [first, next]);
  await expect(page.getByText(/You already chose this photo/)).toBeVisible();
  await ana.button("Remove roof.png (2 of 3)").press("Enter");
  await expect(ana.writeBox).toBeFocused();
  await expect(page.getByText("2 files are ready to send.")).toBeAttached();
  await ana.say("Both views");
  await expect(bo.message("Both views").locator(".w-file-name")).toHaveText([
    first.name,
    next.name,
  ]);
});
