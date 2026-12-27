import { expect, test } from "vitest";
import { ticketPrompt, withDescription } from "./TicketHandoff";

test("only the ticket number and visible title go into the first preview", () => {
  const ticket = {
    title: 'Review "$(echo hello)" \u202e café',
    description: "For the team only",
    threadId: "private",
  };
  expect(ticketPrompt("PAY-3", ticket.title)).toBe(
    'Review this ticket in the current project. Suggest a plan before making changes.\n\nPAY-3 Review "$(echo hello)" [U+202E] café',
  );
});

test("adding the saved description keeps edits and reveals hidden characters", () => {
  expect(withDescription("Edited", "Read\n\u001b[31mthen stop")).toBe(
    "Edited\n\nRead\n[U+001B][31mthen stop",
  );
});
