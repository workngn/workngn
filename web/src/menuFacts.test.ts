import { expect, test } from "vitest";
import { placesWithNews } from "./menuFacts";

const quiet = { unread: false, counted: false };
const inbox = { unread: false, counted: true };
const unread = { unread: true, counted: false };

test("the inbox is one place when no line is marked as unread", () => {
  // A mention in a muted channel shows only in the inbox: the channel's line stays quiet.
  expect(placesWithNews([inbox, quiet])).toBe(1);
  expect(placesWithNews([quiet, quiet])).toBe(0);
});

test("one new direct message is one place, not two", () => {
  // The inbox shows it too, but it is the same news as in the conversation's line.
  expect(placesWithNews([inbox, unread, quiet])).toBe(1);
  expect(placesWithNews([inbox, unread, unread])).toBe(2);
});
