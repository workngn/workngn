import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import type { History, Place } from "./messages";
import { failure, hasTexts, limit } from "./replies";

/** A channel or a followed thread with something new in it. */
export type UnreadPlace = components["schemas"]["UnreadPlace"];
/** What the person hasn't read. "known" is false until the server has said so once. */
export type UnreadNow = { known: boolean; places: UnreadPlace[] };
export type Unread = ReturnType<typeof createUnread>;
type Send = (place: Place, upTo: number) => Promise<{ ok: boolean }>;

const pause = 1000; // milliseconds between two marks for the same place
const longest = 30_000; // after many problems

/** Tells the server how far the person has read. */
export function createMarks(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const all = "/api/v1/workspaces/{workspaceId}/channels/{channelId}";
  const options = () => ({ ...limit(), keepalive: true }); // also if the page closes
  return async ({ channelId, threadId }: Place, upTo: number) => {
    const body = { upTo };
    try {
      const { response, error } = await (threadId === undefined
        ? client.PUT(`${all}/read`, {
            params: { path: { workspaceId, channelId } },
            body,
            ...options(),
          })
        : client.PUT(`${all}/messages/{messageId}/read`, {
            params: { path: { workspaceId, channelId, messageId: threadId } },
            body,
            ...options(),
          }));
      return response.ok ? { ok: true } : failure(error);
    } catch {
      return failure();
    }
  };
}

/**
 * Keeps what is unread in one workspace. The server says it, on every device. What the person
 * reads on this page counts here at once, and "send" passes it on. "isOpen" says whether their
 * page is still there. After that nothing is sent, because someone else may be signed in by then.
 */
export function createUnread(send: Send, isOpen: () => boolean) {
  const listeners = new Set<() => void>();
  let fromServer: UnreadPlace[] | undefined;
  const marks = new Map<string, number>(); // how far the person has read on this page
  const sending = new Map<string, number>(); // the last mark that was sent, or 0 after a problem
  let now: UnreadNow = { known: false, places: [] };

  function update() {
    const places = (fromServer ?? []).flatMap((place) => {
      const readTo = Math.max(place.readTo, marks.get(keyOf(place)) ?? 0);
      return place.newest > readTo ? [{ ...place, readTo }] : [];
    });
    now = { known: fromServer !== undefined, places };
    for (const listener of listeners) listener();
  }

  /** How far to mark a place, if the server doesn't know it yet and the reader is still here. */
  function waiting(place: Place) {
    const upTo = marks.get(keyOf(place));
    const there = findPlace(fromServer ?? [], place);
    if (!isOpen() || !there || !upTo || upTo <= there.readTo) return undefined;
    return upTo;
  }

  async function pass(place: Place, failures = 0) {
    const key = keyOf(place);
    const upTo = waiting(place);
    if (upTo === undefined || sending.has(key)) return;
    sending.set(key, upTo);
    const { ok } = await send(place, upTo);
    if (!ok) sending.set(key, 0); // it still waits
    // In a busy channel, one mark can stand for several messages. After a problem, the pauses grow.
    const time = ok ? pause : Math.min(pause * 2 ** (failures + 1), longest);
    await new Promise((resolve) => setTimeout(resolve, time));
    const last = sending.get(key);
    sending.delete(key);
    if (marks.get(key) !== last) pass(place, ok ? 0 : failures + 1);
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    current: () => now,
    stale() {
      fromServer = undefined;
      update();
    },
    /** Takes the person's own state from the live connection. */
    apply(state: unknown) {
      const places = readPlaces(state);
      if (!places) return;
      fromServer = places;
      for (const place of places) {
        if ((marks.get(keyOf(place)) ?? 0) > place.readTo) pass(place);
      }
      update();
    },
    /** The person has read a place up to this number. It never goes back. */
    read(place: Place, upTo: number) {
      const unread = findPlace(now.places, place);
      if (!unread || upTo <= unread.readTo) return;
      marks.set(keyOf(place), upTo);
      update();
      pass(place);
    },
    /** Sends what still waits, because the page may close now. */
    sendWaiting() {
      for (const place of fromServer ?? []) {
        const key = keyOf(place);
        const upTo = waiting(place);
        if (!upTo || (sending.get(key) ?? upTo) === upTo) continue;
        sending.set(key, upTo);
        send(place, upTo);
      }
    },
  };
}

const keyOf = ({ channelId, threadId = "" }: Place) =>
  `${channelId}/${threadId}`;

export const findPlace = (places: UnreadPlace[], place: Place) =>
  places.find((one) => keyOf(one) === keyOf(place));

/** Whether something that they haven't read there mentions the person, and still waits in their inbox. */
export const mentionsYou = ({ mention = 0, readTo }: UnreadPlace) =>
  mention > readTo;

function readPlaces(state: unknown): UnreadPlace[] | undefined {
  const places = (state as { unread?: unknown } | null | undefined)?.unread;
  return Array.isArray(places) && places.every(isPlace) ? places : undefined;
}

function isPlace(value: unknown): value is UnreadPlace {
  if (!hasTexts(value, ["channelId"])) return false;
  const { threadId, readTo, first, newest } = value as Record<string, unknown>;
  return (
    (threadId === undefined || typeof threadId === "string") &&
    [readTo, first, newest].every((one) => typeof one === "number")
  );
}

/**
 * Finds the first message that is new. It is "missing" if it's further up than what the page
 * has loaded. There is no number if the message itself is still on its way.
 */
export function firstNew(history: History, place: UnreadPlace, me: string) {
  const { readTo, first } = place;
  const start = history.messages[0]?.number ?? Number.POSITIVE_INFINITY;
  if (history.earlier && start > Math.max(readTo, first))
    return { number: Math.max(readTo + 1, first), missing: true };
  const message = history.messages.find(isNew(place, me));
  return { number: message?.number, missing: false };
}

/**
 * How far the person has read, if they saw the messages with these numbers. It stops before
 * the first one they didn't see, so jumping to the end doesn't skip anything.
 */
export function readUpTo(
  history: History,
  place: UnreadPlace,
  me: string,
  seen: ReadonlySet<number>,
): number {
  let upTo = place.readTo;
  if (firstNew(history, place, me).missing) return upTo;
  for (const { number } of history.messages.filter(isNew(place, me))) {
    if (!seen.has(number)) break;
    upTo = number;
  }
  return upTo;
}

/**
 * The server counts the same way: not what the person wrote, and nothing deleted. An
 * answer that they asked an agent for counts. It also leaves
 * out quiet lines such as "Bo joined". The page can't tell those, so it starts at the server's first.
 */
export const isNew =
  ({ readTo, first }: UnreadPlace, me: string) =>
  (message: History["messages"][number]) =>
    message.number > readTo &&
    message.number >= first &&
    (message.author.id !== me || message.answer !== undefined) &&
    !message.deleted;
