// Colored labels for tickets. People call them "labels"; in the code they are "tags",
// because Label is already the short word about a state.
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { byName } from "../nameOrder";
import { holdsWords, rowsToSearch } from "./find";
import { Icon } from "./icons";
import { Button, Field } from "./parts";

export function tagSearch(all: TagOne[], typed: string) {
  const name = typed.trim();
  if (!name) return { matches: all, offer: "" };
  const matches = all.filter((one) => holdsWords(one.name, name));
  const exact = matches.some(
    (one) => one.name.toLowerCase() === name.toLowerCase(),
  );
  return { matches, offer: exact ? "" : name };
}

/** Keep the places already shown. New arrivals go at the end. */
export function tagOrder(
  all: TagOne[],
  chosen: string[],
  previous: string[] = [],
) {
  const positions = new Map(previous.map((id, index) => [id, index]));
  const place = (id: string) => positions.get(id) ?? previous.length;
  return all
    .toSorted(
      (a, b) =>
        place(a.id) - place(b.id) ||
        Number(chosen.includes(b.id)) - Number(chosen.includes(a.id)) ||
        byName(a, b),
    )
    .map((one) => one.id);
}

function TagSearch(props: {
  value: string;
  onChange: (value: string) => void;
  count: number;
  focus?: boolean;
}) {
  const { value, count, focus } = props;
  const input = useRef<HTMLInputElement>(null);
  const [said, setSaid] = useState("");
  useEffect(() => {
    if (focus && !window.matchMedia("(pointer: coarse)").matches)
      input.current?.focus();
  }, [focus]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: restart the pause even for the same count
  useEffect(() => {
    setSaid("");
    const timer = window.setTimeout(
      () => setSaid(count === 1 ? "1 label" : `${count} labels`),
      350,
    );
    return () => window.clearTimeout(timer);
  }, [value, count]);
  return (
    <>
      <Field
        label="Find a label"
        type="search"
        ref={input}
        value={value}
        autoComplete="off"
        onChange={(event) => props.onChange(event.target.value)}
      />
      <span role="status" className="w-hidden-text">
        {said}
      </span>
    </>
  );
}

/**
 * The colors a label can have. Each has a word, so that a choice of colors never depends on
 * seeing them. None of them is the green, red or amber of a state.
 */
export const tagColors = {
  gray: "Gray",
  blue: "Blue",
  teal: "Teal",
  olive: "Olive",
  brown: "Brown",
  pink: "Pink",
  purple: "Purple",
} as const;

export type TagColor = keyof typeof tagColors;

export type TagOne = { id: string; name: string; color: TagColor };

/**
 * A label on a ticket: a dot of its color and its name. It has a thin frame and square
 * corners, so that it never looks like a state, which is a filled, round label with a sign.
 */
export function Tag(props: { name: string; color: TagColor }) {
  return (
    <span className="w-tag">
      <span className={`w-tag-dot w-tag-${props.color}`} />
      <span className="w-tag-name">{props.name}</span>
    </span>
  );
}

/** Several labels in a row that wraps, like under the title of a ticket. */
export function Tags(props: { children: ReactNode }) {
  return <span className="w-tags">{props.children}</span>;
}

/**
 * The choice of labels: on a ticket, or as a filter above the board and the list. The chosen
 * ones stand in a row, each with a button that takes it away. The button with "name" opens
 * the list of all labels to tick; Escape or a click beside it closes the list. "onClear"
 * adds a "Clear" button, for a filter. The children stand below the list, like a link to
 * make a new label.
 */
export function TagChoice(props: {
  /** What the button says, like "Labels" or "Filter by label". */
  name: string;
  buttonProps?: Pick<
    React.ComponentProps<"summary">,
    "title" | "aria-keyshortcuts"
  >;
  all: TagOne[];
  /** The ids of the chosen ones. */
  chosen: string[];
  onChange: (chosen: string[]) => void;
  onCreate?: (name: string) => void;
  onClear?: () => void;
  /** Said when there are no labels at all. */
  empty?: ReactNode;
  /** Open at the start, for a picture of it. */
  startOpen?: boolean;
  children?: ReactNode;
}) {
  const id = useId();
  const { all, chosen, onChange } = props;
  const [open, setOpen] = useState(props.startOpen ?? false);
  const [search, setSearch] = useState("");
  const [order, setOrder] = useState<string[]>([]);
  const searchable =
    all.length >= rowsToSearch || (open && (!!search || order.length > 0));
  const ordered = open && searchable ? tagOrder(all, chosen, order) : [];
  if (
    ordered.length !== order.length ||
    ordered.some((id, i) => id !== order[i])
  )
    setOrder(ordered);
  if (!open && search) setSearch("");
  const byId = new Map(all.map((one) => [one.id, one]));
  const { matches, offer } = tagSearch(
    ordered.length ? ordered.flatMap((id) => byId.get(id) ?? []) : all,
    search,
  );
  const menu = useRef<HTMLDetailsElement>(null);
  // A tap or a click outside closes the list.
  useEffect(() => {
    if (!open) return;
    const outside = (event: Event) => {
      if (!(event.target instanceof Node)) return;
      if (!menu.current?.contains(event.target)) setOpen(false);
    };
    document.addEventListener("pointerdown", outside);
    return () => document.removeEventListener("pointerdown", outside);
  }, [open]);
  const shown = all.filter((one) => chosen.includes(one.id));
  const without = (gone: string) => chosen.filter((one) => one !== gone);
  return (
    <div className="w-tag-choice">
      <details
        ref={menu}
        className="w-tag-menu"
        open={open}
        onToggle={(event) => setOpen(event.currentTarget.open)}
        onKeyDown={(event) => {
          if (!open || event.nativeEvent.isComposing) return;
          if (
            searchable &&
            (event.key === "ArrowDown" ||
              event.key === "ArrowUp" ||
              event.key === "Enter")
          ) {
            const items = [
              ...event.currentTarget.querySelectorAll<HTMLElement>(
                "input, button",
              ),
            ];
            const index = items.indexOf(event.target as HTMLElement);
            if (index < 0) return;
            event.preventDefault();
            event.stopPropagation();
            if (event.key === "Enter") {
              // Enter in the search field chooses the first result, but nothing before a search.
              if (index > 0) items[index]?.click();
              else if (search.trim()) items[1]?.click();
            } else {
              const step = event.key === "ArrowDown" ? 1 : -1;
              items[(index + step + items.length) % items.length]?.focus();
            }
            return;
          }
          if (event.key !== "Escape") return;
          event.preventDefault();
          if (search) {
            event.stopPropagation();
            setSearch("");
            menu.current?.querySelector("input")?.focus();
            return;
          }
          // Only the list closes, not what the choice is in.
          event.stopPropagation();
          setOpen(false);
          menu.current?.querySelector("summary")?.focus();
        }}
      >
        <summary {...props.buttonProps} className="w-button w-tag-menu-name">
          {props.name}
          {shown.length > 0 && (
            <span className="w-tag-count">
              {shown.length}
              <span className="w-hidden-text"> chosen</span>
            </span>
          )}
          <span className="w-tag-menu-sign">
            <Icon name="opens" size={12} />
          </span>
        </summary>
        {/* The list exists only while it is open, so the Tab key never meets a hidden box. */}
        {open && (
          <div className="w-tag-list">
            {searchable && (
              <TagSearch
                value={search}
                count={matches.length}
                onChange={setSearch}
                focus={!props.startOpen}
              />
            )}
            {!matches.length && search && (
              <p className="w-tag-empty">No labels found.</p>
            )}
            {all.length === 0 && !search && (
              <p className="w-tag-empty">{props.empty ?? "No labels yet."}</p>
            )}
            {matches.map((one) => (
              <label key={one.id} className="w-tag-option">
                <input
                  type="checkbox"
                  name={`${id}-${one.id}`}
                  checked={chosen.includes(one.id)}
                  onChange={(event) =>
                    onChange(
                      event.currentTarget.checked
                        ? [...without(one.id), one.id]
                        : without(one.id),
                    )
                  }
                />
                <Tag name={one.name} color={one.color} />
              </label>
            ))}
            {props.children}
            {offer && props.onCreate && (
              <Button
                kind="quiet"
                onClick={() => {
                  setOpen(false);
                  props.onCreate?.(offer);
                }}
              >
                Create “{offer}”
              </Button>
            )}
          </div>
        )}
      </details>
      {shown.map((one) => (
        <span key={one.id} className="w-tag w-tag-chosen">
          <span className={`w-tag-dot w-tag-${one.color}`} />
          <span className="w-tag-name">{one.name}</span>
          <button
            type="button"
            className="w-tag-remove"
            title="Remove"
            onClick={() => onChange(without(one.id))}
          >
            <Icon name="close" size={12} />
            <span className="w-hidden-text">Remove the label {one.name}</span>
          </button>
        </span>
      ))}
      {props.onClear && shown.length > 0 && (
        <button
          type="button"
          className="w-button w-button-quiet"
          onClick={props.onClear}
        >
          Clear
        </button>
      )}
    </div>
  );
}

/**
 * The colors to choose from when somebody makes or changes a label. Each is a button with
 * the word of its color; the chosen one is pressed.
 */
export function TagColorChoice(props: {
  disabled?: boolean;
  /** What the group is called, like "Color". */
  name: string;
  value: TagColor;
  onChange: (color: TagColor) => void;
}) {
  return (
    <fieldset disabled={props.disabled} className="w-tag-colors">
      <legend className="w-field-label">{props.name}</legend>
      {(Object.keys(tagColors) as TagColor[]).map((color) => (
        <button
          key={color}
          type="button"
          className="w-tag-color"
          aria-pressed={props.value === color}
          onClick={() => props.onChange(color)}
        >
          <Tag name={tagColors[color]} color={color} />
        </button>
      ))}
    </fieldset>
  );
}
