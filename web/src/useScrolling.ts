import { Component, useEffect, useLayoutEffect, useRef } from "react";
import { flushSync } from "react-dom";

const page = globalThis.document?.documentElement; // the tests of single parts have none

/**
 * What the keyboard is in while someone reads with it. A click on a button doesn't count, and neither
 * does a field, because browsers show its focus after a click too.
 */
export const readByKeyboard = ":focus-visible:not(textarea, input)";

/** Even at the end, someone can be reading a message with the keyboard. */
function reading(box: HTMLElement) {
  const list = box === page ? ".channel .history" : ".history";
  // Behind a large picture, the place stays as it was, also with a mouse or a finger.
  return box.querySelector(
    `${list} ${readByKeyboard}, dialog.w-picture-view[open]`,
  );
}

/**
 * Opens a list at its newest message, and follows new ones if the person is at the end or
 * wrote them. A message grows when it can't be sent, so it follows that too, if the person is
 * at the end. The function it returns keeps the view still while earlier messages are added.
 * "box" is the part that scrolls, if it isn't the whole page. When it gets lower, because
 * something opens above it, whoever is at the end stays there. So do they when what is below the
 * messages grows, such as a question over the box to write in, and when somebody turns a phone.
 */
export function useScrolling(
  newest: string | undefined,
  mine: boolean,
  unsent: number,
  box: HTMLElement = page,
) {
  const atEnd = useRef(true);
  const fromEnd = useRef<number>(undefined);

  useEffect(() => {
    const look = () => {
      atEnd.current = isAtEnd(box);
    };
    const target = box === page ? window : box;
    target.addEventListener("scroll", look, { passive: true });
    return () => target.removeEventListener("scroll", look);
  }, [box]);

  useEffect(() => {
    const toEnd = () => {
      if (atEnd.current) box.scrollTo(0, box.scrollHeight);
    };
    if (box === page) {
      // Not innerHeight: the bars of a phone's browser change it while a finger scrolls.
      const size = () => `${box.clientWidth} ${box.clientHeight}`;
      let before = size();
      const turned = () => {
        if (size() === before) return;
        before = size();
        toEnd();
      };
      window.addEventListener("resize", turned);
      return () => window.removeEventListener("resize", turned);
    }
    const watch = new ResizeObserver(toEnd);
    watch.observe(box);
    return () => watch.disconnect();
  }, [box]);

  const loaded = newest !== undefined; // the part below comes together with the messages
  useEffect(() => {
    const below = box.querySelector<HTMLElement>(
      box === page ? ".channel .below" : ".below",
    );
    if (!loaded || !below) return;
    let height = below.offsetHeight;
    const watch = new ResizeObserver(() => {
      const grown = below.offsetHeight - height;
      height = below.offsetHeight;
      // Messages can come at the same moment. Whoever hasn't seen them isn't at the end.
      if (grown > 0 && isAtEnd(box, grown) && !reading(box))
        box.scrollTo(0, box.scrollHeight);
    });
    watch.observe(below);
    return () => watch.disconnect();
  }, [box, loaded]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: only a new last message counts
  useLayoutEffect(() => {
    if (newest && (mine || (atEnd.current && !reading(box))))
      box.scrollTo(0, box.scrollHeight);
  }, [newest]);

  useLayoutEffect(() => {
    if (unsent > 0 && atEnd.current) box.scrollTo(0, box.scrollHeight);
  }, [unsent, box]);

  useLayoutEffect(() => {
    if (fromEnd.current === undefined) return;
    box.scrollTo(0, box.scrollHeight - fromEnd.current);
    fromEnd.current = undefined;
  });

  return () => {
    fromEnd.current = box.scrollHeight - box.scrollTop;
  };
}

type StillProps = {
  /** What the list shows. It is another object whenever something may have moved. */
  content: unknown;
  /** The thread beside the list. The list gets narrower or wider when it opens or closes. */
  beside?: string | undefined;
  /** The line above the new messages, and the buttons below. They come and go too. */
  marks?: string;
  /** The tickets and questions in the messages. They come a moment later, and change by themselves. */
  cards?: unknown;
  /** The part that scrolls, if it isn't the whole page. */
  box?: HTMLElement | undefined;
};
type View = {
  atEnd: boolean;
  fromEnd: number;
  rows: { row: Element; top: number }[];
};

/**
 * Keeps the text that somebody reads in its place when messages change, come or go. It is a
 * class because only a class can measure just before React changes the page. A new message can
 * still take the person to the end, because useScrolling comes after this.
 */
export class StillView extends Component<StillProps> {
  override getSnapshotBeforeUpdate(old: StillProps): View | null {
    const { content, beside, marks, cards, box = page } = this.props;
    if (
      old.content === content &&
      old.beside === beside &&
      old.marks === marks &&
      old.cards === cards
    )
      return null;
    const fromEnd = box.scrollHeight - box.scrollTop;
    return { atEnd: isAtEnd(box), fromEnd, rows: rowsInView(box) };
  }
  override componentDidUpdate(old: StillProps, _: unknown, view: View | null) {
    const { content, beside, marks, cards, box = page } = this.props;
    if (!view) return;
    if (view.atEnd && old.beside !== beside) {
      box.scrollTo(0, box.scrollHeight);
      return;
    }
    // At the end, the newest message is the one to keep in view, clear of the buttons.
    const others = old.marks !== marks || old.cards !== cards;
    if (view.atEnd && old.content === content && others && !reading(box)) {
      box.scrollTo(0, box.scrollHeight - view.fromEnd);
      return;
    }
    const kept = view.rows.find(({ row }) => row.isConnected);
    if (kept) box.scrollBy(0, kept.row.getBoundingClientRect().top - kept.top);
  }
  override render() {
    return null;
  }
}

/** The messages from the one that somebody probably reads, and where they are. */
function rowsInView(box: HTMLElement) {
  const list = box === page ? ".channel .message" : ".message";
  const all = [...box.querySelectorAll(list)].map((row) => {
    const { top, bottom } = row.getBoundingClientRect();
    return { row, top, bottom };
  });
  // The name of the channel covers the first pixels.
  const name = box === page && box.querySelector(".channel > header");
  const start = name
    ? name.getBoundingClientRect().bottom
    : box.getBoundingClientRect().top;
  const middle = (start + window.innerHeight) / 2;
  // The first one that starts in view, unless the one before it fills half of the view.
  const first = all.findIndex(
    ({ top, bottom }) => top > start || bottom > middle,
  );
  return first === -1 ? [] : all.slice(first);
}

/**
 * Changes the page at once, and keeps the message with "target" in its place. If the target is in
 * no message, it keeps the first message in view.
 */
export function keepStill(target: EventTarget | null, change: () => void) {
  const element = target instanceof Element ? target : null;
  const box = boxOf(element);
  const row = element?.closest(".message") ?? rowsInView(box)[0]?.row;
  const top = row?.getBoundingClientRect().top ?? 0;
  flushSync(change);
  if (row?.isConnected) box.scrollBy(0, row.getBoundingClientRect().top - top);
}

/** Scrolls only as far as needed, so that the box to write in doesn't cover something. */
export function showAboveBox(part: Element) {
  const box = boxOf(part);
  const below = box.querySelector(".below")?.getBoundingClientRect().top;
  const { bottom } = part.getBoundingClientRect();
  const covered = bottom - (below ?? window.innerHeight);
  if (covered > 0) box.scrollBy(0, Math.ceil(covered));
}

/** The part that scrolls: the body of the panel that something is in, or else the page. */
const boxOf = (element: Element | null) =>
  element?.closest<HTMLElement>(".w-panel-body") ?? page;

/** Whether the end of a list is in view, or almost. Or was, before the page grew by "grown". */
export function isAtEnd(box: HTMLElement = page, grown = 0) {
  // On a phone, the bars of the browser come and go, and only innerHeight follows them.
  const height = box === page ? window.innerHeight : box.clientHeight;
  return box.scrollHeight - height - box.scrollTop < 80 + grown;
}
