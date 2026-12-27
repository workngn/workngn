import {
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { Button, Buttons } from "./design";
import { focusOn } from "./focus";
import type { History, Place } from "./messages";
import { hint } from "./shortcuts";
import {
  findPlace,
  firstNew,
  isNew,
  readUpTo,
  type Unread,
  type UnreadPlace,
} from "./unread";
import { isAtEnd } from "./useScrolling";

const grace = 1000; // milliseconds in which a list that just opened may still jump
const mostToOpen = 500; // messages that a channel loads by itself to reach the first new one

type Options = {
  unread: Unread;
  place: Place;
  me: string; // the ID of the person who reads
  history: History | undefined;
  linked?: boolean; // a link to a particular reply takes precedence
  /** Whether messages may be missing in the middle. Nothing is read until they are there. */
  hasGap: () => boolean;
  loading: boolean; // whether earlier messages are on their way
  problem: string; // why they didn't come
  loadEarlier: () => void;
  /** The part that scrolls, if it isn't the whole page. */
  box?: HTMLElement | undefined;
};

/**
 * Marks messages as read while the person sees them, and opens a list where the new ones start.
 * It needs the list's element. Call it after useScrolling, because it has the last word on
 * where the list opens.
 */
export function useReading(options: Options) {
  const { unread, place, me, history, loading, problem, box } = options;
  const { places } = useSyncExternalStore(unread.subscribe, unread.current);
  const list = useRef<HTMLOListElement>(null);
  /** The line stays until the person leaves, or until something is new after they read all. */
  const [newFrom, setNewFrom] = useState<number>();
  const [away, setAway] = useState(false); // whether the first new message is out of view
  const [far, setFar] = useState(false); // whether the newest message is far below
  const [jump, setJump] = useState<{ focus: boolean }>();
  const [seeking, setSeeking] = useState(false);
  const opened = useRef(false);
  const paging = useRef(false);
  const shownAt = useRef<number>(undefined); // when the messages were first there
  const readAll = useRef(true);
  const seen = useRef(new Set<number>());

  function jumpTo(number: number | undefined, focus: boolean) {
    setNewFrom(number);
    setJump({ focus });
  }

  useLayoutEffect(() => {
    const line = jump && list.current?.querySelector<HTMLElement>(".new-line");
    if (!line) return;
    // Clear of the channel's name, which stays on top and can take several lines on a phone.
    const name = line.closest(".channel")?.querySelector(":scope > header");
    if (name)
      line.style.scrollMarginTop = `calc(${name.clientHeight}px + var(--w-gap))`;
    line.scrollIntoView({ block: "start" });
    if (jump.focus) focusOn(line);
  }, [jump]);

  function look() {
    if (!list.current || !history) return;
    shownAt.current ??= performance.now();
    if (!unread.current().known || options.hasGap()) return;
    let now = findPlace(unread.current().places, place);
    if (!opened.current) {
      const first = now && firstNew(history, now, me);
      if (first && first.number === undefined) return; // it's on its way
      // Only start while the unread mark is fresh. Stop if the reader moved.
      const early =
        paging.current || performance.now() - shownAt.current < grace;
      const canJump = early && !options.linked && isAtEnd(box);
      const tooMany = !place.threadId && history.messages.length >= mostToOpen;
      if (first?.missing && canJump && !problem && !tooMany) {
        paging.current = true;
        if (!loading) options.loadEarlier();
        return;
      }
      opened.current = true;
      if (first) {
        readAll.current = false;
        if (!first.missing && canJump) return jumpTo(first.number, false); // then it looks again
        setNewFrom(first.number);
      }
    }
    // Deleting the first loaded row can leave the line outside the page.
    if (
      now &&
      newFrom !== undefined &&
      now.readTo < newFrom &&
      now.first > newFrom
    )
      setNewFrom(now.first);
    const view = viewOf(list.current, history);
    // The buttons cover a part of the list. So first they come or go, and only then something
    // counts as read. After that, this runs again.
    const needed = needsButtons(now, view);
    const isFar = !!now && !place.threadId && isFarFromEnd(box);
    if (needed !== away || isFar !== far) {
      setAway(needed);
      setFar(isFar);
      return;
    }
    if (now && view && isWatched()) {
      seen.current = seenIn(view.shows, now);
      unread.read(place, readUpTo(history, now, me, seen.current));
      now = findPlace(unread.current().places, place);
    }
    if (!now) {
      readAll.current = true;
      return;
    }
    const first = firstNew(history, now, me);
    // Keep the line under the keyboard while someone reads from it.
    if (
      readAll.current &&
      first.number !== undefined &&
      !list.current.querySelector(".new-line:focus")
    ) {
      readAll.current = false;
      setNewFrom(first.number);
    }
  }

  /** What the person has seen, together with what ends in view now. */
  function seenIn(shows: Shows, now: UnreadPlace) {
    const numbers = new Set(seen.current);
    history?.messages.forEach(({ number }, i) => {
      if (number > now.readTo && shows(i, "end")) numbers.add(number);
    });
    return numbers;
  }

  /**
   * Whether the first new message is out of view, once what is in view was read. It looks at
   * the list as it is without the buttons. Otherwise they could cover a message, leave
   * because of that, and come back at once.
   * Close to the end, nobody needs them for a message just below. They would even make the page
   * scroll, so that it comes into view and they leave, without end.
   */
  function needsButtons(now?: UnreadPlace, view?: View) {
    if (!history || !now) return false;
    const numbers =
      view && isWatched() ? seenIn(view.showsWithoutBar, now) : seen.current;
    const readTo = readUpTo(history, now, me, numbers);
    const first = firstNew(history, { ...now, readTo }, me);
    const row = history.messages.findIndex(
      (one) => one.number === first.number,
    );
    if (first.missing) return true;
    if (row < 0 || !view || view.showsWithoutBar(row)) return false;
    return !(isAtEnd(box) && view.isBelow(row));
  }

  const latest = useRef(look);
  useLayoutEffect(() => {
    latest.current = look;
    // After every change, because each can bring something into view. Coming back to this tab
    // or window is one too: useMessages then loads the messages again.
    look();
  });
  useEffect(() => {
    const again = () => latest.current();
    const target = box ?? window;
    target.addEventListener("scroll", again, { passive: true });
    window.addEventListener("resize", again);
    return () => {
      target.removeEventListener("scroll", again);
      window.removeEventListener("resize", again);
    };
  }, [box]);

  function goToFirst() {
    const now = findPlace(unread.current().places, place);
    const first = now && history && firstNew(history, now, me);
    if (first?.missing) {
      setSeeking(true);
      options.loadEarlier();
      return;
    }
    setSeeking(false);
    if (first) jumpTo(first.number, true);
  }
  // Loads page after page, until the first new message is there.
  useEffect(() => {
    if (!seeking || loading) return;
    if (problem) setSeeking(false);
    else goToFirst();
  });

  function markAllRead() {
    const now = findPlace(places, place);
    if (now) unread.read(place, now.newest);
    // The button is gone now, so the focus needs another place.
    const area = list.current?.closest(".channel, .thread");
    focusOn(area?.querySelector<HTMLElement>("h1, h2"));
  }

  const readFromKeyboard = useEffectEvent((event: Event) => {
    const now = findPlace(places, place);
    if (!now) return;
    event.preventDefault();
    // The keyboard stays in the box to write in. Only from these buttons it has to go on.
    if (document.activeElement?.closest(".new-bar")) markAllRead();
    else unread.read(place, now.newest);
  });
  useEffect(() => {
    if (place.threadId) return;
    window.addEventListener("mark-conversation-read", readFromKeyboard);
    return () =>
      window.removeEventListener("mark-conversation-read", readFromKeyboard);
  }, [place.threadId]);

  function goToLatest() {
    setSeeking(false);
    const area = box ?? document.documentElement;
    area.scrollTo(0, area.scrollHeight);
    const rows =
      list.current?.querySelectorAll<HTMLElement>(":scope > .message");
    focusOn(rows?.[rows.length - 1]);
  }

  // The unread mark and messages arrive separately. Never give a partial total.
  const here = far && findPlace(places, place);
  const count =
    here &&
    history &&
    !options.hasGap() &&
    !firstNew(history, here, me).missing &&
    history.messages.some(({ number }) => number === here.newest)
      ? history.messages.filter(isNew(here, me)).filter(isWritten).length
      : undefined;
  const bar = (away || far) && (
    <div className="new-bar">
      <Buttons>
        {away && (
          <Button aria-disabled={seeking} onClick={goToFirst}>
            Go to new messages
          </Button>
        )}
        {far && (
          <Button onClick={goToLatest}>
            {count ? `Go to newest (${count})` : "Go to newest"}
          </Button>
        )}
        {away && (
          <Button
            {...(!place.threadId && hint("read", "Mark channel as read"))}
            onClick={markAllRead}
          >
            Mark {place.threadId ? "thread" : "channel"} as read
          </Button>
        )}
      </Buttons>
    </div>
  );
  const newInThreads = useMemo(
    () => new Set(places.map((one) => one.threadId)),
    [places],
  );
  const marks = `${newFrom} ${away} ${far}`; // for StillView
  return { list, newFrom, bar, marks, newInThreads };
}

/** Not a line that the product wrote itself, such as "Bo joined". */
const isWritten = ({ notice, answer }: History["messages"][number]) =>
  !notice || answer !== undefined;

/**
 * Whether more than a whole screen is below. Closer to the end nobody needs a button for the way,
 * and the list would jump when it comes and goes there.
 */
function isFarFromEnd(box = document.documentElement) {
  const below = box.scrollHeight - box.scrollTop - box.clientHeight;
  return below > box.clientHeight;
}

/** Whether the person can be looking: the tab is open, and its window has the focus. */
export const isWatched = () =>
  document.visibilityState === "visible" && document.hasFocus();

/** Whether a message is in view, or its end. A long one can be higher than the screen. */
type Shows = (index: number, part?: "end") => boolean;
type View = {
  shows: Shows;
  showsWithoutBar: Shows;
  isBelow: (index: number) => boolean;
};

/** The part of a list that people can see, between the name on top and the box to write in. */
function viewOf(list: HTMLElement, history: History): View | undefined {
  // On a phone, a thread covers its channel.
  if (getComputedStyle(list).visibility !== "visible") return undefined;
  const area = list.closest(".channel, .thread");
  // In a thread, the body of the side panel scrolls, and holds the box to write in.
  const body = area?.querySelector(":scope > .w-panel-body");
  const edge = (part: string) =>
    (body ?? area)?.querySelector(`:scope > ${part}`)?.getBoundingClientRect();
  const top = Math.max(
    0,
    body?.getBoundingClientRect().top ?? edge("header")?.bottom ?? 0,
  );
  // An edit can keep a deleted row between two messages. It counts for neither.
  const shown = list.querySelectorAll<HTMLElement>(":scope > .message");
  let rows: ArrayLike<HTMLElement | undefined> = shown;
  if (shown.length !== history.messages.length) {
    const byId = new Map([...shown].map((row) => [row.dataset.messageId, row]));
    rows = history.messages.map(({ id }) => byId.get(id));
  }
  const until = (end: number | undefined): Shows => {
    const bottom = Math.min(window.innerHeight, end ?? Infinity);
    return (index, part) => {
      const row = rows[index]?.getBoundingClientRect();
      if (!row) return false;
      const ends = row.bottom > top && row.bottom <= bottom + 1;
      return ends || (!part && row.top < bottom && row.bottom > top);
    };
  };
  return {
    isBelow: (index) => (rows[index]?.getBoundingClientRect().top ?? 0) > top,
    shows: until(edge(".below")?.top),
    showsWithoutBar: until(
      edge(".below > .new-bar")?.bottom ?? edge(".below")?.top,
    ),
  };
}
