import { connection } from "./api/client";
import { localFormat } from "./localTime";
import type { Owner } from "./remembered";

const limit = 20; // places
/** Parts of one place have the same words before "#", such as a ticket and its runs. */
const placeOf = ({ key, owner }: Copy) =>
  [owner.accountId, owner.workspaceId, key.split("#")[0]].join(" ");
/** Whoever decides what a person can see: channels, conversations and projects, by their IDs. */
type Kind = "channels" | "direct" | "projects";
type Copy = {
  owner: Owner;
  key: string;
  needs: readonly string[]; // it goes with the first of these that the person loses
  value: unknown;
  at: number; // up to when it was right
};

/** One place of one person, such as a channel. */
export type Kept<T> = {
  find: () => { value: T; at: number } | undefined;
  /** Keeps a good answer. Any other one ends the copy. */
  keep: (value: T) => void;
  /** Says that what is kept was still right until now. */
  leave: () => void;
  drop: () => void;
  watch: (listener: () => void) => () => void;
};
export type LastSeen = ReturnType<ReturnType<typeof createLastSeen>["of"]>;

const same = (one: Owner, other: Owner) =>
  one.accountId === other.accountId && one.workspaceId === other.workspaceId;

/**
 * What this tab showed last, for when the server can't be reached. It's only in the memory of the
 * page, and "remembered" empties it together with everything else about a person.
 */
export function createLastSeen(now = Date.now, news: EventTarget = connection) {
  let copies: Copy[] = []; // the one used last is at the end
  let known: { owner: Owner; kind: Kind; ids: ReadonlySet<string> }[] = [];
  let lost: { owner: Owner; id: string }[] = [];
  let away: number | undefined; // since when nothing has answered
  news.addEventListener("lost", () => {
    away ??= now();
  });
  news.addEventListener("answered", () => {
    away = undefined;
  });
  const listeners = new Set<() => void>();
  function removeWhere(goes: (copy: Copy) => boolean) {
    const left = copies.filter((copy) => !goes(copy));
    if (left.length === copies.length) return;
    copies = left;
    for (const listener of listeners) listener();
  }

  return {
    /** Ends everything that belongs to these owners. */
    forget(isGone: (owner: Owner) => boolean) {
      known = known.filter(({ owner }) => !isGone(owner));
      lost = lost.filter(({ owner }) => !isGone(owner));
      removeWhere(({ owner }) => isGone(owner));
    },
    of: (owner: Owner) => ({
      /** The server said what the person can see now. What isn't there any more takes its copies along. */
      sees(kind: Kind, list: readonly { id: string }[]) {
        const ids = new Set(list.map(({ id }) => id));
        const before = known.find(
          (one) => one.kind === kind && same(one.owner, owner),
        );
        const gone = [...(before?.ids ?? [])].filter((id) => !ids.has(id));
        known = [
          ...known.filter((one) => one !== before),
          { owner, kind, ids },
        ];
        lost = lost
          .filter((one) => !same(one.owner, owner) || !ids.has(one.id))
          .concat(gone.map((id) => ({ owner, id })));
        removeWhere(
          (copy) =>
            same(copy.owner, owner) &&
            copy.needs.some((id) => gone.includes(id)),
        );
      },
      /** "needs" says who decides about an answer, or nothing if it isn't a good one. */
      place<T>(
        key: string,
        needs: (value: T) => readonly string[] | undefined,
      ): Kept<T> {
        const isMine = (copy: Copy) =>
          copy.key === key && same(copy.owner, owner);
        const drop = () => removeWhere(isMine);
        return {
          find() {
            const copy = copies.find(isMine);
            if (!copy) return undefined;
            copies = [...copies.filter((one) => one !== copy), copy];
            return { value: copy.value as T, at: copy.at };
          },
          keep(value) {
            const ids = needs(value);
            const isLost = (id: string) =>
              lost.some((one) => one.id === id && same(one.owner, owner));
            // An answer can come after the news that the person lost the channel.
            if (!ids || ids.some(isLost)) return drop();
            const copy = { owner, key, needs: ids, value, at: away ?? now() };
            copies = [...copies.filter((one) => !isMine(one)), copy];
            const newest = new Set(copies.map(placeOf).reverse());
            const stay = new Set([...newest].slice(0, limit));
            copies = copies.filter((one) => stay.has(placeOf(one)));
          },
          leave() {
            copies = copies.map((copy) =>
              isMine(copy) ? { ...copy, at: away ?? now() } : copy,
            );
          },
          drop,
          watch(listener) {
            listeners.add(listener);
            return () => {
              listeners.delete(listener);
            };
          },
        };
      },
    }),
  };
}

// What stands on the page from memory now, and since when it may be old. The frame says so once for all of it.
const shown = new Set<{ at: number }>();
const watchers = new Set<() => void>();
const tell = () => {
  for (const watcher of watchers) watcher();
};

export function markOld(at: number) {
  const mark = { at };
  shown.add(mark);
  tell();
  return () => {
    shown.delete(mark);
    tell();
  };
}

export function watchOld(watcher: () => void) {
  watchers.add(watcher);
  return () => {
    watchers.delete(watcher);
  };
}

export const oldSince = () =>
  shown.size > 0 ? Math.min(...[...shown].map(({ at }) => at)) : undefined;

/** Such as "The server can't be reached. What you see is from 08:23 and may be old." */
export function oldText(at: number, today = new Date(), locale?: string) {
  const day = new Date(at);
  const style =
    day.toDateString() === today.toDateString() ? "time" : "history";
  const time = localFormat(style, locale).format(day);
  return `The server can't be reached. What you see is from ${time} and may be old. This page keeps trying.`;
}
