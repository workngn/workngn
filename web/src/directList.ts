import { forSearch } from "./design";
import type { Conversation } from "./direct";
import type { Somebody } from "./people";
import { sentWhen } from "./sentWhen";

export function directMatches(
  list: Conversation[],
  members: Somebody[],
  search: string,
) {
  const typed = search.trim();
  if (!typed) return { conversations: list, people: [] };
  const words = forSearch(typed).split(/\s+/);
  function fits(name: string) {
    const plain = forSearch(name);
    return words.every((word) => plain.includes(word));
  }
  const pairs = new Set(
    list.flatMap(({ people }) =>
      people.length === 1 ? people.map((person) => person.id) : [],
    ),
  );
  return {
    conversations: list.filter(({ people }) =>
      fits(people.map((person) => person.name).join(" ")),
    ),
    people: members.filter(
      (person) => !pairs.has(person.id) && fits(person.name),
    ),
  };
}

/** Keep the positions, but take names, dates and closed flags from the latest answer. */
export function rowOrder<T extends { id: string }>(
  rows: T[],
  previous: string[],
) {
  const remaining = new Map(rows.map((row) => [row.id, row]));
  const ordered: T[] = [];
  for (const id of previous) {
    const row = remaining.get(id);
    if (row) ordered.push(row);
    remaining.delete(id);
  }
  return [...ordered, ...remaining.values()];
}

const weekday = new Intl.DateTimeFormat(undefined, { weekday: "long" });
const day = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "short",
});
const year = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });

// Count local calendar days even when the clocks change.
const calendar = (date: Date) =>
  Date.UTC(date.getFullYear(), date.getMonth(), date.getDate());

export function conversationDay(at: Date, now: Date) {
  const days = (calendar(now) - calendar(at)) / 86400000;
  if (days === 0) return sentWhen(at, now);
  if (days === 1) return "Yesterday";
  if (days > 1 && days < 7) return weekday.format(at);
  return (at.getFullYear() === now.getFullYear() ? day : year).format(at);
}
