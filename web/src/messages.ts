import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { Ask } from "./askingAgents";
import {
  done,
  failure,
  hasTexts,
  isProblem,
  type LoadFailure,
  limit,
  noAnswer,
  refusal,
} from "./replies";

export type Message = components["schemas"]["Message"];
/** What the server knows about a file. */
export type SavedFile = components["schemas"]["File"];
type Failure = { ok: false; message: string };
/** Who speaks in a message. The author of an agent's answer is the person who asked. */
export const speakerOf = ({ answer, author }: Message) =>
  answer?.agent ?? author;
/** The part of a channel's messages that the page has, oldest first. */
export type History = { ok: true; messages: Message[]; earlier: boolean };
export type HistoryResult = History | LoadFailure;
/** A thread: its first message, and the part of its replies that the page has. */
export type Thread = History & { first: Message; following: boolean };
export type ThreadResult = Thread | LoadFailure;
/** Where a message is written: in a channel, or in a thread there. */
export type Place = { channelId: string; threadId?: string };
export type NewMessage = Place & {
  id: string;
  text: string;
  alsoInChannel?: boolean; // for a reply
  files?: string[]; // the IDs of files that are on the server already
  ask?: Ask; // for an agent
};
export type MessageResult = { ok: true; message: Message } | Failure;
/**
 * Also says whether the server had cleared a file of the message away, doesn't let the agent
 * answer any more, or never answered. Then the message may be saved or not.
 */
export type SendResult = (
  | { ok: true; message: Message | undefined }
  | Failure
) & {
  filesGone?: true;
  askRefused?: true;
  unreachable?: true;
};
/** A change to one message, from the live connection. */
export type MessageNews =
  | { kind: "sent" | "changed"; channelId: string; message: Message }
  | {
      kind: "deleted";
      channelId: string;
      messageId: string;
      message?: Message; // what stays of a first message that has replies
    };
export type Messages = ReturnType<typeof createMessages>;

const all = "/api/v1/workspaces/{workspaceId}/channels/{channelId}/messages";
const one = `${all}/{messageId}` as const;
const replies = `${one}/replies` as const;
const following = `${one}/following` as const;
const reaction = `${one}/reactions/{emoji}` as const;

/** The server says the same about any other text that isn't an emoji. */
const notAnEmoji = "Use one standard emoji. A very new one may not work yet.";

/** Everything the page can ask about the messages of one workspace. Nothing here throws. */
export function createMessages(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);

  return {
    async list(channelId: string, before?: number): Promise<HistoryResult> {
      const query = before === undefined ? {} : { before: String(before) };
      try {
        const { data, error, response } = await client.GET(all, {
          params: { path: { workspaceId, channelId }, query },
          ...limit(),
        });
        const messages: unknown = data?.messages;
        if (
          data &&
          Array.isArray(messages) &&
          messages.every(isMessage) &&
          typeof data.earlier === "boolean"
        ) {
          return { ok: true, messages, earlier: data.earlier };
        }
        return refusal(response, error);
      } catch (error) {
        return noAnswer(error);
      }
    },
    /** The newest replies of a thread, or the ones before a number. */
    async thread(
      channelId: string,
      messageId: string,
      before?: number,
    ): Promise<ThreadResult> {
      const query = before === undefined ? {} : { before: String(before) };
      try {
        const { data, error, response } = await client.GET(replies, {
          params: { path: { workspaceId, channelId, messageId }, query },
          ...limit(),
        });
        const messages: unknown = data?.replies;
        if (
          data &&
          isMessage(data.first) &&
          Array.isArray(messages) &&
          messages.every(isMessage) &&
          typeof data.earlier === "boolean" &&
          typeof data.following === "boolean"
        ) {
          const { first, earlier, following } = data;
          return { ok: true, first, messages, earlier, following };
        }
        return refusal(response, error);
      } catch (error) {
        return noAnswer(error);
      }
    },
    send({ channelId, threadId, id, text, ...more }: NewMessage) {
      const { alsoInChannel, files, ask } = more;
      if (threadId === undefined) {
        return sentFrom(
          client.POST(all, {
            parseAs: "stream",
            params: { path: { workspaceId, channelId } },
            body: { id, text, ...(files && { files }), ...(ask && { ask }) },
            ...limit(),
          }),
        );
      }
      const path = { workspaceId, channelId, messageId: threadId };
      return sentFrom(
        client.POST(replies, {
          parseAs: "stream",
          params: { path },
          body: {
            id,
            text,
            ...(alsoInChannel && { alsoInChannel }),
            ...(files && { files }),
            ...(ask && { ask }),
          },
          ...limit(),
        }),
      );
    },
    edit: (
      channelId: string,
      messageId: string,
      text: string,
      textFrom: string, // what the new one started from
    ): Promise<MessageResult> =>
      messageFrom(
        client.PATCH(one, {
          params: { path: { workspaceId, channelId, messageId } },
          body: { text, textFrom },
          ...limit(),
        }),
      ),
    remove: (channelId: string, messageId: string) =>
      done(
        client.DELETE(one, {
          params: { path: { workspaceId, channelId, messageId } },
          ...limit(),
        }),
      ),
    /** Starts or stops following a thread. */
    follow(channelId: string, messageId: string, follow: boolean) {
      const request = {
        params: { path: { workspaceId, channelId, messageId } },
        ...limit(),
      };
      return done(
        follow
          ? client.PUT(following, request)
          : client.DELETE(following, request),
      );
    },
    /** Adds the person's reaction to a message, or takes it back. */
    async react(
      channelId: string,
      messageId: string,
      emoji: string,
      wanted: boolean,
    ) {
      // Dots and slashes would change the address, so the server couldn't answer. An emoji has
      // none, and always has a character outside ASCII.
      if (emoji.includes("/") || !/\P{ASCII}/u.test(emoji))
        return { ok: false as const, message: notAnEmoji };
      const request = {
        params: { path: { workspaceId, channelId, messageId, emoji } },
        ...limit(),
      };
      return done(
        wanted
          ? client.PUT(reaction, request)
          : client.DELETE(reaction, request),
      );
    },
  };
}

/** Makes an ID for a new message. crypto.randomUUID() would only work with HTTPS. */
export function newId(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  const hex = [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
  // The 4 and the 8 say "a random UUID".
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-4${hex.slice(13, 16)}-8${hex.slice(17, 20)}-${hex.slice(20)}`;
}

/**
 * Combines what the page has with the newest messages. Earlier ones stay, unless there may be
 * a gap between the two. Then only the new ones count, and the person can load the rest again.
 */
export function refresh<H extends History>(old: H, newest: H): H {
  const start = newest.messages[0]?.number;
  if (!newest.earlier || start === undefined) return newest;
  if (!old.messages.some((message) => message.number >= start)) return newest;
  const kept = old.messages.filter((message) => message.number < start);
  if (kept.length === 0) return newest;
  const messages = [...kept, ...newest.messages];
  return { ...newest, earlier: old.earlier, messages };
}

/**
 * Adds the page of messages before a number, unless the list starts elsewhere by now.
 * "news" is what came while the page was loading, because the answer may be older than that.
 */
export function addEarlier<H extends History>(
  old: H,
  before: number | undefined,
  page: History,
  news: readonly MessageNews[] = [],
): H {
  if (old.messages[0]?.number !== before) return old;
  const { messages } = news
    .filter(({ kind }) => kind !== "sent") // new ones never belong to the earlier messages
    .reduce((all, one) => applyNews(all, one), page);
  const { earlier } = page;
  return { ...old, earlier, messages: [...messages, ...old.messages] };
}

/**
 * Adds a message that was just sent. If the list already goes further, it was loaded after
 * the message was saved. So it either has the message, or someone deleted it.
 */
export function addNewest<H extends History>(old: H, message: Message): H {
  const last = old.messages.at(-1);
  if (last && last.number >= message.number) {
    // The live connection was faster, but it doesn't know who couldn't be told.
    const { unreached } = message;
    const there = old.messages.find(({ id }) => id === message.id);
    return there && unreached
      ? changeMessage(old, { ...there, unreached })
      : old;
  }
  return { ...old, messages: [...old.messages, message] };
}

export function changeMessage<H extends History>(old: H, changed: Message): H {
  return {
    ...old,
    messages: old.messages.map((message) =>
      message.id === changed.id ? changed : message,
    ),
  };
}

export function removeMessage<H extends History>(old: H, id: string): H {
  return {
    ...old,
    messages: old.messages.filter((message) => message.id !== id),
  };
}

/**
 * Shows what the person just changed. Only the text is taken from the answer, because the
 * live connection may already have brought a newer number of replies.
 */
export function editMessage<H extends History>(old: H, edited: Message): H {
  const now = old.messages.find(({ id }) => id === edited.id);
  return now ? changeMessage(old, withText(now, edited)) : old;
}

/** The answer to a save can be late. A newer text stays, and so does "Message deleted". */
export function withText(message: Message, edited: Message): Message {
  const { text, editedAt } = edited;
  const older = timeOf(message.editedAt) > timeOf(editedAt);
  return message.deleted || older ? message : { ...message, text, editedAt };
}

const timeOf = (editedAt?: string) => (editedAt ? Date.parse(editedAt) : 0);

/** Shows that the person just deleted a message. One with replies keeps its place. */
export function deleteMessage<H extends History>(old: H, id: string): H {
  const now = old.messages.find((message) => message.id === id);
  return now?.replyCount
    ? changeMessage(old, asDeleted(now))
    : removeMessage(old, id);
}

export function asDeleted(message: Message): Message {
  const { reactions: _, files: __, asked: ___, ...rest } = message;
  return { ...rest, text: "", deleted: true };
}

/**
 * Puts the messages back that the person is changing and that aren't in the list any more. They were
 * deleted, unless they are older than what is loaded.
 */
export function withHeld<H extends History>(
  old: H,
  held: readonly Message[],
): H {
  const start = old.earlier ? (old.messages[0]?.number ?? 0) : 0;
  const missing = held
    .filter(({ id }) => !old.messages.some((message) => message.id === id))
    .map((one) => (one.number < start ? one : asDeleted(one)));
  if (missing.length === 0) return old;
  const messages = [...old.messages, ...missing];
  return { ...old, messages: messages.sort((a, b) => a.number - b.number) };
}

/** A channel doesn't show the replies in its threads, unless they were sent to it too. */
export function applyChannelNews(old: History, news: MessageNews): History {
  if (news.kind === "sent" && news.message.threadId) {
    if (!news.message.alsoInChannel) return old;
  }
  const next = applyNews(old, news);
  // The person may have deleted it before a new reply reached this page. Then it isn't here
  // any more, but it keeps its place for the replies.
  const { message } = news;
  return message?.deleted && !next.messages.some(({ id }) => id === message.id)
    ? addInOrder(next, message)
    : next;
}

/** Makes a live change to the list. Doing it twice changes nothing more. */
export function applyNews<H extends History>(old: H, news: MessageNews): H {
  if (news.kind === "deleted") {
    return news.message
      ? changeMessage(old, news.message)
      : removeMessage(old, news.messageId);
  }
  const { message } = news;
  const there = old.messages.find(({ id }) => id === message.id);
  if (there) {
    // Only the server's reply to the writer had it, and only for this text.
    const unreached = there.text === message.text && there.unreached;
    return changeMessage(old, { ...message, ...(unreached && { unreached }) });
  }
  return news.kind === "sent" ? addInOrder(old, message) : old;
}

/**
 * Adds a message from the live connection. The answer to the person's own next message can be
 * faster, so the place may be before the end. Deleted ones never come here as sent.
 */
function addInOrder<H extends History>(old: H, message: Message): H {
  const first = old.messages[0];
  if (old.earlier && first && message.number < first.number) return old;
  const next = old.messages.findIndex((one) => one.number > message.number);
  const place = next === -1 ? old.messages.length : next;
  return { ...old, messages: old.messages.toSpliced(place, 0, message) };
}

/**
 * The server says 201 to a new message, so that alone is a yes, also if the page can't read the
 * rest. Another network can say 200 with a page of its own, and then the message hasn't arrived.
 */
async function sentFrom(
  request: Promise<{ response: Response; error?: unknown }>,
): Promise<SendResult> {
  try {
    const result = await request;
    if (!result.response.ok) return messageFrom(Promise.resolve(result));
    const data: unknown = await result.response.json().catch(() => undefined);
    if (isMessage(data)) return { ok: true, message: data };
    if (result.response.status === 201) return { ok: true, message: undefined };
    return { ...failure(), unreachable: true };
  } catch {
    return { ...failure(), unreachable: true };
  }
}

async function messageFrom(
  request: Promise<{ data?: unknown; error?: unknown; response?: Response }>,
): Promise<SendResult & MessageResult> {
  try {
    const { data, error, response } = await request;
    if (isMessage(data)) return { ok: true, message: data };
    // Something in front of the server answers so while the server itself is away.
    if (
      [502, 503, 504].includes(response?.status ?? 0) &&
      (!isProblem(error) || error.code === "server_error")
    )
      return { ...failure(error), unreachable: true };
    const filesGone = isProblem(error) && error.code === "file_gone";
    const askRefused = isProblem(error) && error.code === "agent_cannot_answer";
    return {
      ...failure(error),
      ...(filesGone && { filesGone }),
      ...(askRefused && { askRefused }),
    };
  } catch {
    return { ...failure(), unreachable: true };
  }
}

export function isMessage(value: unknown): value is Message {
  if (!hasTexts(value, ["id", "text", "sentAt"])) return false;
  const message = value as Record<string, unknown>;
  return (
    typeof message.number === "number" &&
    hasTexts(message.author, ["id", "name"]) &&
    optional(message.threadId, "string") &&
    optional(message.alsoInChannel, "boolean") &&
    optional(message.replyCount, "number") &&
    optional(message.lastReplyAt, "string") &&
    optional(message.deleted, "boolean") &&
    (message.asked === undefined || isAsked(message.asked)) &&
    (message.answer === undefined || isAnswer(message.answer)) &&
    (message.reactions === undefined || isReactions(message.reactions)) &&
    (message.files === undefined ||
      (Array.isArray(message.files) && message.files.every(isFile)))
  );
}

export function isFile(value: unknown): value is SavedFile {
  return (
    hasTexts(value, ["id", "name", "type"]) &&
    typeof (value as SavedFile).size === "number"
  );
}

const isReactions = (value: unknown) =>
  Array.isArray(value) &&
  value.every(
    (one) =>
      hasTexts(one, ["emoji"]) &&
      Array.isArray(one.people) &&
      one.people.every((person: unknown) => hasTexts(person, ["id", "name"])),
  );

const isAsked = (value: unknown) =>
  hasTexts(value, ["state"]) &&
  hasTexts((value as Record<string, unknown>).agent, ["id", "name"]);

const isAnswer = (value: unknown) =>
  hasTexts(value, ["ownerId", "branch", "commit"]) &&
  hasTexts((value as Record<string, unknown>).agent, ["id", "name"]) &&
  typeof (value as Record<string, unknown>).seconds === "number";

const optional = (value: unknown, type: string) =>
  value === undefined || typeof value === type;
