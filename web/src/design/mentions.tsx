import {
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
  useId,
  useState,
} from "react";
import {
  type Choosable,
  NameList,
  nameId,
  nameOf,
  namesThatFit,
} from "./parts";

/** The name somebody is typing after "@", if the place to type is right behind one. */
export function mentionAt(
  text: string,
  caret: number,
): { start: number; word: string } | undefined {
  // An "@" inside a word, as in an email address, starts nothing.
  const found = /(?:^|\s)@([^\s@]{0,40})$/.exec(text.slice(0, caret));
  if (!found) return undefined;
  const word = found[1] ?? "";
  return { start: caret - word.length - 1, word };
}

/**
 * The list of names that opens above a box to write in while somebody types "@". The text
 * and the focus stay in the box. The arrow keys walk the list, Enter and Tab choose, and
 * Escape closes only the list. A screen reader hears how many names fit.
 *
 * Put "list" and the box into one element with the class "w-people-place", spread
 * "fieldProps" on the box, and let "onKeyDown" see each key first: if it answers true,
 * the key was for the list.
 */
export function useMentionList(options: {
  field: RefObject<HTMLTextAreaElement | null>;
  /** Everybody who can be named. The list shows those that fit what is typed. */
  people: Choosable[];
  /** What goes into the text for somebody. "@" and the name, if nothing is said. */
  write?: (one: Choosable) => string;
  /** Hears the typed name, for a page that loads the people while somebody types. */
  onType?: (word: string) => void;
  label?: string;
}) {
  const { field, people } = options;
  const id = useId();
  const [typing, setTyping] = useState<{ start: number; word: string }>();
  const [closed, setClosed] = useState<number>(); // where Escape closed it
  const [at, setAt] = useState(0);

  const found =
    typing && typing.start !== closed ? namesThatFit(people, typing.word) : [];
  const active = found[Math.min(at, found.length - 1)];

  function look() {
    const box = field.current;
    const now = box ? mentionAt(box.value, box.selectionStart) : undefined;
    if (now?.start !== typing?.start || now?.word !== typing?.word) {
      setTyping(now);
      setAt(0);
      if (now) options.onType?.(now.word);
    }
    if (!now) setClosed(undefined);
  }
  function pick(one: Choosable) {
    const box = field.current;
    if (!box || !typing) return;
    const name = options.write?.(one) ?? `@${one.name}`;
    box.setRangeText(`${name} `, typing.start, box.selectionStart, "end");
    // Tells the page that the text changed, as if it was typed.
    box.dispatchEvent(new Event("input", { bubbles: true }));
    setTyping(undefined);
  }
  /** Answers true if the key was for the list. */
  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>): boolean {
    if (!active || event.nativeEvent.isComposing || event.keyCode === 229)
      return false;
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (step) {
      const here = Math.min(at, found.length - 1);
      setAt((here + step + found.length) % found.length);
    } else if (event.key === "Enter" || event.key === "Tab") {
      if (event.shiftKey) return false;
      pick(active);
    } else if (event.key === "Escape") {
      // Only the list closes, not what the box is in.
      setClosed(typing?.start);
    } else {
      return false;
    }
    event.preventDefault();
    return true;
  }

  const label = options.label ?? "People to mention";
  const list: ReactNode = (
    <>
      {active && (
        <NameList
          id={id}
          label={label}
          people={found}
          active={active}
          onPick={pick}
          above
        />
      )}
      <p className="w-hidden-text" role="status">
        {active &&
          `${found.length} to choose from. Enter chooses ${nameOf(active)}.`}
      </p>
    </>
  );
  const fieldProps = {
    "aria-autocomplete": "list" as const,
    "aria-controls": active ? id : undefined,
    "aria-activedescendant": active ? nameId(id, active) : undefined,
    onSelect: look,
    onInput: look,
    onBlur: () => setTyping(undefined),
  };
  return { list, fieldProps, onKeyDown, open: Boolean(active) };
}
