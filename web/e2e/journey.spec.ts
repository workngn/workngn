import { test } from "./journey";

test("a route still running when a second tab closes ends cleanly", {
  tag: "@webkit",
}, async ({ open }) => {
  const ana = await open("Ana");
  const tab = await ana.page.context().newPage();
  await tab.route("**/api/v1/health", async (route) => {
    const response = await route.fetch();
    const closed = tab.waitForEvent("close");
    await route.fulfill({ response });
    // Reproduce a late failure without racing the server.
    await closed;
    throw new Error("Request context disposed");
  });
  await tab.goto("/api/v1/health");
});
