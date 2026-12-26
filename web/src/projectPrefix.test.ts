import { expect, test } from "vitest";
import { projectPrefix } from "./projectPrefix";

test.each([
  ["Online shop", "OS"],
  ["Checkout", "CHE"],
  ["École privée", "EP"],
  ["Café", "CAF"],
  ["24 hour shop", "HS"],
  ["R2D2", "RD"],
  ["Go", "GO"],
  ["One two three four five six seven", "OTTFFS"],
  ["A", ""],
  ["123", ""],
  ["日本語", ""],
  ["магазин", ""],
])("suggests a ticket prefix for %s", (name, expected) => {
  expect(projectPrefix(name, [])).toBe(expected);
});

test("leaves a prefix in use blank", () => {
  expect(projectPrefix("Online shop", [{ prefix: "OS" }])).toBe("");
});
