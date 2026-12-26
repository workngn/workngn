import { expect, test } from "@playwright/test";
import { tabKey } from "./keys";

for (const width of [360, 960]) {
  test(`desktop limits keep a refused entry at ${width}px @webkit`, async ({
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
      const view = {
        page: "folders",
        folders: { state: "list", list: [], text: "" },
      };
      const limits = {
        most: { minutes: "240", cost: "50", day: "200" },
        typed: { minutes: "60", cost: "10", day: "50" },
        risks: [],
        news: "",
        problem: "",
      };
      Object.assign(window, {
        __TAURI_INTERNALS__: {
          async invoke(request: string, data: { limits: typeof limits.typed }) {
            if (request === "own_view") return view;
            if (request === "own_limits")
              app.show({
                page: "folders",
                folders: { state: "limits", number: 1, limits },
              });
            if (request === "own_save_limits") {
              if (!data.limits) return app.show(view);
              app.show({
                page: "folders",
                folders: {
                  state: "limits",
                  number: 3,
                  limits: {
                    ...limits,
                    typed: data.limits,
                    problem:
                      "The minutes for a run must be a whole number from 1 to 240.",
                  },
                },
              });
            }
          },
        },
      });
    });
    await page.goto("https://desktop.example.com/index.html");
    const open = page.getByRole("button", { name: "Limits…" });
    await open.press("Enter");
    await expect(page.locator("#limits h1")).toBeFocused();
    await page.keyboard.press(tabKey(page));
    const minutes = page.getByLabel("How many minutes may one run work?");
    await expect(minutes).toBeFocused();
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.type("600");
    await expect(page.locator("#l-save")).not.toHaveAttribute(
      "aria-disabled",
      "true",
    );
    await page.keyboard.press("Enter");
    await expect(minutes).toHaveValue("600");
    await expect(minutes).toBeFocused();
    await expect(minutes).toHaveAttribute("aria-invalid", "true");
    await expect(minutes).toHaveAccessibleDescription(
      "Now 60. At least 1. At most 240. The minutes for a run must be a whole number from 1 to 240.",
    );
    await page.getByRole("button", { name: "Back" }).press("Enter");
    await expect(open).toBeVisible();
  });
}
