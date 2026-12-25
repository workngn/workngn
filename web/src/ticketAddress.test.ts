import { expect, test } from "vitest";
import { ticketNumber, ticketPath } from "./ticketWords";

test("a ticket path starts inside the workspace", () => {
  expect(ticketPath("project", "ticket")).toBe("p/project/t/ticket");
});

test("a ticket number includes its project's prefix", () => {
  expect(ticketNumber("APP", 12)).toBe("APP-12");
});
