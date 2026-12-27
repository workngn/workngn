import { createServer, type Socket } from "node:net";
import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

for (const removing of [false, true]) {
  const name = removing ? "download the export" : "Download export";
  test(`Signed out before choosing "${name}"`, { tag: "@webkit" }, async ({
    open,
  }) => {
    const { ana } = await startTeam(open);
    const { page } = ana;
    await page.getByRole("link", { name: "Workspace settings" }).click();
    await expect(
      page.getByRole("heading", { name: "Workspace settings" }),
    ).toBeVisible();
    if (removing) await ana.button("Delete workspace").click();
    const link = page.getByRole("link", { name, exact: true });
    await expect(link).toBeVisible();
    const downloads: string[] = [];
    page.on("download", (file) => downloads.push(file.suggestedFilename()));
    await page.context().clearCookies();
    const opened = page.waitForEvent("popup");
    await link.press("Enter");
    const refusal = await opened;
    refusal.on("download", (file) => downloads.push(file.suggestedFilename()));
    await expect(refusal.locator("body")).toContainText("Sign in again");
    // The page stays as it was, because the app has no way back from a page with only a text.
    await expect(page).toHaveURL(/\/settings$/);
    expect(downloads).toEqual([]);
  });
}

test("a member opening an export link can ask an owner", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "Workspace settings" }).click();
  const href = await ana.page
    .getByRole("link", { name: "Download export" })
    .getAttribute("href");
  if (!href) throw new Error("Missing export link");
  const reply = await bo.page.goto(href);
  expect(reply?.status()).toBe(403);
  await expect(bo.page.locator("body")).toContainText("Ask an owner");
});

// Like an aborted export, the response ends without the last HTTP chunk.
test("a broken export never becomes a finished file", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.getByRole("link", { name: "Workspace settings" }).click();
  const link = page.getByRole("link", { name: "Download export" });
  await expect(link).toBeVisible();

  const connections = new Set<Socket>();
  const server = createServer((socket) => {
    connections.add(socket);
    socket.on("error", () => socket.destroy());
    socket.on("data", () => {
      socket.write(
        "HTTP/1.1 200 OK\r\nContent-Type: application/zip\r\n" +
          'Content-Disposition: attachment; filename="Acme.zip"\r\n' +
          "Transfer-Encoding: chunked\r\n\r\n4\r\nPK03\r\n",
      );
    });
  });
  await new Promise<void>((ready) => server.listen(0, "127.0.0.1", ready));
  try {
    const location = `http://127.0.0.1:${server.address().port}/broken`;
    await page
      .context()
      .route("**/export", (route) =>
        route.fulfill({ status: 302, headers: { location } }),
      );
    const started = page.waitForEvent("download");
    await link.click();
    const file = await started;
    expect(file.suggestedFilename()).toBe("Acme.zip");
    for (const socket of connections) socket.destroy();
    expect(await file.failure()).toBeTruthy();
    await expect(file.path()).rejects.toThrow();
  } finally {
    server.close();
    for (const socket of connections) socket.destroy();
  }
});
