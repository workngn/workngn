import type { components } from "./api/schema.gen";
import { changeMessage, type History, type Message } from "./messages";
import { nameInList } from "./people";

export type Reaction = components["schemas"]["Reaction"];

/** What people need most. Any other emoji comes from the computer's own emoji keyboard. */
export const commonEmoji = ["👍", "❤️", "😂", "🎉", "👀", "✅"];

// Some keyboards leave out the invisible character that asks for the colored version of a sign.
const plain = (emoji: string) => emoji.replaceAll("\ufe0f", "");
const has = ({ people }: Reaction, me: string) =>
  people.some(({ id }) => id === me);

/** Shows that the person just reacted, or took it back. Doing it twice changes nothing more. */
export function withReaction(
  message: Message,
  emoji: string,
  me: string,
  wanted: boolean,
): Message {
  if (message.deleted) return message;
  const { reactions: old = [], ...rest } = message;
  const same = (one: Reaction) => plain(one.emoji) === plain(emoji);
  const mine = { id: me, name: "You" }; // the live connection brings the real name
  const known =
    wanted && !old.some(same) ? [...old, { emoji, people: [] }] : old;
  const reactions = known
    .map((one) => {
      if (!same(one) || has(one, me) === wanted) return one;
      const others = one.people.filter(({ id }) => id !== me);
      return { ...one, people: wanted ? [...others, mine] : others };
    })
    .filter(({ people }) => people.length > 0);
  return reactions.length > 0 ? { ...rest, reactions } : rest;
}

/**
 * Shows choices that are still on their way. An emoji that the person typed may be refused, so
 * a new one only shows if it is one of the common ones.
 */
export function withWishes(
  message: Message,
  wishes: [emoji: string, wanted: boolean][],
  me: string,
): Message {
  const known = [
    ...commonEmoji,
    ...(message.reactions ?? []).map(({ emoji }) => emoji),
  ];
  return wishes
    .filter(([emoji]) => known.includes(emoji))
    .reduce(
      (all, [emoji, wanted]) => withReaction(all, emoji, me, wanted),
      message,
    );
}

export function reactInHistory<H extends History>(
  old: H,
  id: string,
  emoji: string,
  me: string,
  wanted: boolean,
): H {
  const now = old.messages.find((message) => message.id === id);
  return now ? changeMessage(old, withReaction(now, emoji, me, wanted)) : old;
}

const list = new Intl.ListFormat("en-GB");

const longest = 20; // names

/** Such as "You, Bo and Sam", or "You, Bo and 181 others" after many more names. */
export function whoReacted(people: Reaction["people"], me: string): string {
  const others = people
    .filter(({ id }) => id !== me)
    .map(({ name }) => nameInList(name));
  const names = others.length < people.length ? ["You", ...others] : others;
  const left = names.length - longest;
  return list.format(
    left > 0
      ? [...names.slice(0, longest), left === 1 ? "1 other" : `${left} others`]
      : names,
  );
}
