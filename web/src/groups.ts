import type { Message } from "./messages";

const longest = 5 * 60_000; // milliseconds from the first message of a group to its last

type Sent = Pick<
  Message,
  "id" | "author" | "sentAt" | "notice" | "deleted" | "threadId" | "byAgent"
>;

/**
 * Finds out which messages stand together: those that one person sent within a few minutes. Only
 * the first one shows the name and the time. The answer has the first one for each message's ID.
 * "line" is the ID of the message that the line for new messages is above.
 */
export function firstOfGroups<M extends Sent>(
  messages: readonly M[],
  line: string | undefined,
  inThread = false,
): Map<string, M> {
  const groups = new Map<string, M>();
  let first: M | undefined;
  // In a channel, a reply says which thread it belongs to. What an agent wrote says in which run.
  const isAlone = (one: M) =>
    one.notice || one.deleted || one.byAgent || (!inThread && one.threadId);
  for (const message of messages) {
    if (
      !first ||
      message.id === line ||
      isAlone(first) ||
      isAlone(message) ||
      !isSoonAfter(first, message)
    )
      first = message;
    groups.set(message.id, first);
  }
  return groups;
}

function isSoonAfter(first: Sent, next: Sent) {
  const [start, end] = [new Date(first.sentAt), new Date(next.sentAt)];
  return (
    first.author.id === next.author.id &&
    end.getTime() - start.getTime() <= longest &&
    start.toDateString() === end.toDateString()
  );
}
