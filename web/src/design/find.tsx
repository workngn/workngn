import { type ReactNode, type Ref, useEffect, useRef, useState } from "react";
import { count, numberText } from "../numbers";
import { Button, Field, forSearch } from "./parts";

/** From this many rows on, a list has a field to search it. */
export const rowsToSearch = 10;

/** Whether a text holds every word that was typed. Their order, capitals and accents don't matter. */
export function holdsWords(text: string, typed: string) {
  const plain = forSearch(text);
  return forSearch(typed)
    .split(/\s+/)
    .every((word) => plain.includes(word));
}

/** What a list calls its rows: one of them, and several. */
export type RowWords = readonly [one: string, many: string];

/** The line below the filters of a list. "all" is how many rows there are without them. */
export function foundWords(
  shown: number,
  [one, many]: RowWords,
  filtered: boolean,
  all?: number,
) {
  if (shown === 0) return filtered ? `No ${many} found.` : "";
  if (filtered && all !== undefined)
    return `${numberText(shown)} of ${count(all, one, many)}`;
  return count(shown, one, many);
}

/**
 * The search field of a list, and one line that says how many rows there are. The way back to all of
 * them is in that line too, which keeps its height, so the list below stays where it is.
 */
export function FindRows(props: {
  /** Such as "Find a skill". */
  label: string;
  field?: Ref<HTMLInputElement>;
  value: string;
  onType: (value: string) => void;
  count: number;
  all?: number;
  words: RowWords;
  /** Shows every row again. Only while something is typed or chosen. */
  onClear: (() => void) | undefined;
  /** Fields to choose what to show, or in which order. */
  children?: ReactNode;
}) {
  const { onClear } = props;
  const place = useRef<HTMLDivElement>(null);
  const result = foundWords(props.count, props.words, !!onClear, props.all);
  // Only after the last letter, or a screen reader would read every count on the way.
  const [spoken, setSpoken] = useState(result);
  useEffect(() => {
    const timer = window.setTimeout(() => setSpoken(result), 350);
    return () => window.clearTimeout(timer);
  }, [result]);
  return (
    <div className="w-find" ref={place}>
      <div className="w-find-fields">
        <Field
          label={props.label}
          type="search"
          autoComplete="off"
          ref={props.field}
          value={props.value}
          onChange={(event) => props.onType(event.target.value)}
        />
        {props.children}
      </div>
      <div className="w-find-result">
        <span aria-hidden="true">{result}</span>
        <span className="w-hidden-text" role="status">
          {spoken}
        </span>
        {onClear && (
          <Button
            kind="quiet"
            onClick={() => {
              onClear();
              place.current?.querySelector("input")?.focus();
            }}
          >
            Clear filters
          </Button>
        )}
      </div>
    </div>
  );
}
