import { holdsWords } from "./design";
import type { Person } from "./members";

export const personWords = ["person", "people"] as const;

export function matchingPeople<T extends { name: string }>(
  people: T[],
  typed: string,
) {
  return people.filter((person) => holdsWords(person.name, typed.trim()));
}

export type Order = "name" | "latest";
export function orderedMembers(
  people: Person[],
  me: string,
  typed: string,
  owners: boolean,
  order: Order,
) {
  return matchingPeople(people, typed)
    .filter((p) => !owners || p.role === "owner")
    .sort((a, b) => {
      if (a.id === me) return -1;
      if (b.id === me) return 1;
      if (order === "latest") {
        const difference = Date.parse(b.joinedAt) - Date.parse(a.joinedAt);
        if (difference) return difference;
      }
      return a.name.localeCompare(b.name, undefined, { sensitivity: "base" });
    });
}
