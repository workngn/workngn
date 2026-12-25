import type { Page } from "@playwright/test";

/**
 * The key that moves to the next link or button. On a Mac, WebKit skips those with Tab alone
 * unless the person changed their settings, so people press Option too.
 */
export function tabKey(page: Page) {
  const browser = page.context().browser()?.browserType().name();
  return browser === "webkit" && process.platform === "darwin"
    ? "Alt+Tab"
    : "Tab";
}
