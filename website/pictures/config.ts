import shared from "../../web/playwright.config";

// Takes the pictures of the product with the tools of its browser tests. Run it with: pnpm pictures
export default {
  ...shared,
  testDir: ".",
  testMatch: ["take.ts", "readme.ts"],
  outputDir: "../../web/test-results",
  use: { ...shared.use, deviceScaleFactor: 2 }, // sharp on every screen
  // The pages of the product, one for each worker.
  webServer: [shared.webServer ?? []]
    .flat()
    .map((page) => ({ ...page, cwd: "../../web" })),
};
