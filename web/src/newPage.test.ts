import { expect, test } from "vitest";
import { opensPage } from "./newPage";

test("a link to another page calls for its title, a filter or tab does not", () => {
  const from = "/w/1/inbox";
  const link = (to: string) => new URL(to, `https://example.com${from}`);
  expect(opensPage(link("/w/1/inbox/done"), from)).toBe(true);
  expect(opensPage(link("/w/1/notifications"), from)).toBe(true);
  expect(opensPage(link("/w/1/p/2"), "/w/1/projects")).toBe(true);
  expect(opensPage(link("?filter=mine"), from)).toBe(false);
  expect(opensPage(link("#tab"), from)).toBe(false);
  expect(opensPage(null, from)).toBe(false);
});
