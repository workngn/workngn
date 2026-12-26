import { expect, test } from "vitest";
import type { Person } from "./members";
import { matchingPeople, orderedMembers } from "./personList";

const people: Person[] = [
  { id: "me", name: "Zoë", role: "owner", joinedAt: "2026-01-01T00:00:00Z" },
  { id: "b", name: "Béa", role: "member", joinedAt: "2026-03-01T00:00:00Z" },
  { id: "a", name: "Andréa", role: "owner", joinedAt: "2026-02-01T00:00:00Z" },
];

test("part of a name works with the owner filter, ignoring case and accents", () => {
  expect(matchingPeople(people, " EA ")).toEqual(people.slice(1));
  expect(orderedMembers(people, "me", "éA", true, "name")).toEqual([people[2]]);
  expect(matchingPeople(people, "nobody")).toEqual([]);
});

test("the viewer stays first in either order without changing the source list", () => {
  expect(
    orderedMembers(people, "me", "", false, "name").map((p) => p.id),
  ).toEqual(["me", "a", "b"]);
  expect(
    orderedMembers(people, "me", "", false, "latest").map((p) => p.id),
  ).toEqual(["me", "b", "a"]);
  expect(people.map((p) => p.id)).toEqual(["me", "b", "a"]);
});
