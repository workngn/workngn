import shared from "../playwright.config";

// Takes the picture of the app for the README of the project, with the tools of the browser tests.
// Run it with: scripts/e2e.sh --config pictures/config.ts
export default {
  ...shared,
  testDir: ".",
  testMatch: "readme.ts",
  outputDir: "../test-results",
  use: { ...shared.use, deviceScaleFactor: 2 }, // sharp on every screen
  webServer: [shared.webServer ?? []]
    .flat()
    .map((page) => ({ ...page, cwd: ".." })), // the page's own folder
};
