import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { Message } from "./messages";
import { nameInList } from "./people";
import { type Owner, remembered } from "./remembered";
import { failure, hasTexts, limit } from "./replies";

/** What the page calls a direct message: 2 to 8 people who write to each other. */
export type Conversation = components["schemas"]["Conversation"];
type Failure = { ok: false; message: string };
export type ConversationList =
  | { ok: true; conversations: Conversation[] } // the newest message first
  | Failure;
export type ConversationResult =
  { ok: true; conversation: Conversation } | Failure;
export type Direct = ReturnType<typeof createDirect>;

export const mostPeople = 7; // and the person themselves

const all = "/api/v1/workspaces/{workspaceId}/direct-messages";

/** Everything the page can ask about direct messages. Nothing here throws. */
export function createDirect(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const here = () => ({ params: { path: { workspaceId } }, ...limit() });
  return {
    /** The conversations with at least one message. */
    async list(): Promise<ConversationList> {
      try {
        const { data, error } = await client.GET(all, here());
        const conversations: unknown = data?.conversations;
        return Array.isArray(conversations) &&
          conversations.every(isConversation)
          ? { ok: true, conversations }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** The same people always get the same conversation, so asking twice does no harm. */
    async start(people: string[]): Promise<ConversationResult> {
      try {
        const { data, error } = await client.POST(all, {
          body: { people },
          ...here(),
        });
        return isConversation(data)
          ? { ok: true, conversation: data }
          : failure(error);
      } catch {
        return failure();
      }
    },
  };
}

function isConversation(value: unknown): value is Conversation {
  if (!hasTexts(value, ["id"])) return false;
  const { people, closed } = value as Record<string, unknown>;
  return (
    typeof closed === "boolean" &&
    Array.isArray(people) &&
    people.length > 0 &&
    people.every((one) => hasTexts(one, ["id", "name"]))
  );
}

export type PersonNote = (person: { id: string }) => string | undefined;

export function directName(name: string, note?: string) {
  return note ? `${nameInList(name)} (${note})` : name;
}

/** A conversation has no name of its own. It's called by the others in it. */
export const namesOf = ({ people }: Conversation, noteFor?: PersonNote) =>
  people
    .map((person) => {
      const note = noteFor?.(person);
      return people.length > 1 && !note
        ? nameInList(person.name)
        : directName(person.name, note);
    })
    .join(", ");

/** Until the first message, the list can't tell us about departures or returns. */
export function emptyConversation(
  open: Conversation,
  members: Conversation["people"],
): Conversation {
  const current = new Map(members.map((person) => [person.id, person]));
  return {
    ...open,
    closed: open.people.some(({ id }) => !current.has(id)),
    people: open.people.map(({ id, name }) => ({
      id,
      name: current.get(id)?.name ?? name,
    })),
  };
}

/** Why nobody can write in a closed conversation. Whoever deleted their account never comes back. */
export function whyClosed({ people }: Conversation): string {
  const [one, ...others] = people;
  const who = one && others.length === 0 ? one.name : "Someone here";
  return `${who} isn't in this workspace any more, so nobody can write here.`;
}

/** Moves a conversation to the top after a new message. Replies only in a thread don't count. */
export function newestFirst(
  list: ConversationList,
  id: string,
  { sentAt, threadId, alsoInChannel }: Message,
): ConversationList {
  if (!list.ok || (threadId && !alsoInChannel)) return list;
  const conversations = list.conversations
    .map((one) =>
      one.id === id && timeOf(one) < Date.parse(sentAt)
        ? { ...one, lastAt: sentAt }
        : one,
    )
    .sort((a, b) => timeOf(b) - timeOf(a));
  return { ok: true, conversations };
}

const timeOf = ({ lastAt }: Conversation) => (lastAt ? Date.parse(lastAt) : 0);

/** Whether the page knows a place. A message in another one starts a conversation. */
export const isKnown = (
  id: string,
  channels: { id: string }[],
  list: ConversationList | undefined,
) =>
  channels.some((one) => one.id === id) ||
  (list?.ok === true && list.conversations.some((one) => one.id === id));

/**
 * The state for the page of a conversation that was just started. The list leaves it out until its
 * first message, so it is kept for its page, also after loading that again. The state only has an
 * ID and not the names, because the browser keeps it in its history.
 */
export const freshState = (
  owner: Owner,
  conversation: Conversation,
  store: Pick<typeof remembered, "savePage"> = remembered,
) => ({ conversation: store.savePage(owner, conversation) });

export function freshFrom(
  owner: Owner,
  state: { conversation?: unknown } | null | undefined,
  id: string | undefined,
  store: Pick<typeof remembered, "page"> = remembered,
): Conversation | undefined {
  const one = store.page(owner, state?.conversation);
  return isConversation(one) && one.id === id ? one : undefined;
}
