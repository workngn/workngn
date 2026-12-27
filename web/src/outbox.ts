import type { Ask } from "./askingAgents";
import { insideApp } from "./desktopApp";
import type { Keeper } from "./keptUnsent";
import {
  type Message,
  type NewMessage,
  newId,
  type Place,
  type SendResult,
} from "./messages";

import { messageWords, type PreviewMessage } from "./messageWords";
import type { Chosen, Written } from "./naming";
import type { Somebody } from "./people";
import {
  createUploads,
  type FileApi,
  type Upload,
  withoutContents,
} from "./uploads";

export type { Place };

/** A message on its way to the server. */
export type Outgoing = Omit<NewMessage, "files"> & {
  files?: readonly Upload[];
  mentions?: Somebody[]; // the names of the people in the text
  problem?: string; // why it couldn't be sent
  waits?: true; // for the connection. Then it goes out by itself
  writtenAt?: number; // milliseconds
  sent?: Message; // what the server saved
};
/** What is typed but not sent. */
export type Draft = {
  text: string;
  alsoInChannel: boolean; // for a reply
  names?: Chosen[]; // in the text, see naming.ts
  files?: string[]; // the names of the files that wait with it
};
/** The same message can be open in both a channel and its thread. */
export type Edit = Written & {
  place: Place;
  original: Message;
  seen: string; // the text they agreed to replace
};

export const editKey = (place: Place, id: string) =>
  `${place.threadId ?? place.channelId}/${id}`;

/** What stands for a draft in a list: its text, or the names of its files. */
export const wordsOf = (draft: Pick<Draft, "text" | "files"> | undefined) =>
  draft?.text.trim() ? draft.text : (draft?.files ?? []).join(", ");

/** The answer for a message that didn't leave, because its writer's page was closed. */
const tooLate: SendResult = {
  ok: false,
  message: "This page closed first.",
};
export const messagePlace = () =>
  globalThis.window && insideApp() ? "window" : "tab";

/** It doesn't say "Not sent", because only the answer may have got lost. */
const waitingWords = () =>
  `The server can't be reached. This goes out by itself from this ${messagePlace()} once it can, and never twice.`;
export const waitsForServer = waitingWords();
const longAgo = "It was written more than 12 hours ago.";
const tooOld = 12 * 60 * 60 * 1000;
const isOld = (at = 0) => Date.now() - at > tooOld;
const longestPause = 15_000; // milliseconds between two attempts
const askRefused =
  "The agent can't answer here any more. Try again to send only your message.";
export type Outbox = ReturnType<typeof createOutbox>;

/** Whether a message was written there. A channel and its threads are different places. */
export const belongsTo = (entry: Place, place: Place) =>
  entry.channelId === place.channelId && entry.threadId === place.threadId;

/**
 * Keeps the messages that aren't saved yet, also while the person looks elsewhere.
 * Each keeps its ID, so the server recognises a repeated one and never posts it twice.
 * "isOpen" says whether the writer's page is still there. After that nothing leaves any more,
 * because someone else may be signed in by then, and would seem to have written it.
 * Without "fileApi", this server doesn't keep files. "keeper" has what was left before a reload.
 *
 * A message that the server refuses waits for its writer. One that finds no connection goes out by
 * itself later, and the ones after it in the same channel wait too, so they keep their order.
 */
export function createOutbox(
  send: (message: NewMessage) => Promise<SendResult>,
  isOpen: () => boolean,
  fileApi?: FileApi,
  keeper?: Keeper,
) {
  const before = keeper?.read();
  const uploads =
    fileApi && createUploads(fileApi, isOpen, before?.waiting, save);
  let entries: readonly Outgoing[] = (before?.entries ?? []).map(asLeft);
  const listeners = new Set<() => void>();
  const sentListeners = new Set<(check?: Place) => void>();
  const busy = new Set<string>(); // the channels where something is on its way
  const retries = new Map<string, number>(); // permission for one attempt only
  let failures = 0; // attempts since the server last answered
  let timer: ReturnType<typeof setTimeout> | undefined;
  const drafts = new Map<string, Draft & { place: Place }>(); // for each channel or thread
  const keyOf = (place: Place) => place.threadId ?? place.channelId;
  for (const draft of before?.drafts ?? [])
    drafts.set(keyOf(draft.place), draft);

  let edits = before?.edits ?? [];
  const edit = (place: Place, id: string) =>
    edits.find((one) => belongsTo(one.place, place) && one.original.id === id);

  function save() {
    keeper?.write({
      entries: entries.filter((one) => !one.sent).map(asKept),
      drafts: [...drafts.values()],
      edits,
      waiting: uploads?.kept() ?? [],
    });
  }

  function change(next: readonly Outgoing[]) {
    entries = next;
    save();
    for (const listener of listeners) listener();
  }

  /** Changes what isn't sent yet in a channel, or everywhere. */
  function changeUnsent(
    channelId: string | undefined,
    news: (one: Outgoing) => Partial<Outgoing>,
  ) {
    change(
      entries.map((one) =>
        !one.sent && (!channelId || one.channelId === channelId)
          ? { ...one, ...news(one) }
          : one,
      ),
    );
  }

  /**
   * Sends what waits in a channel, one after the other, so that messages keep their order. Its
   * threads wait in the same queue, because the channel can show their replies too.
   */
  async function sendAll(channelId: string) {
    if (busy.has(channelId)) return;
    busy.add(channelId);
    for (;;) {
      const next = entries.find(
        (one) =>
          one.channelId === channelId &&
          !one.sent &&
          (one.waits ? isOpen() : !one.problem),
      );
      if (!next) break;
      const { problem, waits, writtenAt, sent, mentions, ...message } = next;
      const allowedAt = retries.get(next.id) ?? writtenAt;
      retries.delete(next.id);
      const result: SendResult = isOld(allowedAt)
        ? { ok: false, message: longAgo }
        : isOpen()
          ? await sendWithFiles(message, allowedAt)
          : tooLate;
      if (!result.ok && result.unreachable) {
        changeUnsent(channelId, ({ problem, waits }) =>
          problem && !waits ? {} : { problem: waitingWords(), waits: true },
        );
        tryLater();
        break;
      }
      if (result.ok) {
        uploads?.forget(message.files ?? []);
        // A live update can have confirmed and removed it already.
        if (entries.some((one) => one.id === next.id))
          for (const listener of sentListeners)
            listener(result.message ? undefined : next);
        if (!result.message) {
          change(entries.filter((one) => one.id !== next.id));
          if (failures > 0) wake();
          continue;
        }
      }
      const news = result.ok
        ? { sent: result.message, problem: undefined }
        : result.askRefused
          ? { problem: askRefused, ask: undefined }
          : { problem: result.message };
      change(
        entries.map((one) =>
          one.id === next.id ? { ...one, ...news, waits: undefined } : one,
        ),
      );
      if (result.ok && failures > 0) wake(); // the other channels can go on too
    }
    busy.delete(channelId);
  }

  function tryLater() {
    if (timer !== undefined) return;
    timer = setTimeout(
      sendWaiting,
      Math.min(2000 * 2 ** failures, longestPause),
    );
    failures++;
  }

  function sendWaiting() {
    clearTimeout(timer);
    timer = undefined;
    const waiting = entries.filter((one) => one.waits && !one.sent);
    for (const id of new Set(waiting.map((one) => one.channelId))) sendAll(id);
  }

  /** Sends at once what waits for the connection, because it may be back. */
  function wake() {
    failures = 0;
    sendWaiting();
    uploads?.wake();
  }

  async function sendWithFiles(
    entry: Outgoing,
    allowedAt?: number,
  ): Promise<SendResult> {
    const { files, ...message } = entry;
    if (!files) return send(message);
    const idsOf = (some: readonly Upload[]) =>
      some.flatMap(({ saved }) => saved?.id ?? []);
    const result = await send({ ...message, files: idsOf(files) });
    if (result.ok || !result.filesGone || !uploads) return result;
    // It waited too long, so the server cleared a file away. The page still has them all.
    const again = await uploads.again(files);
    if (!again.ok) return again;
    if (!isOpen()) return tooLate;
    change(
      entries.map((one) =>
        one.id === message.id ? { ...one, files: again.files } : one,
      ),
    );
    if (isOld(allowedAt)) return { ok: false, message: longAgo };
    return send({ ...message, files: idsOf(again.files) });
  }

  function draftAt(place: Place): Draft | undefined {
    const draft = drafts.get(keyOf(place));
    const files = (uploads?.waiting(place) ?? []).map(
      ({ name, saved }) => saved?.name ?? name,
    );
    if (!draft && files.length === 0) return undefined;
    const { place: _, ...rest } = draft ?? {
      place,
      text: "",
      alsoInChannel: false,
    };
    return { ...rest, ...(files.length > 0 && { files }) };
  }

  return {
    uploads,
    draft: draftAt,
    edit,
    edits: (): readonly Edit[] => edits,
    keepEdit(next: Edit) {
      const old = edit(next.place, next.original.id);
      edits = [...edits.filter((one) => one !== old), next];
      save();
    },
    clearEdits(remove: (one: Edit) => boolean) {
      const left = edits.filter((one) => !remove(one));
      if (left.length === edits.length) return;
      edits = left;
      save();
    },
    /** The listeners don't hear about it, because it happens with every key. */
    keepDraft(place: Place, draft: Draft) {
      if (draft.text || draft.alsoInChannel)
        drafts.set(keyOf(place), { ...draft, place });
      else drafts.delete(keyOf(place));
      save();
    },
    wake,
    /** Writes it for a reload again, after its writer came back. */
    save,
    /** Here the listeners do hear about it, because a list of drafts may show it. */
    discardDraft(place: Place) {
      drafts.delete(keyOf(place));
      uploads?.discard(uploads.take(place));
      change([...entries]);
    },
    drafts(): (Draft & { place: Place })[] {
      const places = [...drafts.values()].map(({ place }) => place);
      for (const place of uploads?.places() ?? [])
        if (!drafts.has(keyOf(place))) places.push(place);
      return places.flatMap((place) => {
        const draft = draftAt(place);
        return draft ? { ...draft, place } : [];
      });
    },
    entries: () => entries,
    onSent(listener: (check?: Place) => void) {
      sentListeners.add(listener);
      return () => {
        sentListeners.delete(listener);
      };
    },
    arrived(id: string) {
      const entry = entries.find((one) => one.id === id);
      if (!entry) return;
      if (!entry.sent) for (const listener of sentListeners) listener();
      this.remove(id);
    },
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    add(
      place: Place & { alsoInChannel?: boolean },
      text: string,
      mentions?: Somebody[],
      files: readonly Upload[] = [],
      ask?: Ask,
    ) {
      const entry = {
        ...place,
        id: newId(),
        text,
        mentions,
        ...(files.length > 0 && { files }),
        ...(ask && { ask }),
        writtenAt: Date.now(),
      };
      change([...entries, entry]);
      sendAll(place.channelId);
    },
    retry(id: string) {
      const entry = entries.find((one) => one.id === id);
      if (!entry?.problem) return;
      // Only this message may go out however old it is.
      retries.set(id, Date.now());
      changeUnsent(entry.channelId, (one) =>
        one.id === id ? { problem: undefined, waits: undefined } : {},
      );
      sendAll(entry.channelId);
    },
    /** Forgets what is saved already. A list that is about to load has it, or knows better. */
    forgetSent(place: Place) {
      change(entries.filter((one) => !(one.sent && belongsTo(one, place))));
    },
    remove(id: string) {
      retries.delete(id);
      const gone = entries.find((entry) => entry.id === id);
      if (gone && !gone.sent) uploads?.discard(gone.files ?? []);
      change(entries.filter((entry) => entry.id !== id));
    },
  };
}

/**
 * What was left before a reload. If it was on its way or waited, it goes out by itself, unless its
 * writer has long forgotten it.
 */
function asLeft(entry: Outgoing): Outgoing {
  if (entry.problem && !entry.waits) return entry;
  return isOld(entry.writtenAt)
    ? { ...entry, problem: longAgo, waits: undefined }
    : { ...entry, problem: waitingWords(), waits: true };
}

const asKept = (entry: Outgoing): Outgoing =>
  entry.files ? { ...entry, files: entry.files.map(withoutContents) } : entry;

/** The channels where a message couldn't be sent. Nobody would look for it there without a mark. */
export const unsentPlaces = (entries: readonly Outgoing[]) =>
  new Set(entries.flatMap((one) => (one.problem ? one.channelId : [])));

/** A reply that couldn't be sent, or isn't finished. */
export type HiddenReply = {
  threadId: string;
  text: string;
  unsent: boolean;
  edit?: true;
};

/**
 * The replies in a channel that nothing on the page leads to, because the first message of
 * their thread is deleted or further up. "shown" has the IDs of the messages on the page.
 * There is one for each thread, first the ones that couldn't be sent.
 */
export function hiddenReplies(
  outbox: Outbox,
  channelId: string,
  shown: ReadonlySet<string>,
  openThread: string | undefined,
): HiddenReply[] {
  const found = new Map<string, HiddenReply>();
  function look(
    { channelId: channel, threadId }: Place,
    message: PreviewMessage,
    unsent: boolean,
    edit = false,
  ) {
    if (channel !== channelId || threadId === undefined) return;
    if (threadId === openThread || shown.has(threadId)) return;
    if (found.has(threadId)) return;
    const text = messageWords(message, { longest: 400 });
    if (edit || text.trim())
      found.set(threadId, {
        threadId,
        text,
        unsent,
        ...(edit && { edit: true }),
      });
  }
  for (const entry of outbox.entries())
    if (entry.problem) look(entry, entry, true);
  for (const { place, text, files } of outbox.drafts())
    look(place, { text, files: files?.map((name) => ({ name })) }, false);
  for (const { place, text } of outbox.edits())
    look(place, { text }, false, true);
  return [...found.values()];
}
