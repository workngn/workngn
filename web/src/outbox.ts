import type { Ask } from "./askingAgents";
import {
  type Message,
  type NewMessage,
  newId,
  type Place,
  type SendResult,
} from "./messages";

import { type Chosen, toBox } from "./naming";
import type { Somebody } from "./people";
import { createUploads, type FileApi, type Upload } from "./uploads";

export type { Place };

/** A message on its way to the server. */
export type Outgoing = Omit<NewMessage, "files"> & {
  files?: readonly Upload[];
  mentions?: Somebody[]; // the names of the people in the text
  problem?: string; // why it couldn't be sent
  sent?: Message; // what the server saved
};
/** What is typed but not sent. */
export type Draft = {
  text: string;
  alsoInChannel: boolean; // for a reply
  names?: Chosen[]; // in the text, see naming.ts
  files?: string[]; // the names of the files that wait with it
};
/** What stands for a draft in a list: its text, or the names of its files. */
export const wordsOf = (draft: Pick<Draft, "text" | "files"> | undefined) =>
  draft?.text.trim() ? draft.text : (draft?.files ?? []).join(", ");

/** The answer for a message that didn't leave, because its writer's page was closed. */
const tooLate: SendResult = {
  ok: false,
  message: "This page closed first.",
};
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
 * Without "fileApi", this server doesn't keep files.
 */
export function createOutbox(
  send: (message: NewMessage) => Promise<SendResult>,
  isOpen: () => boolean,
  fileApi?: FileApi,
) {
  const uploads = fileApi && createUploads(fileApi, isOpen);
  let entries: readonly Outgoing[] = [];
  const listeners = new Set<() => void>();
  const queues = new Map<string, Promise<void>>(); // the last send of each channel
  const drafts = new Map<string, Draft & { place: Place }>(); // for each channel or thread
  const keyOf = (place: Place) => place.threadId ?? place.channelId;

  function change(next: readonly Outgoing[]) {
    entries = next;
    for (const listener of listeners) listener();
  }

  /**
   * Sends after the earlier messages of the same channel, so that they keep their order. Its
   * threads wait in the same queue, because the channel can show their replies too.
   */
  function post({ problem: _, sent: __, mentions: ___, ...entry }: Outgoing) {
    const { channelId, id } = entry;
    const earlier = queues.get(channelId) ?? Promise.resolve();
    const mine = earlier.then(async () => {
      const result = isOpen() ? await sendWithFiles(entry) : tooLate;
      if (result.ok) uploads?.forget(entry.files ?? []);
      const news = result.ok
        ? { sent: result.message }
        : result.askRefused
          ? { problem: askRefused, ask: undefined }
          : { problem: result.message };
      change(
        entries.map((entry) =>
          entry.id === id ? { ...entry, ...news } : entry,
        ),
      );
    });
    queues.set(channelId, mine);
  }

  async function sendWithFiles(entry: Outgoing): Promise<SendResult> {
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
    return send({ ...message, files: idsOf(again.files) });
  }

  function draftAt(place: Place): Draft | undefined {
    const draft = drafts.get(keyOf(place));
    const files = (uploads?.waiting(place) ?? []).map(({ name }) => name);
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
    /** The listeners don't hear about it, because it happens with every key. */
    keepDraft(place: Place, draft: Draft) {
      if (draft.text || draft.alsoInChannel)
        drafts.set(keyOf(place), { ...draft, place });
      else drafts.delete(keyOf(place));
    },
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
      };
      change([...entries, entry]);
      post(entry);
    },
    retry(id: string) {
      const entry = entries.find((one) => one.id === id);
      if (!entry?.problem) return;
      change(
        entries.map((one) =>
          one.id === id ? { ...one, problem: undefined } : one,
        ),
      );
      post(entry);
    },
    /** Forgets what is saved already. A list that is about to load has it, or knows better. */
    forgetSent(place: Place) {
      change(entries.filter((one) => !(one.sent && belongsTo(one, place))));
    },
    remove(id: string) {
      const gone = entries.find((entry) => entry.id === id);
      if (gone && !gone.sent) uploads?.discard(gone.files ?? []);
      change(entries.filter((entry) => entry.id !== id));
    },
  };
}

/** The channels where a message couldn't be sent. Nobody would look for it there without a mark. */
export const unsentPlaces = (entries: readonly Outgoing[]) =>
  new Set(entries.flatMap((one) => (one.problem ? one.channelId : [])));

/** A reply that couldn't be sent, or isn't finished. */
export type HiddenReply = { threadId: string; text: string; unsent: boolean };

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
    text: string,
    unsent: boolean,
  ) {
    if (channel !== channelId || threadId === undefined) return;
    if (threadId === openThread || shown.has(threadId)) return;
    if (text.trim() && !found.has(threadId))
      found.set(threadId, { threadId, text, unsent });
  }
  for (const entry of outbox.entries())
    if (entry.problem)
      look(
        entry,
        wordsOf({
          text: toBox(entry.text, entry.mentions).text,
          files: entry.files?.map(({ name }) => name),
        }),
        true,
      );
  for (const { place, ...draft } of outbox.drafts())
    look(place, wordsOf(draft), false);
  return [...found.values()];
}
