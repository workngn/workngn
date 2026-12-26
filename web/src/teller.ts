import type { Channel } from "./channels";
import type { Conversation } from "./direct";
import { type Block, type Inline, readMessage } from "./formatting";
import {
  fileNames,
  type Inbox,
  type InboxItem,
  listDownTo,
  placeOf,
  preview,
} from "./inbox";
import { whatHappened, whereIs } from "./inboxWords";
import { namedPlace } from "./menuFacts";
import { speakerOf } from "./messages";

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
  /** Shows it, and returns what takes it off the screen again. */
  show: (notice: Notice) => () => void;
  /** Gives the tab where the person looks the time to go first. */
  wait: () => Promise<void>;
};

const mostAtOnce = 3;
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
  return { ...row, id, message, kind: "mention", group: undefined };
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
      for (const [close, ids] of onScreen)
        if (!ids.some((id) => open.has(id))) takeAway(close);
      const before = told;
      const fresh = rows.filter(
        ({ id }) => before !== undefined && id > before,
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
    const rows = await listNow(mine.at(-1));
    if (stopped || !ways.isWanted()) return;
    const still = rows
      .filter((item) => mine.includes(item.id) && !ways.isLookedAt(item))
      .reverse();
    if (still.length > mostAtOnce) show(ways.manyNotice(still.length), still);
    else for (const item of still) show(ways.noticeFor(item), [item]);
  }

  async function listNow(last: string | undefined): Promise<InboxItem[]> {
    for (let attempt = 0; attempt < mostAttempts && !stopped; attempt++) {
      const page = await listDownTo(ways.list, last);
      if (page.ok) return newsIn(page.rows);
      await ways.wait();
    }
    return [];
  }

  function show(notice: Notice, items: InboxItem[]) {
    onScreen.set(
      ways.show(notice),
      items.map(({ id }) => id),
    );
  }

  function takeAway(close: () => void) {
    onScreen.delete(close);
    close();
  }

  return {
    /** The inbox has another mark, or the server has said the same one again. */
    changed(mark: string) {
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
  const title = `${speakerOf(message).name} ${whatHappened(item)}${where ? ` in ${where}` : ""}`;
  const words = message.text
    ? plain(readMessage(preview(message)))
    : fileNames(message);
  const text = words.replace(/\s+/g, " ").trim();
  const signs = [...text];
  if (signs.length <= longest) return { id, title, text, page };
  const start = signs
    .slice(0, longest - 1)
    .join("")
    .replace(/\s+\S*$/, "");
  return { id, title, text: `${start}…`, page };
}

export const manyNotice = (count: number, base: string): Notice => ({
  id: `many:${base}`,
  title: `${count} new things in your inbox`,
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

/** The words of a message without its formatting. */
function plain(blocks: Block[]): string {
  return blocks
    .map((block) => {
      if (block.kind === "text") return block.parts.map(words).join("");
      if (block.kind === "code") return block.text;
      if (block.kind === "quote") return plain(block.blocks);
      if (block.kind === "list") return block.items.map(plain).join(" ");
      return block.items
        .map(({ number, blocks }) => `${number} ${plain(blocks)}`)
        .join(" ");
    })
    .join(" ");
}

function words(part: Inline): string {
  if (typeof part === "string") return part;
  if (part.kind === "code") return part.text;
  return part.kind === "mention" ? part.typed : part.parts.map(words).join("");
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
