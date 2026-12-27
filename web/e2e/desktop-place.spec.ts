import { expect, test } from "@playwright/test";
import { tabKey } from "./keys";

for (const width of [360, 960]) {
  test(`a project refresh keeps the scroll and Tab order at ${width}px @webkit`, async ({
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
    const list = Array.from({ length: 60 }, (_, i) => ({
      project: "Example",
      prefix: `P${i}`,
      allowed: true,
      folder: ["work", `P${i}`],
    }));
    const folders = { state: "list", list, text: "Ready" };
    await page.addInitScript((folders) => {
      Object.assign(window, {
        __TAURI_INTERNALS__: {
          async invoke(request: string, data: { prefix: string }) {
            if (request === "own_view") return { page: "folders", folders };
            document.title = `${request} ${data.prefix}`;
          },
        },
      });
    }, folders);
    await page.goto("https://desktop.example.com/index.html");
    await expect(page.locator("#folders h1")).toBeFocused();
    const rules = page.getByRole("button", { name: "Rules for Example (P45)" });
    await rules.evaluate((button) =>
      button.scrollIntoView({ block: "center" }),
    );
    await rules.focus();
    const top = await page.evaluate(() => scrollY);
    expect(top).toBeGreaterThan(0);
    const refresh = (rows: typeof list) =>
      page.evaluate(
        (folders) => {
          const app = window as unknown as { show(view: object): void };
          const observer = new MutationObserver(() => {});
          const status = document.getElementById("f-text");
          if (!status) throw Error("Missing folder status");
          observer.observe(status, {
            childList: true,
            subtree: true,
            characterData: true,
          });
          app.show({ page: "folders", folders });
          const changes = observer.takeRecords().length;
          observer.disconnect();
          return changes;
        },
        { ...folders, list: rows },
      );
    expect(await refresh(list)).toBe(0);
    expect(
      await refresh([
        { project: "New", prefix: "NEW", allowed: false, folder: [] },
        ...list,
      ]),
    ).toBe(0);
    await expect(rules).toBeFocused();
    expect(await page.evaluate(() => scrollY)).toBe(top);
    await page.keyboard.press(tabKey(page));
    await expect(
      page.getByRole("button", { name: "Remove folder for Example (P45)" }),
    ).toBeFocused();

    await rules.hover();
    const title = await page.title();
    await page.mouse.down();
    await refresh(list);
    await page.mouse.up();
    expect([title, "own_rules P45"]).toContain(await page.title());

    // Another project comes just before the click, so another row is under the pointer now.
    await page.waitForTimeout(700);
    await rules.hover();
    await page.evaluate(() => {
      document.title = "nothing pressed";
    });
    await refresh([
      { project: "Newer", prefix: "NEWER", allowed: true, folder: ["work"] },
      ...list,
    ]);
    await page.mouse.down();
    await page.mouse.up();
    expect(await page.title()).toBe("nothing pressed");
    await page.waitForTimeout(700);
    await rules.click();
    expect(await page.title()).toBe("own_rules P45");
  });
}
