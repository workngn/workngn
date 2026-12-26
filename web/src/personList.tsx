import { type ReactNode, useEffect, useRef, useState } from "react";
import { Button, Field, forSearch } from "./design";
import type { Person } from "./members";

export function matchingPeople<T extends { name: string }>(
  people: T[],
  typed: string,
) {
  const part = forSearch(typed.trim());
  return people.filter((person) => forSearch(person.name).includes(part));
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

export function FindPerson({
  typed,
  onType,
  count,
  clear,
  children,
}: {
  typed: string;
  onType: (value: string) => void;
  count: number;
  /** Only while something is chosen. */
  clear: (() => void) | undefined;
  children?: ReactNode;
}) {
  const field = useRef<HTMLInputElement>(null);
  const result =
    count === 0
      ? "Nobody matches these filters."
      : count === 1
        ? "1 person"
        : `${count} people`;
  const [spoken, setSpoken] = useState(result);
  useEffect(() => {
    const timer = window.setTimeout(() => setSpoken(result), 400);
    return () => window.clearTimeout(timer);
  }, [result]);
  return (
    <>
      <div className="person-filters">
        <Field
          label="Find a person"
          ref={field}
          autoComplete="off"
          value={typed}
          onChange={(event) => onType(event.target.value)}
        />
        {children}
        {clear && (
          <Button
            onClick={() => {
              clear();
              field.current?.focus();
            }}
          >
            Clear filters
          </Button>
        )}
      </div>
      <p className="quiet">
        <span aria-hidden="true">{result}</span>
        <span className="for-readers" role="status">
          {spoken}
        </span>
      </p>
    </>
  );
}
