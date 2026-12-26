import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { MessageRow } from "./MessageRow";
import { createOutbox } from "./outbox";
import { TicketTexts } from "./TicketFields";
import { createTicketEdits } from "./ticketEdits";
import type { Ticket } from "./tickets";

// Draw the open questions. Browser tests exercise the buttons and Escape.
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
    useState: (initial: unknown) =>
      react.useState(initial === false ? true : initial),
  };
});

test("discarding an unfinished ticket edit offers to keep it", () => {
  const ticket = { id: "t", title: "Pay" } as Ticket;
  const edits = createTicketEdits(vi.fn());
  edits.type(ticket, "title", "Pay today");
  const html = draw(
    make(TicketTexts, {
      ticket,
      edits,
      readOnly: false,
      onSaved: vi.fn(),
      onRefused: vi.fn(),
      middle: null,
      // biome-ignore lint/correctness/noChildrenProp: the types ask for it
      children: null,
    }),
  );
  expect(html).toContain("Pay today");
  expect(html).toContain("Discard your changes to this ticket?");
  expect(html).toContain(">Keep editing<");
});

test("cancelling an unfinished message edit offers to keep it", () => {
  const message = {
    id: "m",
    number: 1,
    author: { id: "1", name: "Ana" },
    text: "Hello",
    sentAt: "2027-01-02T09:12:00Z",
  };
  const outbox = createOutbox(vi.fn(), () => true);
  const place = { channelId: "7" };
  outbox.keepEdit({
    place,
    original: message,
    seen: message.text,
    text: "Hello again",
    names: [],
  });
  const html = draw(
    make(
      MemoryRouter,
      null,
      make(MessageRow, {
        message,
        edits: { outbox, place },
        mine: true,
        owner: false,
        readOnly: false,
        me: "1",
        channelId: "7",
        canReact: false,
        onReact: vi.fn(),
        onEdit: vi.fn(),
        onHold: vi.fn(),
        onEdited: vi.fn(),
        onDelete: vi.fn(),
        onDeleted: vi.fn(),
      }),
    ),
  );
  expect(html).toContain("Hello again");
  expect(html).toContain("Discard your changes to this message?");
  expect(html).toContain(">Keep editing<");
});
