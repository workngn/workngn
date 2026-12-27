import type { components } from "./api/schema.gen";
import { changeMessage, type History, type Message } from "./messages";
import { nameInList } from "./people";

export type Reaction = components["schemas"]["Reaction"] & {
  pending?: boolean;
};

/** What people need most. Any other emoji comes from the computer's own emoji keyboard. */
export const commonEmoji = ["👍", "❤️", "😂", "🎉", "👀", "✅"];

// Some keyboards leave out the invisible character that asks for the colored version of a sign.
export const plain = (emoji: string) => emoji.replaceAll("\ufe0f", "");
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
  if (!wishes.length || message.deleted) return message;
  const known = new Map(commonEmoji.map((emoji) => [plain(emoji), emoji]));
  for (const { emoji } of message.reactions ?? [])
    known.set(plain(emoji), emoji);
  let shown = message;
  let checking = false;
  const pending = new Set<string>();
  for (const [emoji, wanted] of wishes) {
    const match = known.get(plain(emoji));
    if (!match) {
      // Keep the previous choice visible while a typed replacement is checked.
      if (wanted) checking = true;
      continue;
    }
    if (checking && !wanted) continue;
    shown = withReaction(shown, match, me, wanted);
    if (wanted) pending.add(match);
  }
  if (!shown.reactions || !pending.size) return shown;
  const reactions = shown.reactions.map((one) =>
    pending.has(one.emoji) ? { ...one, pending: true } : one,
  );
  return { ...shown, reactions };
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

export const reactionPreview = 20; // names

/** Such as "You, Bo and Sam", or "You, Bo and 181 others" after many more names. */
export function whoReacted(
  people: Reaction["people"],
  me: string,
  show: "preview" | "all" = "preview",
): string {
  const names = people.some(({ id }) => id === me) ? ["You"] : [];
  for (const { id, name } of people) {
    if (show === "preview" && names.length === reactionPreview) break;
    if (id !== me) names.push(nameInList(name));
  }
  const left = people.length - names.length;
  if (left > 0) names.push(left === 1 ? "1 other" : `${left} others`);
  return list.format(names);
}
