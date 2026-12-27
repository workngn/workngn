import { expect } from "@playwright/test";
import { choose, text } from "./choosing";
import { startTeam, test } from "./journey";
import { refuse } from "./refusal";

for (const choice of ["Try again with", "Remove"]) {
  test(`ten files wait for the writer to choose ${choice}`, async ({
    open,
  }) => {
    const { ana, bo } = await startTeam(open);
    const { page, writeBox } = ana;
    await expect(writeBox).toBeVisible();
    const names = Array.from({ length: 10 }, (_, i) => `part-${i}.txt`);
    const failed = "part-4.txt";
    const waiting = page.getByRole("list", { name: "Files of this message" });
    const posts: string[] = [];
    page.on("request", (request) => {
      if (request.method() === "POST" && request.url().endsWith("/messages"))
        posts.push(request.url());
    });
    let refused = false;
    await page.route("**/workspaces/*/files", (route) => {
      if (
        !refused &&
        route.request().headers()["workbench-file-name"] === failed
      ) {
        refused = true;
        return refuse(route);
      }
      return route.continue();
    });
    await writeBox.fill("In order");
    await choose(
      ana,
      names.map((name) => text(name)),
    );
    await expect(waiting.getByRole("alert")).toContainText(failed);
    await expect(waiting.getByRole("progressbar")).toHaveCount(0);
    await expect(waiting.locator(".w-file-name")).toHaveText(names);
    await writeBox.press("Enter");
    await expect(writeBox).toHaveAccessibleDescription(/isn't uploaded/);
    await expect(writeBox).toHaveValue("In order");
    expect(posts).toHaveLength(0);

    await ana.button(`${choice} ${failed}`).press("Enter");
    const kept = names.filter((name) => choice !== "Remove" || name !== failed);
    await expect(
      page
        .getByRole("status")
        .filter({ hasText: `${kept.length} files are ready to send.` }),
    ).toHaveCount(1);
    await expect(writeBox).toBeFocused();
    expect(posts).toHaveLength(0);
    await writeBox.press("Enter");
    await expect(bo.message("In order").locator(".w-file-name")).toHaveText(
      kept,
    );
    expect(posts).toHaveLength(1);
  });
}

test("a recovered download has no stale warning or broken thumbnail", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const { page, writeBox } = bo;
  await expect(writeBox).toBeVisible();
  await writeBox.fill("Read this");
  await bo.loseConnection("now", false);
  await choose(bo, [{ ...text("plan.png"), mimeType: "image/png" }]);
  const waiting = page.getByRole("list", { name: "Files of this message" });
  await expect(waiting.getByRole("alert")).toContainText("goes up by itself");
  await bo.button("Send").click();
  await expect(writeBox).toHaveAccessibleDescription(/isn't uploaded/);
  await bo.getConnectionBack();
  await expect(
    page.getByRole("status").filter({ hasText: "plan.png is ready to send." }),
  ).toHaveCount(1);
  await expect(waiting.locator("img")).toHaveCount(0);
  await expect(page.getByText(/isn't uploaded/)).toHaveCount(0);
  await expect(writeBox).toHaveValue("Read this");
  await writeBox.press("Enter");
  const sent = ana.message("Read this");
  await expect(sent.getByRole("link", { name: /plan.png/ })).toHaveAttribute(
    "download",
    "plan.png",
  );
  await expect(sent.getByRole("img")).toHaveCount(0);
});

test("a ready file has the same name after reload and in another reader's message", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page, writeBox } = ana;
  await expect(writeBox).toBeVisible();
  const waiting = page.getByRole("list", { name: "Files of this message" });
  await choose(ana, [text("...")]);
  const ready = page.getByRole("status").filter({
    hasText: "file is ready to send.",
  });
  await expect(ready).toHaveCount(1);
  await expect(waiting.locator(".w-file-name")).toHaveText("file");
  await expect(ana.button("Remove file")).toBeVisible();

  const other = await page.context().newPage();
  await other.goto(page.url());
  await expect(
    other.getByRole("textbox", { name: "Message #general" }),
  ).toBeVisible();
  await expect(
    other.getByRole("list", { name: "Files of this message" }),
  ).toHaveCount(0);
  await other.close();
  page.once("dialog", (dialog) => dialog.accept());
  await page.reload();
  await expect(ready).toHaveCount(1);
  await expect(ana.button("Remove file")).toBeVisible();
  await writeBox.fill("Named on upload");
  await writeBox.press("Enter");
  const row = bo.message("Named on upload");
  await expect(row.locator(".w-file-name")).toHaveText("file");
  await expect(row.getByRole("link", { name: /Download/ })).toHaveAttribute(
    "download",
    "file",
  );
});
