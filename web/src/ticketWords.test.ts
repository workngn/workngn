import { expect, test } from "vitest";
import { assigneeWords, titleOf, whoReads } from "./ticketWords";

test("a title shows signs that nobody could see", () => {
  expect(titleOf({ title: "Pay\u200b\u{e0041}" })).toBe("Pay[U+200B][U+E0041]");
});

test("a ticket's thread says truly who can read it", () => {
  expect(whoReads({ name: "shop", private: false })).toBe(
    "Talk about this ticket here. Everyone who can see #shop can read it.",
  );
  expect(whoReads({ name: "plans", private: true })).toBe(
    "Talk about this ticket here. Only the people in #plans can read it.",
  );
});

test("an open ticket says that nobody works on it any more", () => {
  const words = (kind: "person" | "agent", status: "todo" | "done") =>
    assigneeWords({
      assignee: { kind, id: "1", name: "Bo", left: true },
      status,
    });
  expect(words("person", "todo")).toBe("Bo (left)");
  expect(words("agent", "todo")).toBe("Bo (archived)");
  expect(words("agent", "done")).toBe("Bo");
});
