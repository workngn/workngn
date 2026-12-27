import { expect, test } from "vitest";
import {
  boardTickets,
  cardContent,
  hiddenByFilter,
  inColumns,
  moveNotice,
  putTicket,
  statuses,
} from "./board";
import { noFilter } from "./ticketFilter";
import type { Ticket } from "./tickets";

function make(number: number): Ticket {
  return {
    id: String(number),
    number,
    title: `Task ${number}`,
    status: "todo",
    place: String(1000 + number),
    priority: "none",
    version: 1,
    projectId: "p",
    channelId: "c",
    threadId: "t",
    descriptionVersion: 1,
    creator: { id: "a", name: "Ana" },
    createdAt: "2026-12-24T10:00:00Z",
  };
}

const card = make(1);
const changed: Ticket = {
  ...card,
  status: "done",
  priority: "high",
  version: 2,
};
const filter = { ...noFilter, priority: "none" as const };

test("a held card stays in hand across a move and a filter change until released", () => {
  const held = { id: card.id, status: card.status, index: 0 };
  const rows = boardTickets([changed], filter, new Set(), held.id);
  expect(inColumns(rows, [], held).todo[0]?.priority).toBe("high");
  expect(boardTickets([changed], filter, new Set())).toEqual([]);
  expect(boardTickets([], filter, new Set(), held.id)).toEqual([]);
});

test("only a card still on the server but hidden by my filter needs an explanation", () => {
  expect(hiddenByFilter([card], [], [changed])).toEqual([changed]);
  expect(hiddenByFilter([card], [], [])).toEqual([]);
  expect(hiddenByFilter([card], [changed], [changed])).toEqual([]);
});

test("a later move replaces mine even in the same column, a later edit does not", () => {
  expect(moveNotice(card, changed)).toContain("Done");
  expect(moveNotice(card, { ...card, version: 2, place: "new" })).toContain(
    "Todo",
  );
  expect(
    moveNotice(card, { ...card, version: 2, title: "Edited" }),
  ).toBeUndefined();
  expect(moveNotice(changed, card)).toBeUndefined();
});

test("an agent that begins its ticket doesn't count as a later move", () => {
  const now = { ...card, version: 2, status: "in_progress" as const };
  const agent = { kind: "agent" as const, id: "c", name: "Claude" };
  expect(moveNotice(card, { ...now, assignee: agent })).toBeUndefined();
  expect(moveNotice(card, now)).toContain("In progress");
});

test("a refused move still says why when a different version arrived first", () => {
  expect(
    moveNotice({ message: "This ticket changed.", version: 1 }, changed),
  ).toBe("This ticket changed.");
  expect(moveNotice({ message: "", version: 1 }, changed)).toBeUndefined();
});

test("one title edit redraws one of 80 cards on each of six boards", () => {
  const before = Array.from({ length: 80 }, (_, i) => make(i));
  const after = structuredClone(before);
  after[23] = { ...make(23), title: "Edited", version: 2 };
  const counts = Array.from(
    { length: 6 },
    () =>
      after.filter(
        (ticket, i) => cardContent(ticket, []) !== cardContent(make(i), []),
      ).length,
  );
  console.info("Cards needing redraw per board", counts);
  expect(counts).toEqual([1, 1, 1, 1, 1, 1]);
  expect(cardContent(card, [])).not.toBe(
    cardContent({ ...card, blocked: true }, []),
  );
});

test("six boards converge after 200 changes with late replies and a reconnect", () => {
  const server = Array.from({ length: 80 }, (_, i) => make(i));
  const pages = Array.from({ length: 6 }, () => server.slice());
  const replies: Ticket[] = [];
  for (let i = 0; i < 200; i++) {
    const index = (i * 37) % 80;
    const old = server[index];
    if (!old) throw new Error("Missing ticket");
    const next: Ticket = {
      ...old,
      version: old.version + 1,
      ...(i % 3 === 0
        ? { title: `Edit ${i}` }
        : {
            status:
              statuses[(i + Math.floor(i / 6)) % statuses.length] ?? "todo",
            place: String(999 - i),
          }),
    };
    server[index] = next;
    replies.push(next);
    const author = i % 6;
    const mine = pages[author];
    if (mine && !(author === 3 && i >= 60 && i < 120))
      pages[author] = putTicket(mine, next);
    for (const [reader, page] of pages.entries()) {
      if (reader === 3 && i >= 60 && i < 120) continue;
      pages[reader] =
        reader === 3 && i === 120 ? server.slice() : putTicket(page, next);
    }
  }
  for (const page of pages) {
    const final = inColumns(
      replies.reduceRight((rows, reply) => putTicket(rows, reply), page),
      [],
    );
    for (const status of statuses)
      expect(final[status]).toEqual(
        server
          .filter((t) => t.status === status)
          .sort((a, b) => a.place.localeCompare(b.place)),
      );
  }
});

test("news replaces a lost agent decision with the card’s current column", () => {
  const lost = { message: "No reply", version: 1, decision: true as const };
  expect(moveNotice(lost, card)).toBe("No reply");
  expect(moveNotice(lost, changed)).toBe("This ticket is now in Done.");
});
