import { type Inbox, type InboxItem, listDownTo } from "./inbox";
import type { Notice } from "./teller";

const minute = 60_000;

type Ways = {
  list: Inbox["list"];
  /** Undefined while the page doesn't know the person's choice, such as after a lost connection. */
  isWanted: () => boolean | undefined;
  isLookedAt: (item: InboxItem) => boolean;
  manyNotice: (count: number) => Notice;
  /** Asks the app to show it. True if there were too many in this minute. */
  show: (notice: Notice) => Promise<boolean>;
};

/**
 * The desktop app shows only a few notifications in a minute, for all workspaces together. What it leaves out
 * comes a minute later as one that says how many things still wait.
 */
export function createHeld(ways: Ways) {
  const held = new Set<string>(); // the items of the inbox that nobody was told about
  let timer: ReturnType<typeof setTimeout> | undefined;
  let stopped = false;

  /** "ids" are the items that it is about. */
  async function show(notice: Notice, ids: string[]) {
    const tooMany = await ways.show(notice);
    if (stopped) return;
    for (const id of ids)
      if (tooMany) held.add(id);
      else held.delete(id);
    if (tooMany) later();
  }

  function later() {
    timer ??= setTimeout(again, minute);
  }

  async function again() {
    timer = undefined;
    if (ways.isWanted() === false) held.clear();
    if (held.size === 0) return;
    const page = await listDownTo(ways.list, [...held].sort()[0]);
    if (stopped) return;
    const wanted = ways.isWanted();
    if (!page.ok || wanted === undefined) return later();
    // What was read or done meanwhile isn't there any more. A thread's row can stand for a mention in it.
    const still = page.rows
      .filter((row) => !ways.isLookedAt(row))
      .flatMap((row) => [row.id, row.group?.mention?.id ?? row.id])
      .filter((id) => held.has(id));
    held.clear();
    const ids = [...new Set(still)];
    if (ids.length > 0 && wanted) await show(ways.manyNotice(ids.length), ids);
  }

  return {
    show,
    stop() {
      stopped = true;
      clearTimeout(timer);
    },
  };
}
