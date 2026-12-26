import { expect } from "@playwright/test";
import { test } from "./journey";
import { serverPort } from "./worker";

// Use the built page with the server's security policy.
test.use({ baseURL: `http://127.0.0.1:${serverPort}` });

test.describe("without JavaScript", () => {
  test.use({ javaScriptEnabled: false });

  test("only explains how to turn JavaScript on @webkit", async ({ page }) => {
    await page.goto("/");
    const help = page.locator("#before-start");
    await expect(help).toHaveCSS("visibility", "hidden");
    await expect(page.getByText(/JavaScript is off/)).toBeVisible({
      timeout: 15_000,
    });
    await expect(page.getByText(/update your browser/)).toBeHidden();
  });
});

test("a missing program leaves readable help on a dark phone @webkit", async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 568 });
  await page.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  await page.route("**/*.js", (route) => route.abort());
  await page.goto("/");
  const help = page.locator("#before-start");
  await expect(help).toHaveCSS("visibility", "hidden");
  await page.evaluate(() => {
    document.documentElement.style.fontSize = "200%";
  });
  const heading = page.getByRole("heading", {
    name: "Workngn hasn't started yet",
  });
  await expect(heading).toBeVisible({ timeout: 15_000 });
  await expect(help.getByText(/Check your connection/)).toBeVisible();
  await expect(help.getByText(/update your browser/)).toBeVisible();
  const width = await page.evaluate(() => document.body.scrollWidth);
  expect(width).toBeLessThanOrEqual(320);
});

test("a slow start replaces the hidden help @webkit", async ({ page }) => {
  let resume!: () => void;
  const waiting = new Promise<void>((resolve) => {
    resume = resolve;
  });
  await page.route("**/*.js", async (route) => {
    await waiting;
    await route.continue();
  });
  const help = page.locator("#before-start");
  try {
    await page.goto("/", { waitUntil: "commit" });
    await expect(help).toHaveCSS("visibility", "hidden");
    await expect(help).toHaveCSS("animation-delay", "8s");
  } finally {
    resume();
  }
  await expect(
    page.getByRole("heading", { name: "Create an account" }),
  ).toBeVisible();
  await expect(help).toHaveCount(0);
});
