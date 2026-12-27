// The board of a project: columns of cards that people move between states.
import {
  type ComponentProps,
  type ComponentType,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
  useEffect,
  useEffectEvent,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { Icon } from "./icons";
import { nameInList } from "./names";
import { Button, Help, Label, type RowLinkProps } from "./parts";

function join(...names: (string | false | undefined)[]): string {
  return names.filter(Boolean).join(" ");
}

/**
 * The whole board. On a wide screen the columns stand side by side, and the board scrolls
 * sideways when they don't fit. On a narrow screen it shows one column: the one with "shown".
 */
export function Board(props: { name: string; children: ReactNode }) {
  return (
    // biome-ignore lint/a11y/useSemanticElements: a <fieldset> is for a form
    <div className="w-board" role="group" aria-label={props.name}>
      {props.children}
    </div>
  );
}

/**
 * One column of the board: its name, how many cards it has, and the cards. "action" is a
 * button in its head, like adding a ticket. "older" stands below the cards, like a button
 * that loads older ones. "target" marks it while a card is held over it.
 */
export function BoardColumn(props: {
  level?: 2 | 3;
  name: string;
  count: number;
  /** What an empty column says. */
  empty?: string;
  action?: ReactNode;
  older?: ReactNode;
  /** The one column that a narrow screen shows. */
  shown?: boolean;
  target?: boolean;
  children?: ReactNode;
}) {
  const id = useId();
  const Heading = `h${props.level ?? 3}` as const;
  return (
    <section
      className={join(
        "w-column",
        props.shown && "w-column-shown",
        props.target && "w-column-target",
      )}
      aria-labelledby={id}
    >
      <div className="w-column-head">
        <Heading className="w-column-name" id={id}>
          {props.name}
        </Heading>
        <span className="w-column-count">
          {props.count}
          <span className="w-hidden-text">
            {props.count === 1 ? " ticket" : " tickets"}
          </span>
        </span>
        {props.action && (
          <span className="w-column-action">{props.action}</span>
        )}
      </div>
      {props.count === 0 && !props.children ? (
        <p className="w-column-empty">{props.empty ?? "No tickets"}</p>
      ) : (
        <ol className="w-column-cards">{props.children}</ol>
      )}
      {props.older && <div className="w-column-older">{props.older}</div>}
    </section>
  );
}

export type CardState = "picked" | "moving" | "saving" | "back";

const stateWords: Record<CardState, string> = {
  picked: "Picked up",
  moving: "Moving",
  saving: "Saving",
  back: "Not moved",
};

/**
 * A ticket on the board. Its title is the link that opens it. "menu" is its Move menu.
 * "priority" and "assignee" stand at its foot; without an assignee it says "Nobody".
 *
 * "state" says what happens to it: "picked" while it is picked up with the keyboard,
 * "moving" for the place it leaves while it is dragged, "saving" until the server answers,
 * and "back" when the server sent it back; "problem" then says why. The rest of the props
 * go to the card itself, like draggable, tabIndex and the handlers for keys and dragging.
 */
export function BoardCard(
  props: {
    number: string;
    title: string;
    href: string;
    link?: ComponentType<RowLinkProps>;
    priority?: ReactNode;
    /** The sign and the name of who has it. */
    assignee?: ReactNode;
    /** Short labels under the title, like "Blocked". */
    marks?: ReactNode;
    menu?: ReactNode;
    state?: CardState;
    problem?: string;
  } & Omit<ComponentProps<"li">, "title" | "children" | "className">,
) {
  const {
    number,
    title,
    href,
    link,
    priority,
    assignee,
    marks,
    menu,
    state,
    problem,
    ...rest
  } = props;
  const Link = link ?? "a";
  // Only the outline of the place that a dragged card leaves stays, with nothing to press.
  const away = state === "moving";
  return (
    <li
      {...rest}
      className={join("w-ticket", state && `w-ticket-${state}`)}
      aria-hidden={away ? true : undefined}
      aria-busy={state === "saving" ? true : undefined}
    >
      <div className="w-ticket-top">
        <span className="w-ticket-number">{number}</span>
        {menu && !away && <span className="w-ticket-menu">{menu}</span>}
      </div>
      {state && state !== "moving" && (
        <p className="w-ticket-state">
          <Icon name={stateIcons[state]} size={12} />
          {stateWords[state]}
        </p>
      )}
      {away ? (
        <span className="w-ticket-title">{title}</span>
      ) : (
        <Link className="w-ticket-title" href={href}>
          {title}
        </Link>
      )}
      {marks && <div className="w-ticket-marks">{marks}</div>}
      <div className="w-ticket-foot">
        {priority}
        <span className="w-ticket-who">
          {assignee ?? <span className="w-ticket-nobody">Nobody</span>}
        </span>
      </div>
      {(state === "back" || !state) && problem && (
        <p className="w-ticket-problem" role="alert">
          {problem}
          <Help message={problem} />
        </p>
      )}
    </li>
  );
}

const stateIcons = {
  picked: "working",
  saving: "waiting",
  back: "failed",
} as const;

/** The line between two cards that shows where a moved card will land. */
export function DropLine() {
  return <li className="w-drop-line" aria-hidden="true" />;
}

/** Where a ticket stands, as the small sign in front of its status. */
export type TicketStage = "waiting" | "going" | "done" | "cancelled";

/** A ring: empty while it waits, half full while somebody works, a tick or a stroke at the end. */
function StageSign(props: { stage: TicketStage }) {
  return (
    <svg
      className="w-ticket-link-sign"
      viewBox="0 0 12 12"
      width={12}
      height={12}
      fill="none"
      stroke="currentColor"
      strokeWidth={1.5}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <circle cx={6} cy={6} r={4.75} />
      {props.stage === "going" && (
        <path d="M6 1.25a4.75 4.75 0 0 1 0 9.5z" fill="currentColor" />
      )}
      {props.stage === "done" && <path d="M3.75 6.25l1.5 1.5 3-3.25" />}
      {props.stage === "cancelled" && <path d="M4 8l4-4" />}
    </svg>
  );
}

/**
 * A ticket inside a sentence of a message, where somebody typed its number: the number, the
 * title and the status, and who has it. It is a link, and no higher than a line of text, so
 * a message doesn't jump when it appears. A long title is cut. A cancelled ticket has its
 * title struck through, and a finished one a tick, so the end never depends on color. Use it
 * only when the reader may see the ticket. If they may not, show the typed text as it is,
 * like "APP-12", and nothing that hints at a ticket.
 */
export function TicketLink(props: {
  number: string;
  title: string;
  /** The word of its status, like "In progress". */
  status: string;
  stage: TicketStage;
  /** Who has it. Without it, nothing is shown. */
  assignee?: { name: string; sign: ReactNode };
  href: string;
  link?: ComponentType<RowLinkProps>;
}) {
  const Link = props.link ?? "a";
  return (
    <Link
      className={join("w-ticket-link", `w-ticket-link-${props.stage}`)}
      href={props.href}
    >
      <span className="w-ticket-link-number">{props.number}</span>
      <span className="w-ticket-link-title">{props.title}</span>
      <span className="w-ticket-link-status">
        <StageSign stage={props.stage} />
        {props.status}
      </span>
      {props.assignee && (
        <span className="w-ticket-link-who" title={props.assignee.name}>
          {props.assignee.sign}
          <span className="w-hidden-text">
            , {nameInList(props.assignee.name)} has it
          </span>
        </span>
      )}
    </Link>
  );
}

/**
 * A message inside a sentence, where somebody pasted its address: only where it is, like
 * "Message in # shop". It looks like a TicketLink. Use it only when the reader may see the
 * message. If they may not, show the address as it is.
 */
export function MessageLink(props: {
  name: string;
  href: string;
  link?: ComponentType<RowLinkProps>;
}) {
  const Link = props.link ?? "a";
  return (
    <Link className="w-ticket-link" href={props.href}>
      <span className="w-ticket-link-title">{props.name}</span>
    </Link>
  );
}

/**
 * The mark on a card, in a row and on the ticket's page while an open ticket blocks this one.
 * The sign and the word say it, not the color.
 */
export function Blocked() {
  return (
    <Label kind="problem" icon="blocked">
      Blocked
    </Label>
  );
}

/**
 * One kind of linked tickets on a ticket's page, like "Sub-tickets", "Blocks", "Blocked by"
 * or "Related": its name and the tickets below it. Leave a kind out when it has none.
 */
export function LinkedTickets(props: { name: string; children?: ReactNode }) {
  const id = useId();
  return (
    <section className="w-linked" aria-labelledby={id}>
      <h3 id={id} className="w-linked-name">
        {props.name}
      </h3>
      <ul className="w-linked-list" aria-labelledby={id}>
        {props.children}
      </ul>
    </section>
  );
}

/**
 * One linked ticket: the sign of its stage, its number and title as the link, its status and
 * who has it. "onRemove" adds the button that takes the link away, not the ticket.
 */
export function LinkedTicket(props: {
  number: string;
  title: string;
  status: string;
  stage: TicketStage;
  assignee?: { name: string; sign: ReactNode; agent?: boolean };
  href: string;
  link?: ComponentType<RowLinkProps>;
  onRemove?: () => void;
}) {
  const Link = props.link ?? "a";
  return (
    <li className={join("w-linked-row", `w-ticket-link-${props.stage}`)}>
      <Link className="w-linked-link" href={props.href}>
        <StageSign stage={props.stage} />
        <span className="w-ticket-link-number">{props.number}</span>
        <span className="w-ticket-link-title">{props.title}</span>
      </Link>
      <span className="w-linked-status">{props.status}</span>
      {props.assignee && (
        <span className="w-ticket-link-who" title={props.assignee.name}>
          {props.assignee.sign}
          <span className="w-hidden-text">
            , {props.assignee.agent && "Agent "}
            {props.assignee.name} has it
          </span>
        </span>
      )}
      {props.onRemove && (
        <button
          type="button"
          className="w-tag-remove"
          title="Remove link"
          onClick={props.onRemove}
        >
          <Icon name="close" size={12} />
          <span className="w-hidden-text">
            Remove the link to {props.number}
          </span>
        </button>
      )}
    </li>
  );
}

/**
 * Stands in "Blocked by" when an open ticket that the reader may not see blocks this one. It
 * says nothing more about that ticket.
 */
export function HiddenBlocker() {
  return (
    <li className="w-linked-row w-linked-hidden">
      <Icon name="private" size={14} />
      <span>A ticket you can't see</span>
    </li>
  );
}

export const priorities = {
  none: "No priority",
  low: "Low",
  medium: "Medium",
  high: "High",
  urgent: "Urgent",
} as const;

export type PriorityLevel = keyof typeof priorities;

/** How important a ticket is: a word, and bars that say the same by their number. */
export function Priority(props: { level: PriorityLevel }) {
  const { level } = props;
  if (level === "none") {
    return (
      <span className="w-priority w-priority-none">{priorities.none}</span>
    );
  }
  return (
    <span className={`w-priority w-priority-${level}`}>
      <Icon name={`priority-${level}`} size={14} />
      {priorities[level]}
    </span>
  );
}

export type MoveChoice = { id: string; name: string; disabled?: boolean };

/**
 * The Move menu of a card, for a finger, a keyboard and a screen reader. With a mouse on a
 * wide screen, the word "Move" shows only while the pointer or the keyboard is on the card;
 * its place is kept, so nothing jumps. The button opens
 * a short list of buttons, in groups like "To another column" and "In this column". Escape
 * closes only the menu, and the focus goes back to the button. The list lies above the whole
 * page, also when the board scrolls, and opens upward when there is no room below. Scrolling
 * closes it.
 */
export function MoveMenu(props: {
  /** Which card it moves, like "APP-12". The button says "Move", and names the card. */
  card: string;
  groups: { name: string; choices: MoveChoice[] }[];
  onMove: (id: string) => void;
  onOpenChange?: (open: boolean) => void;
  /** Open at the start, for a picture of it. */
  startOpen?: boolean;
}) {
  return (
    <ChoiceMenu
      {...props}
      onChoose={props.onMove}
      buttonClass="w-move-button"
      label={
        <>
          <span className="w-move-word">
            Move<span className="w-hidden-text"> {props.card}</span>
          </span>
          <Icon name="more" />
        </>
      }
    />
  );
}

export function ChoiceMenu(props: {
  label: ReactNode;
  buttonClass?: string;
  buttonRef?: RefObject<HTMLButtonElement | null>;
  groups: { name: string; choices: MoveChoice[] }[];
  onChoose: (id: string) => void;
  onOpenChange?: (open: boolean) => void;
  startOpen?: boolean;
}) {
  const id = useId();
  const [open, setOpen] = useState(props.startOpen ?? false);
  const place = useRef<HTMLSpanElement>(null);
  const ownButton = useRef<HTMLButtonElement>(null);
  const button = props.buttonRef ?? ownButton;
  const list = useRef<HTMLDivElement>(null);
  const [where, setWhere] = useState<CSSProperties>();

  const report = useEffectEvent((value: boolean) =>
    props.onOpenChange?.(value),
  );
  useLayoutEffect(() => {
    if (!open) return;
    report(true);
    return () => report(false);
  }, [open]);

  // The list is placed on the window, so that a board that scrolls doesn't cut it off.
  useLayoutEffect(() => {
    if (!open || !button.current || !list.current) return setWhere(undefined);
    const at = button.current.getBoundingClientRect();
    const height = list.current.offsetHeight;
    const gap = 4;
    const below = window.innerHeight - at.bottom;
    const up = below < height + gap && at.top > below;
    setWhere({
      position: "fixed",
      right: Math.max(
        0,
        window.innerWidth - Math.max(at.right, list.current.offsetWidth),
      ),
      ...(up
        ? { top: "auto", bottom: window.innerHeight - at.top + gap }
        : { top: at.bottom }),
      maxHeight: (up ? at.top : below) - 2 * gap,
    });
    const away = (event: Event) => {
      // Scrolling inside the list itself is fine.
      if (event.target instanceof Node && list.current?.contains(event.target))
        return;
      // So is what scrolls elsewhere, as long as the button stays where it is.
      const now = button.current?.getBoundingClientRect();
      if (
        event.type === "scroll" &&
        now?.top === at.top &&
        now.left === at.left
      )
        return;
      setOpen(false);
    };
    window.addEventListener("scroll", away, true);
    window.addEventListener("resize", away);
    return () => {
      window.removeEventListener("scroll", away, true);
      window.removeEventListener("resize", away);
    };
  }, [button, open]);

  // A tap or a click outside closes it.
  useEffect(() => {
    if (!open) return;
    const outside = (event: Event) => {
      if (!(event.target instanceof Node)) return;
      if (!place.current?.contains(event.target)) setOpen(false);
    };
    document.addEventListener("pointerdown", outside);
    return () => document.removeEventListener("pointerdown", outside);
  }, [open]);

  function close() {
    setOpen(false);
    button.current?.focus();
  }
  function onKey(event: KeyboardEvent<HTMLSpanElement>) {
    if (!open) return;
    const choices = [
      ...(place.current?.querySelectorAll<HTMLButtonElement>(
        ".w-move-list button:not([aria-disabled=true])",
      ) ?? []),
    ];
    const at = choices.indexOf(document.activeElement as HTMLButtonElement);
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (event.key === "Escape") {
      // Only the menu closes, not what the board is in.
      close();
    } else if (step && choices.length > 0) {
      const from = at < 0 && step < 0 ? 0 : at;
      choices[(from + step + choices.length) % choices.length]?.focus();
    } else {
      return;
    }
    event.preventDefault();
    // The arrows belong to the menu now, not to the card.
    event.stopPropagation();
  }

  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: it only listens for the keys of the buttons inside
    <span className="w-move" ref={place} onKeyDown={onKey}>
      <Button
        ref={button}
        kind="quiet"
        className={props.buttonClass}
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={(event) => {
          event.currentTarget.focus();
          setOpen(!open);
        }}
      >
        {props.label}
      </Button>
      {open && (
        <div className="w-move-list" id={id} ref={list} style={where}>
          {props.groups.map((group) => (
            // biome-ignore lint/a11y/useSemanticElements: a <fieldset> is for a form
            <div key={group.name} role="group" aria-label={group.name}>
              <p className="w-move-group" aria-hidden="true">
                {group.name}
              </p>
              {group.choices.map((choice) => (
                <button
                  type="button"
                  className="w-move-choice"
                  key={choice.id}
                  aria-disabled={choice.disabled ? true : undefined}
                  onClick={() => {
                    if (choice.disabled) return;
                    close();
                    props.onChoose(choice.id);
                  }}
                >
                  {choice.name}
                </button>
              ))}
            </div>
          ))}
        </div>
      )}
    </span>
  );
}
