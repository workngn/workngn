import { defineConfig } from "@playwright/test";

// scripts/e2e.sh sets these, and builds the page and the server first.
const { SERVER_PORT, PAGE_PORT, E2E_FILES, E2E_WORKERS } = process.env;
if (!PAGE_PORT || !E2E_FILES) throw new Error("Run the tests with: make e2e");
const workers = Number(E2E_WORKERS);

export default defineConfig({
  testDir: "e2e",
  workers, // tests that run at the same time. e2e/worker.ts gives each its own ports
  fullyParallel: true, // also tests of the same file
  retries: 0, // a test that only passes the second time has found something
  forbidOnly: !!process.env.CI,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  reporter: "list",
  use: {
    actionTimeout: 10_000,
    locale: "en-GB",
    // A recording of every step, in test-results/. It holds the page itself before and after each step, but no film
    // strip: taking those pictures cost a sixth of the processor time of all tests, also of those that pass.
    trace: { mode: "retain-on-failure", screenshots: false },
  },
  // scripts/e2e.sh chooses from these. The desktop app draws our pages with WebKit on macOS and Linux.
  projects: [
    { name: "chromium", use: { browserName: "chromium" } },
    // The first ones are a quick look, in half a minute. GitHub runs all with one of the two tags at night.
    {
      name: "webkit-first",
      use: { browserName: "webkit" },
      grep: /@webkit-first/,
    },
    { name: "webkit", use: { browserName: "webkit" }, grep: /@webkit/ },
    { name: "webkit-all", use: { browserName: "webkit" } },
    { name: "firefox", use: { browserName: "firefox" }, grep: /@webkit/ },
    { name: "firefox-all", use: { browserName: "firefox" } },
  ],
  // One page for each worker, because each passes its requests on to another server.
  webServer: Array.from({ length: workers }, (_, worker) => {
    const port = Number(PAGE_PORT) + worker;
    return {
      // "bypass-lock", because vite otherwise allows only one of these for a project.
      // Silent, because it would complain about the server that a test stops on purpose.
      command: `node_modules/.bin/vite preview --outDir ${E2E_FILES}/page --port ${port} --bypass-lock --logLevel silent`,
      env: { SERVER_PORT: String(Number(SERVER_PORT) + worker) },
      url: `http://127.0.0.1:${port}`,
      timeout: 20_000,
    };
  }),
});
