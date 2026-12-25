import type { Route } from "@playwright/test";

/**
 * Answers in place of the server that something went wrong. Unlike a lost connection, that isn't
 * tried again by itself, so a test can press "Try again".
 */
export const refuse = (route: Route) =>
  route.fulfill({
    status: 500,
    json: { code: "internal", message: "Something went wrong here." },
  });
