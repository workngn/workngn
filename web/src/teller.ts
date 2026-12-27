import type { Channel } from "./channels";
import type { Conversation } from "./direct";
import { type Inbox, type InboxItem, listDownTo, placeOf } from "./inbox";
import { whatHappened, whereIs } from "./inboxWords";
import { namedPlace } from "./menuFacts";
import { speakerOf } from "./messages";
import { messageWords } from "./messageWords";
import { nameInList } from "./people";

/** A system notification: short, without formatting, and with the page that a click opens. */
export type Notice = { id: string; title: string; text: string; page: string };

type Ways = {
  list: Inbox["list"];
  /** Whether the person wants notifications now, and the browser allows them. */
  isWanted: () => boolean;
  isLookedAt: (item: InboxItem) => boolean;
  /** Whether an item is in a conversation. A reply there is for the person, like a direct message. */
  isDirect: (item: InboxItem) => boolean;
  noticeFor: (item: InboxItem) => Notice;
  manyNotice: (count: number) => Notice;
  /** Takes these items for this tab, and returns the ones that no other tab had taken. */
  claim: (ids: string[]) => Promise<string[]>;
  /** Shows it, and returns what takes it off the screen again. "ids" are the items that it is about. */
  show: (notice: Notice, ids: string[]) => () => void;
  /** Gives the tab where the person looks the time to go first. */
  wait: () => Promise<void>;
};

const mostAtOnce = 3;
const isRun = (item: InboxItem) =>
  item.kind === "run_ended" || item.kind === "run_asks";
const mostAttempts = 3;
const quiet = [
  "reply",
  "message",
  "run_accepted",
  "ticket_finished",
  "channel_removed",
  "agent_sharing",
]; // they reach the inbox only

/**
 * What a row tells. The newest reply stands for its thread in the list. In a channel it says nothing by
 * itself, but a mention above it still waits, and still has to be told.
 */
function toldBy(row: InboxItem, isQuiet: (item: InboxItem) => boolean) {
  const { mention } = row.group ?? {};
  if (!mention || !isQuiet(row)) return row;
  const { id, message } = mention;
  return {
    ...row,
    id,
    message,
    createdAt: message.sentAt,
    kind: "mention",
    group: undefined,
  };
}

/**
 * Decides what deserves a notification: every new item of the inbox, except replies in the threads of
 * channels, the other messages of a channel, accepted work, finished tickets, lost channels, and agents that
 * somebody shared or took back. The table in docs/features.md says so.
 * The inbox already follows who can see what, mentions and the choices for each channel. What is
 * there when the page starts isn't new.
 */
export function createTeller(ways: Ways) {
  let told: string | undefined; // the newest item that was there. The IDs grow with time
  let wanted: string | undefined; // the newest mark of the inbox
  let seen: string | undefined; // the mark for which the list was loaded
  let pausedUntil: string | undefined;
  let busy = false;
  let stopped = false;
  const isQuiet = (item: InboxItem) =>
    quiet.includes(item.kind) &&
    !(item.kind === "reply" && ways.isDirect(item));
  const newsIn = (rows: InboxItem[]) => rows.map((row) => toldBy(row, isQuiet));
  const onScreen = new Map<() => void, string[]>(); // the items that each one is about

  async function catchUp() {
    busy = true;
    let failures = 0;
    while (seen !== wanted && !stopped && failures < mostAttempts) {
      const mark = wanted;
      // An older notification can still be open below the newest page.
      let last = told;
      for (const ids of onScreen.values())
        for (const id of ids) if (last === undefined || id < last) last = id;
      const page = await listDownTo(ways.list, last);
      if (!page.ok) {
        failures++;
        await ways.wait();
        continue;
      }
      seen = mark;
      // Items go when they're read or done, and when the person loses the channel.
      const rows = newsIn(page.rows);
      const open = new Set(rows.map(({ id }) => id));
      // One about several goes with the first of them: its number would be wrong, and the person has been there.
      for (const [close, ids] of onScreen)
        if (!ids.every((id) => open.has(id))) takeAway(close);
      const before = told;
      // A sleeping tab can first learn about last night's items after the pause.
      const end = pausedUntil && Date.parse(pausedUntil);
      const fresh = rows.filter(
        ({ id, createdAt }) =>
          before !== undefined &&
          id > before &&
          (!end || Date.parse(createdAt) >= end),
      );
      // The IDs are text. An empty one comes before all others.
      told = [told ?? "", ...page.rows.map(({ id }) => id)].sort().at(-1);
      tell(fresh.filter((item) => !isQuiet(item)));
    }
    busy = false;
  }

  async function tell(items: InboxItem[]) {
    if (items.length === 0 || !ways.isWanted()) return;
    const claimLookedAt = () =>
      ways.claim(items.filter(ways.isLookedAt).map(({ id }) => id));
    await claimLookedAt();
    await ways.wait();
    if (stopped || !ways.isWanted()) return;
    await claimLookedAt(); // they may have gone there meanwhile
    const mine = await ways.claim(items.map(({ id }) => id));
    if (mine.length === 0) return;
    // Someone may have lost a channel or signed out, or a message changed. So the server is asked
    // once more, and nothing else happens between its answer and the notification.
    let rows: InboxItem[] = [];
    let failures = 0;
    while (!stopped && failures < mostAttempts) {
      const mark = wanted;
      const shown = Array.from(onScreen.values()).flat();
      const [last] = [...mine, ...shown].sort();
      const page = await listDownTo(ways.list, last);
      // Another device may have cleared the item while this reply was in flight. That isn't a failure:
      // in a busy hour, the notification would be lost.
      if (mark !== wanted) continue;
      if (page.ok) {
        rows = newsIn(page.rows);
        break;
      }
      failures++;
      await ways.wait();
    }
    if (stopped || !ways.isWanted()) return;
    const still = rows
      .filter((item) => mine.includes(item.id) && !ways.isLookedAt(item))
      .reverse();
    // Agents finish one after another in the night. More than three of them become one notification.
    const active = new Set(rows.filter(isRun).map((item) => item.id));
    const earlier = [...onScreen].filter(([, ids]) =>
      ids.every((id) => active.has(id)),
    );
    const old = earlier.flatMap(([, ids]) => ids);
    const runs = still.filter(isRun);
    const combine = runs.length > 0 && old.length + runs.length > mostAtOnce;
    const group = still.length > mostAtOnce ? still : combine ? runs : [];
    if (group.length) {
      const ids = group.map((item) => item.id);
      if (combine) {
        for (const [close] of earlier) takeAway(close);
        ids.push(...old);
      }
      show(ways.manyNotice(ids.length), ids);
    }
    for (const item of still)
      if (!group.includes(item)) show(ways.noticeFor(item), [item.id]);
  }

  function show(notice: Notice, ids: string[]) {
    onScreen.set(ways.show(notice, ids), ids);
  }

  function takeAway(close: () => void) {
    onScreen.delete(close);
    close();
  }

  return {
    /** The inbox has another mark, or the server has said the same one again. */
    changed(mark: string, until?: string) {
      pausedUntil = until;
      wanted = mark;
      if (!busy && !stopped) catchUp();
    },
    stop() {
      stopped = true;
      for (const close of onScreen.keys()) takeAway(close);
    },
  };
}

const longest = 200;

export function noticeFor(
  item: InboxItem,
  base: string,
  channels: Channel[],
  conversations: Conversation[],
): Notice {
  const { id, message } = item;
  // A notification can outlive its run. Links in the thread still name a specific run.
  const place = placeOf(item) ?? "inbox";
  const page = `${base}/${place.replace(/#run-\d+$/, "#current-run")}`;
  if (!message) return { id, title: whatHappened(item), text: "", page };
  const where = whereIs(item, channels, conversations);
  const title = `${nameInList(speakerOf(message).name)} ${whatHappened(item)}${where ? ` in ${where}` : ""}`;
  return { id, title, text: messageWords(message, { longest }), page };
}

export const manyNotice = (count: number, base: string): Notice => ({
  id: `many:${base}`,
  title: `${count} new ${count === 1 ? "thing" : "things"} in your inbox`,
  text: "",
  page: `${base}/inbox`,
});

/** For people who don't want others to read along on their screen. */
export const withoutText = (notice: Notice): Notice => ({
  ...notice,
  title: "New message in Workngn",
  text: "",
});

/** Names the workspace for someone who is in several, unless others may read along. */
export function workspaceNotice(
  notice: Notice,
  name: string | undefined,
  hideText: boolean,
): Notice {
  if (hideText)
    return notice.id.startsWith("many:") ? notice : withoutText(notice);
  return { ...notice, title: namedPlace(notice.title, name) };
}

/** Whether an item is on the page with this path, so that the person sees it there. */
export function isAt(path: string, base: string, item: InboxItem): boolean {
  const { channelId, message } = item;
  const [page] = placeOf(item)?.split("#") ?? []; // a run is a part of its ticket's page
  if (path === `${base}/inbox` || path === `${base}/${page}`) return true;
  if (!channelId || !message) return false;
  const channel = `${base}/c/${channelId}`;
  if (message.threadId && !message.alsoInChannel)
    return path === `${channel}/t/${message.threadId}`;
  return path === channel || path.startsWith(`${channel}/`);
}
