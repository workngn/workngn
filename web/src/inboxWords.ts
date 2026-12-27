import type { Channel } from "./channels";
import { type Conversation, namesOf, type PersonNote } from "./direct";
import type { InboxItem } from "./inbox";
import { nameInList } from "./people";

/** Says what someone did. Kinds that this page doesn't know bring their own line. */
export function whatHappened({ kind, message, text }: InboxItem): string {
  // The text of a reply is only the name of its ticket.
  if (!message)
    return (
      (kind !== "reply" && text) || "This message can't be shown any more."
    );
  if (kind === "mention") return "mentioned you";
  if (kind === "reply")
    return text ? `replied in ${nameInList(text)}` : "replied in a thread";
  return kind === "direct" ? "wrote to you" : (text ?? "wrote");
}

/** How many messages a row stands for, and how many of them mention the person. */
export function howMany({ kind, group }: InboxItem): string {
  if (!group) return "";
  const { count, mentions } = group;
  const messages = `${count} messages`;
  if (kind === "direct" || mentions === 0) return messages;
  if (mentions === count) return `${messages} that mention you`;
  return `${messages}, ${mentions} mention${mentions === 1 ? "s" : ""} you`;
}

/** The name of the place. Who writes to one person alone needs none. */
export function whereIs(
  { kind, channelId, text }: InboxItem,
  channels: Channel[],
  conversations: Conversation[],
  noteFor?: PersonNote,
): string | undefined {
  if (kind === "reply" && text) return undefined;
  const channel = channels.find(({ id }) => id === channelId);
  if (channel) return `#${nameInList(channel.name)}`;
  const direct = conversations.find(({ id }) => id === channelId);
  if (direct && direct.people.length > 1)
    return `your group with ${namesOf(direct, noteFor)}`;
  if (direct?.people[0] && noteFor?.(direct.people[0]))
    return `your conversation with ${namesOf(direct, noteFor)}`;
  return kind === "direct" ? undefined : "a direct message";
}
