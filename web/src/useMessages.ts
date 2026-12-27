import {
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { focusOn, messageNeighbor } from "./focus";
import type { Live } from "./live";
import {
  addEarlier,
  type History,
  type Message,
  type MessageNews,
  refresh,
} from "./messages";
import { belongsTo, type Outbox, type Place } from "./outbox";
import type { LoadFailure } from "./replies";
import { useAnswer } from "./useAnswer";
import { useKept } from "./useKept";

type Failure = LoadFailure;
/** A list of messages: where it comes from, and how changes reach it. */
export type Source<H extends History> = {
  place: Place;
  load: (before?: number) => Promise<H | Failure>;
  applyNews: (old: H, news: MessageNews) => H;
  /** Whether a change may have an effect that only the server knows. */
  needsReload?: (old: H, news: MessageNews) => boolean;
  /** Adds a message that the person just sent. */
  addSent: (old: H, message: Message) => H;
};

/** What the person is changing in a list. The first message of a thread isn't in it. */
const editsIn = (outbox: Outbox, place: Place) =>
  outbox
    .edits()
    .filter(
      (one) =>
        belongsTo(one.place, place) && one.original.id !== place.threadId,
    );

const isProblem = (result: History | Failure) => !result.ok;
const merge = <H extends History>(old: H | Failure, next: H | Failure) =>
  old.ok && next.ok ? refresh(old, next) : next;

const mostPages = 10;
const hiddenLimit = 500;

/**
 * A window can stay hidden for weeks. Then only the newest messages stay, once there are enough that came
 * since it was hidden. Until then, everything stays that the person may still be reading. The button for
 * earlier messages brings the rest back. "oldest" is what they are changing, and must stay too.
 */
function onlyNewest<H extends History>(
  history: H,
  hiddenSince: number,
  oldest: number,
): H {
  const { messages } = history;
  const from = messages[messages.length - hiddenLimit]?.number ?? 0;
  if (messages.length <= hiddenLimit || from <= hiddenSince || oldest < from)
    return history;
  return { ...history, messages: messages.slice(-hiddenLimit), earlier: true };
}

/**
 * Somebody can read far up in a copy when the server is back. The new answer then reaches as far, so
 * that they keep their place. All of it is new, because what changed meanwhile is unknown.
 */
export async function withPages<H extends History>(
  newest: H | Failure,
  load: Source<H>["load"],
  from: number | undefined,
  limit = mostPages,
): Promise<H | Failure> {
  let all = newest;
  for (let page = 1; from !== undefined && page < limit; page++) {
    const first = all.ok ? all.messages[0]?.number : undefined;
    if (!all.ok || !all.earlier || first === undefined || first <= from) break;
    const more = await load(first);
    if (!more.ok) return more;
    all = addEarlier(all, first, more);
  }
  return all;
}

/**
 * Keeps the messages of a channel or a thread up to date: from the server, the live
 * connection and the outbox. "source" must stay the same object between redraws.
 */
export function useMessages<H extends History>(
  source: Source<H>,
  outbox: Outbox,
  live: Live,
) {
  const { place, load, applyNews, needsReload, addSent } = source;
  // Before the first question, because its answer already knows these.
  useEffect(() => outbox.forgetSent(place), [outbox, place]);

  const oldFrom = useRef<number>(undefined); // where a copy from an earlier visit starts, while it's shown
  const renamed = useRef<History>(undefined);
  const missed = useRef({ times: 0, asked: 0, loaded: 0 }); // changes that never reached the page
  const ask = useCallback(async () => {
    const now = missed.current;
    const { times } = now;
    const mine = ++now.asked;
    const history = renamed.current;
    const answer = await withPages(
      await load(),
      load,
      history?.messages[0]?.number ?? oldFrom.current,
      history && Math.max(mostPages, history.messages.length),
    );
    if (answer.ok && history === renamed.current) renamed.current = undefined;
    if (answer.ok && mine === now.asked) now.loaded = times; // useAnswer skips older answers too
    return answer;
  }, [load]);
  const { channelId, threadId } = place;
  const needs = useCallback(
    (answer: H | Failure) => (answer.ok ? [channelId] : undefined),
    [channelId],
  );
  const kept = useKept(`messages/${channelId}/${threadId ?? ""}`, needs);
  const [result, setResult, reload, , since] = useAnswer<H | Failure>(
    ask,
    isProblem,
    merge,
    "messages",
    kept,
  );
  const old = since !== undefined;
  const history = result?.ok ? result : undefined;
  useEffect(() => {
    oldFrom.current = old ? history?.messages[0]?.number : undefined;
  }, [old, history]);
  const update = useCallback(
    (change: (old: H) => H) =>
      setResult((old) => (old?.ok ? change(old) : old)),
    [setResult],
  );
  const shown = useRef(history);
  useEffect(() => {
    shown.current = history;
  }, [history]);
  const reloadChannel = useCallback(
    (channelId: string) => {
      if (channelId !== place.channelId) return;
      missed.current.times++;
      reload();
    },
    [place, reload],
  );
  useEffect(
    () =>
      outbox.onSent((check) => {
        if (check) reloadChannel(check.channelId);
      }),
    [outbox, reloadChannel],
  );
  const hiddenSince = useRef<number>(undefined); // the newest message when the page was hidden, once more came
  const pending = useRef(new Set<{ id: string }>()); // changes on their way, without news about their message
  const heard = useRef<MessageNews[]>(undefined); // only while earlier messages are loading
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "members") {
          // The author, mentions and reactions can change on every loaded page.
          renamed.current = shown.current;
          reload();
        } else if (news.kind === "reload") {
          reloadChannel(place.channelId);
        } else if (news.kind === "tickets" && place.threadId) {
          // A ticket can start a follow even when its home is another channel.
          reload();
        } else if ("channelId" in news && news.channelId === place.channelId) {
          // New messages never belong to an earlier page.
          if (news.kind !== "sent") heard.current?.push(news);
          const id = news.kind === "deleted" ? news.messageId : news.message.id;
          for (const change of pending.current)
            if (change.id === id) pending.current.delete(change);
          const old = shown.current;
          if (news.kind === "deleted") {
            const row =
              document.activeElement?.closest<HTMLElement>("[data-message-id]");
            // Whoever is changing it keeps the box with their text, see useHeld.ts.
            const edits = document.activeElement?.closest("form.edit");
            if (row?.dataset.messageId === id && !edits)
              focusOn(messageNeighbor(row));
          }
          if (news.kind === "sent" && document.visibilityState === "hidden") {
            hiddenSince.current ??= news.message.number - 1;
            const since = hiddenSince.current;
            const oldest = Math.min(
              ...editsIn(outbox, place).map(({ original }) => original.number),
            );
            update((now) => onlyNewest(applyNews(now, news), since, oldest));
          } else update((now) => applyNews(now, news));
          if (old && needsReload?.(old, news)) reload();
        }
      }, reloadChannel),
    [
      live,
      outbox,
      place,
      reload,
      update,
      applyNews,
      needsReload,
      reloadChannel,
    ],
  );
  useEffect(() => {
    const seen = () => {
      if (document.visibilityState === "visible")
        hiddenSince.current = undefined;
    };
    document.addEventListener("visibilitychange", seen);
    return () => document.removeEventListener("visibilitychange", seen);
  }, []);

  const entries = useSyncExternalStore(outbox.subscribe, outbox.entries);
  const known = new Set(history?.messages.map((message) => message.id));
  const waiting = entries.filter(
    (entry) => belongsTo(entry, place) && !known.has(entry.id),
  );
  // Once the list is loaded, messages move from the outbox into it.
  useEffect(() => {
    if (!history) return;
    for (const entry of entries) {
      if (!belongsTo(entry, place)) continue;
      const { id, sent } = entry;
      const arrived = history.messages.some((message) => message.id === id);
      if (!sent && !arrived) continue;
      if (sent) update((old) => addSent(old, sent));
      outbox.arrived(id);
    }
  }, [entries, history, place, outbox, update, addSent]);

  /**
   * Asks the server for a change to a message, and shows it after a good answer. If there was
   * news about the message meanwhile, the news is newer than the answer or brings the same.
   */
  const change = useCallback(
    async function change<Answer extends { ok: boolean }>(
      messageId: string,
      ask: () => Promise<Answer>,
      make: (old: H) => H,
    ): Promise<Answer> {
      const request = { id: messageId };
      pending.current.add(request);
      try {
        const answer = await ask();
        if (answer.ok && pending.current.has(request)) update(make);
        return answer;
      } finally {
        pending.current.delete(request);
      }
    },
    [update],
  );

  const [loading, setLoading] = useState(false);
  const [problem, setProblem] = useState("");
  /** Loads the messages before the first one. "onArrival" runs just before they are drawn. */
  async function loadEarlier(onArrival: () => void) {
    if (loading || heard.current) return;
    const before = history?.messages[0]?.number;
    setLoading(true);
    setProblem("");
    const news: MessageNews[] = [];
    heard.current = news;
    const answer = await load(before);
    heard.current = undefined;
    setLoading(false);
    if (!answer.ok) {
      setProblem(answer.message);
      return;
    }
    onArrival();
    update((old) => addEarlier(old, before, answer, news));
  }

  // Check older edits against the server too. A missing row may just be on the next page.
  useEffect(() => {
    const first = history?.messages[0];
    if (!first || !history.earlier || loading || problem) return;
    if (
      editsIn(outbox, place).some(
        ({ original }) => original.number < first.number,
      )
    )
      void loadEarlier(() => {});
  });

  return {
    history,
    /** Whether messages may be missing in the middle, until loading them again has worked. */
    hasGap: () => old || missed.current.loaded < missed.current.times,
    /** Why nothing could be loaded yet. */
    failure: result && !result.ok ? result.message : undefined,
    waiting,
    entries,
    update,
    change,
    loadEarlier,
    loading,
    problem,
  };
}
