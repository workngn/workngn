import { type ComponentProps, createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter, Route, Routes } from "react-router";
import { expect, test, vi } from "vitest";
import { ChannelPage } from "./ChannelPages";
import { createOutbox } from "./outbox";
import { TicketTexts } from "./TicketFields";
import { createTicketEdits } from "./ticketEdits";
import type { Ticket } from "./tickets";

vi.mock("./ChannelMessages", () => ({
  ChannelMessages: ({ children }: ComponentProps<"div">) => children,
}));
vi.mock("./ThreadSummary", () => ({ useNewSummary: () => null }));

function channelPage(archived: boolean) {
  const outbox = createOutbox(vi.fn(), () => true);
  outbox.keepDraft(
    { channelId: "a" },
    { text: "First line\nSecond line", alsoInChannel: false },
  );
  outbox.keepDraft(
    { channelId: "a", threadId: "t" },
    { text: "Other reply", alsoInChannel: false },
  );
  const props = {
    base: "/w",
    channels: archived
      ? [{ id: "a", name: "plans", archived, joined: true }]
      : [],
    outbox,
    help: {},
    newHelp: {},
    ticketHelp: {},
  } as ComponentProps<typeof ChannelPage>;
  return draw(
    make(
      MemoryRouter,
      { initialEntries: ["/w/c/a"] },
      make(
        Routes,
        null,
        make(Route, {
          path: "/w/c/:channelId",
          element: make(ChannelPage, props),
        }),
      ),
    ),
  );
}

test("an archived channel shows only the unfinished channel message for copying", () => {
  const html = channelPage(true);
  expect(html).toMatch(
    /<textarea[^>]*readOnly[^>]*>First line\nSecond line<\/textarea>/i,
  );
  expect(html).not.toContain("Other reply");
  expect(html).toContain("Restore channel");
});

test("a missing channel opened by address reveals nothing about a draft", () => {
  const html = channelPage(false);
  expect(html).toContain("This channel doesn&#x27;t exist");
  expect(html).not.toMatch(/First line|Other reply|textarea/);
});

test("an archived home channel leaves the saved ticket and the writer's edits to copy", () => {
  const ticket = {
    id: "t",
    title: "Receipt",
    description: "Saved text",
  } as Ticket;
  const edits = createTicketEdits(vi.fn());
  edits.type(ticket, "title", "New title");
  edits.type(ticket, "description", "My changes");
  const props = {
    ticket,
    edits,
    readOnly: true,
    onSaved: vi.fn(),
    onRefused: vi.fn(),
    children: null,
    middle: null,
  };
  const html = draw(make(TicketTexts, props));
  expect(html).toContain("Saved text");
  expect(html).toContain("archived");
  expect(html).toMatch(/<input[^>]*readOnly[^>]*value="New title"/i);
  expect(html).toMatch(/<textarea[^>]*readOnly[^>]*>My changes<\/textarea>/i);
  expect(html).not.toContain("Save changes");
});
