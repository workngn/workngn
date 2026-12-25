import {
  addNewest,
  applyNews,
  asDeleted,
  deleteMessage,
  editMessage,
  type Message,
  type MessageNews,
  type Thread,
  withText,
} from "./messages";

import { reactInHistory, withReaction } from "./reactions";

export type { Thread };

/** Makes a live change to a thread. */
export function applyThreadNews(old: Thread, news: MessageNews): Thread {
  const { first } = old;
  if (news.kind === "deleted") {
    return news.messageId === first.id
      ? { ...old, first: news.message ?? asDeleted(first) }
      : applyNews(old, news);
  }
  const { message } = news;
  if (message.id === first.id) return { ...old, first: message };
  if (message.threadId !== first.id) return old;
  return applyNews(old, news);
}

/**
 * Whether a reply may let a person follow the thread from now on. Only the server knows for
 * sure. It lets whoever replies follow, and the author of the first message from the first
 * reply on. But the author may have stopped, and then all the replies were deleted.
 */
export function mayStartFollowing(
  old: Thread,
  news: MessageNews,
  me: string,
): boolean {
  if (news.kind !== "sent" || old.following) return false;
  const { message } = news;
  if (message.threadId !== old.first.id) return false;
  if (old.messages.some(({ id }) => id === message.id)) return false;
  const isFirstReply = old.messages.length === 0 && !old.earlier;
  return (
    message.author.id === me || (isFirstReply && old.first.author.id === me)
  );
}

/** Adds a reply that the person just sent. They follow the thread from then on. */
export function addReply(old: Thread, reply: Message): Thread {
  return { ...addNewest(old, reply), following: true };
}

export function editInThread(old: Thread, edited: Message): Thread {
  return edited.id === old.first.id
    ? { ...old, first: withText(old.first, edited) }
    : editMessage(old, edited);
}

export function deleteInThread(old: Thread, id: string): Thread {
  return id === old.first.id
    ? { ...old, first: asDeleted(old.first) }
    : deleteMessage(old, id);
}

export function reactInThread(
  old: Thread,
  id: string,
  emoji: string,
  me: string,
  wanted: boolean,
): Thread {
  return id === old.first.id
    ? { ...old, first: withReaction(old.first, emoji, me, wanted) }
    : reactInHistory(old, id, emoji, me, wanted);
}

/** Whether nothing is left: the first message is deleted, and so are all replies. */
export function isGone({ first, messages, earlier }: Thread): boolean {
  return Boolean(first.deleted) && messages.length === 0 && !earlier;
}

const timeFormat = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });
const dayFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });

/** Such as "3 replies, last 09:20", or the day if that wasn't today. */
export function replySummary(message: Message, now = new Date()): string {
  const { replyCount, lastReplyAt } = message;
  if (!replyCount) return "";
  const count = replyCount === 1 ? "1 reply" : `${replyCount} replies`;
  if (!lastReplyAt) return count;
  const last = new Date(lastReplyAt);
  const today = last.toDateString() === now.toDateString();
  const when = (today ? timeFormat : dayFormat).format(last);
  return `${count}, ${replyCount === 1 ? "" : "last "}${when}`;
}
