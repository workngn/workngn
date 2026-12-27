import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test } from "vitest";
import { DirectLinks } from "./DirectLinks";
import type { InboxItem } from "./inbox";
import { whereIs } from "./inboxWords";
import type { Person } from "./members";
import { createOutbox } from "./outbox";
import { findPlaces, placesOf } from "./quickSwitch";
import { searchWhere } from "./SearchPage";
import { personNotes } from "./whoToName";

const ana = {
  id: "1",
  name: "Ana",
  joinedAt: "2020-01-02T12:00:00Z",
  role: "member",
} as Person;
const other = { ...ana, id: "2", joinedAt: "2021-03-04T12:00:00Z" };
const people = [ana, other];
const noteFor = personNotes(people);
const conversations = people.map(({ id, name }) => ({
  id,
  people: [{ id, name }],
  closed: false,
}));
const base = "/w/1";
const label = (person: Person) =>
  `Ana (joined ${new Intl.DateTimeFormat(undefined, { dateStyle: "long" }).format(new Date(person.joinedAt))})`;

test("the side menu shows both joining dates", () => {
  const outbox = createOutbox(
    async () => ({ ok: false, message: "" }),
    () => true,
  );
  const html = draw(
    make(
      MemoryRouter,
      null,
      make(DirectLinks, {
        base,
        conversations,
        noteFor,
        places: [],
        outbox,
      }),
    ),
  );
  for (const person of people) expect(html).toContain(label(person));
});

test("Jump to names both conversations and the people in a group", () => {
  const places = placesOf({
    base,
    accountId: "bo",
    channels: [],
    projects: [],
    workspaces: [],
    people,
    conversations: [...conversations, { id: "group", people, closed: false }],
  });
  expect(findPlaces(places, "ana", []).map(({ name }) => name)).toEqual([
    label(ana),
    label(other),
    people.map(label).join(", "),
  ]);
});

test("search names the conversation in each message result", () => {
  for (const person of people)
    expect(searchWhere(person.id, [], conversations, noteFor)).toBe(
      `your conversation with ${label(person)}`,
    );
});

test("the inbox names a one-to-one conversation only for a shared name", () => {
  for (const person of people) {
    const row = { kind: "direct", channelId: person.id } as InboxItem;
    expect(whereIs(row, [], conversations, noteFor)).toBe(
      `your conversation with ${label(person)}`,
    );
    expect(
      whereIs(row, [], conversations, personNotes([person])),
    ).toBeUndefined();
  }
});

test("Jump to still ranks exact names first and ignores the date when matching", () => {
  const places = placesOf({
    base,
    accountId: "bo",
    channels: [],
    projects: [],
    workspaces: [],
    people,
    conversations: conversations.slice(0, 1),
  });
  expect(findPlaces(places, "ana", ["c/1"])[0]?.key).toBe("c/1");
  expect(findPlaces(places, "2020", [])).toEqual([]);
});
