import { expect, test } from "@playwright/test";
import { tabKey } from "./keys";

for (const width of [360, 960]) {
  test(`desktop setup with the keyboard at ${width}px @webkit`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 620 });
    await page.route("**/*", (route) => {
      const file = new URL(route.request().url()).pathname.slice(1);
      if (["index.html", "own.js", "own.css"].includes(file))
        return route.fulfill({ path: `../desktop/pages/${file}` });
      if (["fonts.css", "base.css", "tokens.css", "parts.css"].includes(file))
        return route.fulfill({ path: `src/design/${file}` });
      return route.abort();
    });
    await page.addInitScript(() => {
      const app = window as unknown as { show(view: object): void };
      const places = { page: "places", here: "yes", address: "" };
      Object.assign(window, {
        __TAURI_INTERNALS__: {
          async invoke(
            request: string,
            data: { here?: boolean; address?: string },
          ) {
            if (request === "own_view") return places;
            if (request === "own_places") app.show(places);
            if (request === "own_place")
              app.show(
                data.here
                  ? { page: "local", local: { step: "name" } }
                  : { ...places, page: "choose" },
              );
            if (request === "own_open")
              app.show({ page: "looking", address: data.address });
          },
        },
      });
    });
    await page.goto("https://desktop.example.com/index.html");
    const heading = page.getByRole("heading", { level: 1 });
    const press = (key: string) => page.keyboard.press(key);
    await expect(heading).toBeFocused();
    await press(tabKey(page));
    await press("Enter");
    await expect(heading).toHaveText("What should we call you?");
    await expect(page.getByLabel("Your name")).toBeFocused();
    await press(tabKey(page));
    await press("Enter");
    await expect(heading).toHaveText("Where do you want to use Workngn?");
    await expect(heading).toBeFocused();
    await press(tabKey(page));
    await press(tabKey(page));
    await press("Enter");
    await expect(heading).toHaveText("Where is your workspace?");
    await expect(page.getByLabel("Address or invite link")).toBeFocused();
    await page.keyboard.type("https://chat.example.com");
    await press("Enter");
    await expect(heading).toHaveText("Looking for your workspace…");
    await expect(heading).toBeFocused();
    await expect(page.locator(".address:visible")).toHaveText(
      "https://chat.example.com",
    );
  });
}

test("Backups explains the move before saving", async ({ page }) => {
  await page.route("**/*", (route) => {
    const file = new URL(route.request().url()).pathname.slice(1);
    if (["index.html", "own.js", "own.css"].includes(file))
      return route.fulfill({ path: `../desktop/pages/${file}` });
    if (["fonts.css", "base.css", "tokens.css", "parts.css"].includes(file))
      return route.fulfill({ path: `src/design/${file}` });
    return route.abort();
  });
  await page.addInitScript(() => {
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        async invoke() {
          const backups = { runs: true, list: [], kept: 3 };
          return { page: "backups", backups };
        },
      },
    });
  });
  await page.goto("https://desktop.example.com/index.html");
  const backups = page.locator("#backups");
  await expect(backups.getByRole("heading", { level: 1 })).toBeFocused();
  for (const width of [360, 960]) {
    await page.setViewportSize({ width, height: 620 });
    for (const words of [
      "Add your email address and password first",
      "drafts aren't in the backup",
      "enter those keys again",
      "Connect your computer again there",
      "Waiting and paused runs are stopped there",
    ])
      await expect(backups.getByText(words)).toBeVisible();
    const fits = await backups.evaluate((e) => e.scrollWidth <= e.clientWidth);
    expect(fits).toBe(true);
  }
  await page.keyboard.press(tabKey(page));
  const save = page.getByRole("button", { name: "Save a backup" });
  await expect(save).toBeFocused();
});
