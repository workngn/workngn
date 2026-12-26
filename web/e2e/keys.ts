import { type Page, test } from "@playwright/test";

export const browserOf = (page: Page) =>
  page.context().browser()?.browserType().name();

/**
 * The key that moves to the next link or button. On a Mac, WebKit skips those with Tab alone
 * unless the person changed their settings, so people press Option too.
 */
export const tabKey = (page: Page) =>
  browserOf(page) === "webkit" && process.platform === "darwin"
    ? "Alt+Tab"
    : "Tab";

/** Leaves out the test that calls it in one browser, and says why. */
export function leaveOut(browser: "firefox" | "webkit", why: string) {
  test.skip(test.info().project.use.browserName === browser, why);
}
