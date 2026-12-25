import type { Channel } from "./channels";
import { type Conversation, namesOf } from "./direct";
import type { InboxItem } from "./inbox";

/** Says what someone did. Kinds that this page doesn't know bring their own line. */
export function whatHappened({ kind, message, text }: InboxItem): string {
  if (!message) return text ?? "This message can't be shown any more.";
  if (kind === "mention") return "mentioned you";
  if (kind === "reply") return "replied in a thread";
  return kind === "direct" ? "wrote to you" : (text ?? "wrote");
}

/** The name of the place. Who writes to one person alone needs none. */
export function whereIs(
  { kind, channelId }: InboxItem,
  channels: Channel[],
  conversations: Conversation[],
): string | undefined {
  const channel = channels.find(({ id }) => id === channelId);
  if (channel) return `#${channel.name}`;
  const direct = conversations.find(({ id }) => id === channelId);
  if (direct && direct.people.length > 1)
    return `your group with ${namesOf(direct)}`;
  return kind === "direct" ? undefined : "a direct message";
}
