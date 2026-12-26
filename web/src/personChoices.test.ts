import { createElement as make } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test } from "vitest";
import type { Person } from "./members";
import { recipients } from "./NewConversation";
import { TicketCard } from "./TicketText";
import { isSameTicket } from "./ticketCards";
import type { Ticket } from "./tickets";
import { personChoices } from "./whoToName";

const bo: Person = {
  id: "b",
  name: "Bo",
  role: "member",
  joinedAt: "2026-01-02T11:00:00Z",
};

test("a chosen recipient follows their ID and a departure blocks sending to the group", () => {
  const cy = { id: "c", name: "Cy" };
  const beau = { id: "b", name: "Beau" };
  expect(recipients([bo, cy], [beau, cy])).toEqual({
    chosen: [beau, cy],
    left: false,
  });
  expect(recipients([bo, cy], [cy])).toEqual({
    chosen: [{ id: "b", name: "Bo (left)" }, cy],
    left: true,
  });
});

test("people with the same name in a picker have distinct joining notes", () => {
  const choices = personChoices([
    bo,
    { ...bo, id: "d", joinedAt: "2026-01-02T12:00:00Z" },
    { ...bo, id: "c", name: "Cy" },
  ]);
  expect(choices[0]?.note).toContain("joined");
  expect(choices[1]?.note).not.toBe(choices[0]?.note);
  expect(choices[2]?.note).toBeUndefined();
});

test("an open ticket card shows a departure even without a ticket edit", () => {
  const assignee = { kind: "person" as const, id: "b", name: "Bo" };
  const ticket = {
    id: "t",
    version: 1,
    title: "Work",
    status: "todo",
    assignee,
  } as Ticket;
  const gone = { ...ticket, assignee: { ...assignee, left: true } };
  expect(isSameTicket(ticket, gone)).toBe(false);
  const card = make(TicketCard, {
    ticket: gone,
    number: "APP-1",
    href: "/ticket",
  });
  const html = renderToStaticMarkup(make(MemoryRouter, null, card));
  expect(html).toContain("Bo (left)");
});
