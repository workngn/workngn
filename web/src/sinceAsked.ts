import type { News } from "./live";

/** The messages that changed after somebody asked. */
export type Since = {
  deleted: string[];
  sent: string[];
  edited: string[];
  missed?: boolean; // the page was offline for too long to hear of every change
};
export const nothingYet = (): Since => ({ deleted: [], sent: [], edited: [] });

/** What the page knew when somebody asked. */
type Known = {
  inChannel?: boolean; // asked about the channel itself, and not a thread
  edits: Map<string, string | undefined>; // when each message was last edited, as far as we know
};

/** What happened to a message of a thread, or to one that the channel shows. A reaction isn't a change, because nobody sends it. */
export function changeFrom(
  news: Extract<News, { channelId: string }>,
  placeId: string,
  { edits, inChannel }: Known,
): ["deleted" | "sent" | "edited", string] | undefined {
  if (news.kind === "deleted") return ["deleted", news.messageId];
  const { id, editedAt, notice, threadId, alsoInChannel } = news.message;
  const isHere = inChannel
    ? !threadId || alsoInChannel
    : id === placeId || threadId === placeId;
  if (notice || !isHere) return undefined;
  if (news.kind === "sent") return ["sent", id];
  if (!editedAt || edits.get(id) === editedAt) return undefined;
  edits.set(id, editedAt);
  return ["edited", id];
}
