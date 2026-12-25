import type { Locator } from "@playwright/test";

/** The button for a finger that opens the buttons of a message. */
export const moreOf = (row: Locator) =>
  row.getByRole("button", { name: /^More for / });

/** Opens the buttons of a message on a phone. */
export async function openMore(row: Locator) {
  await moreOf(row).tap();
}
