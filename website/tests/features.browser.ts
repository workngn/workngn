// Run with node tests/features.browser.ts.
import { chromium, expect } from "@playwright/test";
import { makeSite, readContent } from "../src/makeSite.ts";

const files = makeSite(readContent());
const browser = await chromium.launch();
try {
  const page = await browser.newPage();
  for (const width of [1280, 375]) {
    await page.setViewportSize({ width, height: 800 });
    const descriptions = [];
    for (const name of ["index.html", "features/index.html"]) {
      await page.setContent(String(files.get(name)));
      await page.addStyleTag({ content: String(files.get("style.css")) });
      const today = page.locator(".states .now");
      const rows = [];
      for (const feature of ["Search", "Quick switcher"]) {
        const row = today.locator("dl > div").filter({
          has: page.getByText(feature, { exact: true }),
        });
        const description = row.locator("dd");
        await expect(description).toBeVisible();
        rows.push(await description.innerText());
      }
      descriptions.push(rows);
    }
    expect(descriptions[0]).toEqual(descriptions[1]);
  }
} finally {
  await browser.close();
}
