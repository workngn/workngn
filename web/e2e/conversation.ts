import { expect } from "@playwright/test";
import type { Person } from "./person";

/** Everyone's numbered messages: "Ana 1", "Ana 2" and so on. */
export const numbered = (person: Person, first: number, last: number) =>
  Array.from(
    { length: last - first + 1 },
    (_, i) => `${person.name} ${first + i}`,
  );

/**
 * Checks that everyone's page has all of these messages, once each and in the same order,
 * and that the server saved the same.
 */
export async function expectSameConversation(
  people: [Person, Person],
  written: string[],
) {
  // Changes arrive in order. So whoever sees the other's last words has got everything before.
  const [one, two] = people;
  await one.say(`Bye from ${one.name}`);
  await two.sees(`Bye from ${one.name}`);
  await two.say(`Bye from ${two.name}`);
  await one.sees(`Bye from ${two.name}`);

  const ones = await readMessages(one);
  const twos = await readMessages(two);
  expect(problems(ones, written), `on ${one.name}'s page`).toEqual([]);
  expect(problems(twos, written), `on ${two.name}'s page`).toEqual([]);
  expect(twos, `${two.name} has the same order as ${one.name}`).toEqual(ones);

  await one.page.reload();
  await expect(one.heading("# general")).toBeVisible();
  await one.showAll();
  const saved = await readMessages(one);
  expect(saved, `${one.name} sees the same after reloading`).toEqual(ones);
}

const readMessages = (person: Person) =>
  person.page.getByText(/^(Ana|Bo) \d+$/).allTextContents();

/** Says what's wrong in words, because comparing two long lists by eye is hard. */
export function problems(seen: string[], written: string[]) {
  const times = new Map<string, number>();
  for (const text of seen) times.set(text, (times.get(text) ?? 0) + 1);
  return [
    ...written.filter((text) => !times.has(text)).map((t) => `missing: ${t}`),
    ...[...times]
      .filter(([, count]) => count > 1)
      .map(([text, count]) => `${count} times: ${text}`),
  ];
}
