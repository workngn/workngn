import {
  Children,
  type ComponentProps,
  type ComponentType,
  createContext,
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
  type Ref,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { Icon, type IconName } from "./icons";
import { hasRightToLeft, nameInList } from "./names";
import { BrokenLine } from "./pictures";
import { AgentSign, Logo, PersonSign } from "./signs";

function join(...names: (string | false | undefined)[]): string {
  return names.filter(Boolean).join(" ");
}

type ButtonProps = ComponentProps<"button"> & {
  /**
   * "main" is the one most important action of a screen. "danger" takes something away, like
   * removing a person or leaving a channel: use it for the button that really does it, after
   * the question, not for the one that only asks.
   */
  kind?: "plain" | "main" | "quiet" | "danger";
  large?: boolean;
};

/** Something to press. To switch it off, set aria-disabled, so the keyboard still finds it. */
export function Button({ kind, large, className, ...rest }: ButtonProps) {
  return (
    <button
      type="button"
      {...rest}
      className={join(
        "w-button",
        kind === "main" && "w-button-main",
        kind === "quiet" && "w-button-quiet",
        kind === "danger" && "w-button-danger",
        large && "w-button-large",
        className,
      )}
    />
  );
}

/**
 * A line that opens what is rarely needed, like the settings of a channel. Closed, it stands
 * in a row with buttons beside it; open, it takes a line of its own. The rest of the props
 * go to the <details>, like open and onToggle.
 */
export function Disclosure(
  props: { name: string; children?: ReactNode } & Omit<
    ComponentProps<"details">,
    "children" | "className"
  >,
) {
  const { name, children, ...rest } = props;
  return (
    <details {...rest} className="w-details">
      <summary className="w-details-name">
        <span className="w-details-sign">
          <Icon name="opens" size={12} />
        </span>
        {name}
      </summary>
      <div className="w-details-body">{children}</div>
    </details>
  );
}

export function Buttons(props: { children: ReactNode }) {
  return <div className="w-buttons">{props.children}</div>;
}

type SendProps<Success> = {
  buttonRef?: Ref<HTMLButtonElement>;
  /** Asks for something, and says whether it worked. */
  send: () => Promise<Success | { ok: false; message: string }>;
  onDone: (result: Success) => void;
  kind?: ButtonProps["kind"];
  /** What a screen reader says, if the words on the button don't tell it from others. It begins with them. */
  label?: string;
  children: ReactNode;
};

/** Says that an answer takes longer. A quick one comes first, so nothing jumps on the page. */
export function Waiting({ children }: { children: string }) {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setLate(true), 400);
    return () => window.clearTimeout(timer);
  }, []);
  return (
    <span className="w-late" role="status">
      {late && children}
    </span>
  );
}

/**
 * A button that asks for something once, however often it is pressed, and shows why it failed.
 * While it waits, the keyboard still finds it.
 */
export function SendButton<Success extends { ok: true }>(
  props: SendProps<Success>,
) {
  const sending = useRef(false); // changes at once, while busy waits for a redraw
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (sending.current) return;
    sending.current = true;
    setBusy(true);
    setProblem("");
    const result = await props.send();
    sending.current = false;
    setBusy(false);
    if (result.ok) props.onDone(result);
    else setProblem(result.message);
  }

  return (
    <form className="w-send" onSubmit={submit}>
      <Button
        ref={props.buttonRef}
        type="submit"
        kind={props.kind}
        aria-disabled={busy}
        aria-busy={busy || undefined}
        aria-label={props.label}
      >
        {props.children}
      </Button>
      {busy && <Waiting>Waiting for a reply…</Waiting>}
      {problem && <Note kind="problem">{problem}</Note>}
    </form>
  );
}

/**
 * Asks before something that can't simply be undone. The children are the button that does it.
 * It starts on the safe button, and Escape gives the safe answer too.
 */
export function Question(props: {
  ref?: Ref<HTMLFieldSetElement>;
  /** With a title, it stands in a card that nobody overlooks. */
  title?: string;
  text: string;
  /** What the person should know before answering, between the question and the buttons. */
  detail?: ReactNode;
  /** Controls and long text stay out of the spoken description. */
  beforeDetail?: ReactNode;
  afterDetail?: ReactNode;
  /** The words on the safe button, like "Keep Bo". */
  keep: string;
  onKeep: () => void;
  children: ReactNode;
}) {
  const id = useId();
  const textId = props.title ? `${id}-text` : id;
  const detailId = props.detail ? `${id}-detail` : undefined;
  const separate = props.beforeDetail || props.afterDetail;
  const hasDetail = separate || props.detail;
  const safe = useRef<HTMLButtonElement>(null);
  useEffect(() => safe.current?.focus(), []);
  const question = (
    <fieldset
      className="w-question"
      ref={props.ref}
      aria-labelledby={id}
      aria-describedby={join(props.title && textId, detailId) || undefined}
      onKeyDown={(event: KeyboardEvent) => {
        if (event.key !== "Escape") return;
        event.preventDefault(); // so that it doesn't close a panel around it too
        props.onKeep();
      }}
    >
      {props.title && (
        <h3 className="w-needs-card-title" id={id}>
          {props.title}
        </h3>
      )}
      <p
        id={textId}
        className={hasDetail && !props.title ? "w-question-text" : undefined}
      >
        {props.text}
      </p>
      {hasDetail && (
        <div className="w-question-detail" id={separate ? undefined : detailId}>
          {props.beforeDetail}
          {separate && props.detail ? (
            <div id={detailId} className="w-question-detail">
              {props.detail}
            </div>
          ) : (
            props.detail
          )}
          {props.afterDetail}
        </div>
      )}
      <Buttons>
        {props.children}
        <Button ref={safe} onClick={props.onKeep}>
          {props.keep}
        </Button>
      </Buttons>
    </fieldset>
  );
  return props.title ? (
    <div className="w-needs-card">{question}</div>
  ) : (
    question
  );
}

type FrameProps = { label: string; hint?: string; problem?: string };

function FieldFrame(props: FrameProps & { id: string; children: ReactNode }) {
  return (
    <div className="w-field">
      <label className="w-field-label" htmlFor={props.id}>
        {props.label}
      </label>
      {props.children}
      {props.hint && (
        <p className="w-field-hint" id={`${props.id}-hint`}>
          {props.hint}
        </p>
      )}
      {props.problem && (
        <p
          className="w-field-problem"
          id={`${props.id}-problem`}
          role="alert"
          // Announce the problem when it appears, not every change to its count.
          aria-relevant={
            props.problem.startsWith("That's ") ? "additions" : undefined
          }
        >
          <Icon name="failed" size={12} />
          {props.problem}
          <Help message={props.problem} />
        </p>
      )}
    </div>
  );
}

export function fieldFeedback(hintId?: string, problemId?: string) {
  return {
    "aria-describedby": join(hintId, problemId) || undefined,
    "aria-invalid": problemId ? (true as const) : undefined,
  };
}

function describe(id: string, frame: FrameProps, problemId?: string) {
  return {
    id,
    className: "w-field-input",
    ...fieldFeedback(
      frame.hint && `${id}-hint`,
      frame.problem ? `${id}-problem` : problemId,
    ),
  };
}

/**
 * For a field that finds something: names and parts of words stay as they were typed. Otherwise a
 * Mac or a phone corrects them, and its bubble lies over the first result and takes the click.
 */
export const asTyped = {
  autoCorrect: "off",
  autoCapitalize: "off",
  spellCheck: false,
} as const;

/**
 * One line to type in, with its name above and, if needed, a hint or a problem below. With the type
 * "search", nothing corrects what somebody types.
 */
export function Field(
  props: FrameProps & { problemId?: string } & Omit<
      ComponentProps<"input">,
      "id" | "className"
    >,
) {
  const { label, hint, problem, problemId, ...rest } = props;
  const id = useId();
  return (
    <FieldFrame id={id} label={label} hint={hint} problem={problem}>
      <input
        {...(rest.type === "search" && asTyped)}
        {...rest}
        {...describe(id, props, problemId)}
      />
    </FieldFrame>
  );
}

/** One thing to choose from a short list. The children are the <option>s. */
export function ChoiceField(
  props: FrameProps & Omit<ComponentProps<"select">, "id" | "className">,
) {
  const { label, hint, problem, ...rest } = props;
  const id = useId();
  return (
    <FieldFrame id={id} label={label} hint={hint} problem={problem}>
      <select {...rest} {...describe(id, props)} />
    </FieldFrame>
  );
}

/** Several lines to type in. */
export function LongField(
  props: FrameProps & Omit<ComponentProps<"textarea">, "id" | "className">,
) {
  const { label, hint, problem, ...rest } = props;
  const id = useId();
  return (
    <FieldFrame id={id} label={label} hint={hint} problem={problem}>
      <textarea rows={3} {...rest} {...describe(id, props)} />
    </FieldFrame>
  );
}

/** One of a few answers that people should see all at once. For a longer list, use ChoiceField. */
export function OneOf(props: {
  /** For screen readers, because the text above says it already. */
  name: string;
  problem?: string;
  value: string; // empty while nothing is chosen
  onChange: (value: string) => void;
  options: { value: string; words: string }[];
}) {
  const id = useId();
  return (
    <>
      <fieldset
        className="w-one-of"
        aria-describedby={props.problem ? `${id}-problem` : undefined}
        aria-invalid={props.problem ? true : undefined}
      >
        <legend className="w-hidden-text">{props.name}</legend>
        {props.options.map((one) => (
          <label key={one.value} className="w-one-of-choice">
            <input
              type="radio"
              name={id}
              checked={props.value === one.value}
              onChange={() => props.onChange(one.value)}
            />
            <span>{one.words}</span>
          </label>
        ))}
      </fieldset>
      {props.problem && (
        <Note id={`${id}-problem`} kind="problem">
          {props.problem}
        </Note>
      )}
    </>
  );
}

/** Somebody to choose: a person, or an agent. */
export type Choosable = {
  id: string;
  name: string;
  agent?: boolean;
  /** Not one person but everyone in a place, like "channel". Shows the sign of a channel. */
  everyone?: boolean;
  /**
   * A quiet word after the name, like "You" or "Agent". For two people with the same name,
   * pass what tells them apart, like their email.
   */
  note?: string;
};

/**
 * A choice of people: type a name, pick from the list, see who is chosen, take somebody out.
 * The arrow keys walk the list, Enter picks, Escape closes the list, and Backspace in the
 * empty field takes out the last one. A screen reader hears what was found and what changed.
 */
export function PeopleChoice(props: {
  readOnly?: boolean;
  label: string;
  hint?: string;
  problem?: string;
  /** Everybody who can be chosen. The part finds the names that fit what is typed. */
  people: Choosable[];
  chosen: Choosable[];
  onChange: (chosen: Choosable[]) => void;
  /** How many can be chosen. 7 if nothing is said. */
  most?: number;
  /** Hears what is typed, for a page that loads the people as somebody types. */
  onType?: (text: string) => void;
  /** A button that stands beside the field, so that the open list never covers it. */
  beside?: ReactNode;
  /** What is in the field at the start. The list is open then. */
  startText?: string;
  fieldRef?: Ref<HTMLInputElement>;
}) {
  const { label, people, chosen, onChange } = props;
  const most = props.most ?? 7;
  const id = useId();
  const field = useRef<HTMLInputElement | null>(null);
  const [text, setText] = useState(props.startText ?? "");
  const [open, setOpen] = useState(Boolean(props.startText));
  const [at, setAt] = useState(0);
  const [said, setSaid] = useState("");

  const full = chosen.length >= most;
  const found = full
    ? []
    : namesThatFit(
        people.filter((one) => !chosen.some((other) => other.id === one.id)),
        text,
      );
  const shown = open && !full && !props.readOnly;
  const active = shown ? found[Math.min(at, found.length - 1)] : undefined;

  function type(next: string) {
    setText(next);
    setOpen(true);
    setAt(0);
    props.onType?.(next);
  }
  function pick(one: Choosable) {
    onChange([...chosen, one]);
    setSaid(`${nameOf(one)} added.`);
    type("");
    setOpen(false);
  }
  function remove(one: Choosable) {
    onChange(chosen.filter((other) => other.id !== one.id));
    setSaid(`${nameOf(one)} removed.`);
    field.current?.focus();
  }
  function onKey(event: KeyboardEvent<HTMLInputElement>) {
    // Enter can also end the picking of a Japanese word.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (step) {
      event.preventDefault();
      const size = Math.max(found.length, 1);
      setAt(shown ? (Math.min(at, size - 1) + step + size) % size : 0);
      setOpen(true);
    } else if (event.key === "Enter" && shown) {
      // Never sends the form around it while the list is open.
      event.preventDefault();
      if (active) pick(active);
    } else if (event.key === "Escape" && shown) {
      // Only the list closes, not what the field is in.
      event.preventDefault();
      setOpen(false);
    } else if (event.key === "Backspace" && !text) {
      const last = chosen.at(-1);
      if (last) remove(last);
    }
  }
  const heard = join(
    said,
    `${chosen.length} of ${most} chosen.`,
    full && "That is the most. Remove somebody to choose another.",
    shown &&
      (found.length ? `${found.length} to choose from.` : "Nobody found."),
  );
  const describedBy = join(
    props.hint && `${id}-hint`,
    full && `${id}-full`,
    props.problem && `${id}-problem`,
  );

  return (
    <div className="w-field w-people">
      <label className="w-field-label" htmlFor={id}>
        {label}
      </label>
      <div
        className={join(
          "w-people-place",
          props.beside ? "w-people-beside" : undefined,
        )}
      >
        <div
          className={join("w-people-box", props.problem && "w-people-wrong")}
        >
          {chosen.length > 0 && (
            <ul className="w-people-chosen" aria-label={`${label}: chosen`}>
              {chosen.map((one) => (
                <li className="w-people-one" key={one.id}>
                  <SignOf one={one} />
                  {shownName(one.name)}
                  {one.note && (
                    <span className="w-people-note">{one.note}</span>
                  )}
                  <button
                    type="button"
                    disabled={props.readOnly}
                    className="w-people-remove"
                    aria-label={`Remove ${nameOf(one)}`}
                    onClick={() => remove(one)}
                  >
                    <Icon name="close" size={12} />
                  </button>
                </li>
              ))}
            </ul>
          )}
          <input
            id={id}
            ref={(input) => {
              field.current = input;
              const given = props.fieldRef;
              if (typeof given === "function") given(input);
              else if (given) given.current = input;
            }}
            readOnly={props.readOnly}
            className="w-people-input"
            role="combobox"
            aria-expanded={shown && found.length > 0}
            aria-controls={active ? `${id}-list` : undefined}
            aria-autocomplete="list"
            aria-activedescendant={
              active ? nameId(`${id}-list`, active) : undefined
            }
            aria-describedby={describedBy || undefined}
            aria-invalid={props.problem ? true : undefined}
            autoComplete="off"
            {...asTyped}
            value={text}
            onChange={(event) => type(event.target.value)}
            onKeyDown={props.readOnly ? undefined : onKey}
            onClick={() => text && setOpen(true)} // it closed when somebody left the field
            onBlur={() => setOpen(false)}
          />
        </div>
        {props.beside}
        {shown &&
          (found.length > 0 ? (
            <NameList
              id={`${id}-list`}
              label={label}
              people={found}
              active={active}
              onPick={pick}
            />
          ) : (
            <p className="w-people-list w-people-nobody">Nobody found.</p>
          ))}
      </div>
      {props.hint && (
        <p className="w-field-hint" id={`${id}-hint`}>
          {props.hint}
        </p>
      )}
      {full && (
        <p className="w-field-hint" id={`${id}-full`}>
          {most} is the most. Remove somebody to choose another.
        </p>
      )}
      {props.problem && (
        <p className="w-field-problem" id={`${id}-problem`} role="alert">
          <Icon name="failed" size={12} />
          {props.problem}
        </p>
      )}
      <p className="w-hidden-text" role="status">
        {heard}
      </p>
    </div>
  );
}

// As in search_words, keep marks outside this range, including Japanese voicing marks.
export const forSearch = (name: string) =>
  name
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .normalize("NFC")
    .toLowerCase();

/**
 * The first 8 people whose name holds what was typed. Those with a word that starts with
 * it come first.
 */
export function namesThatFit(people: Choosable[], typed: string): Choosable[] {
  const wanted = forSearch(typed.trim());
  const starts: Choosable[] = [];
  const rest: Choosable[] = [];
  for (const one of people) {
    const name = forSearch(one.name);
    if (!name.includes(wanted)) continue;
    if (name.split(/\s+/).some((word) => word.startsWith(wanted)))
      starts.push(one);
    else rest.push(one);
  }
  return [...starts, ...rest].slice(0, 8);
}

function shownName(name: string) {
  return hasRightToLeft(name) ? <bdi>{name}</bdi> : name;
}

/** The name with its note, for a screen reader: "Ana Pereira, ana@example.com". */
export const nameOf = (one: Choosable) =>
  one.note ? `${nameInList(one.name)}, ${one.note}` : nameInList(one.name);

/** The id of one name in a list of names, for aria-activedescendant. */
export const nameId = (list: string, one: Choosable) => `${list}-${one.id}`;

// The bottom of the list stays just above the field. A part that scrolls, such as a thread, cuts off
// what is above it, so the room ends there.
function fitAbove(list: HTMLUListElement | null) {
  if (!list) return;
  let around = list.parentElement;
  while (
    around &&
    !/auto|scroll|hidden/.test(getComputedStyle(around).overflowY)
  )
    around = around.parentElement;
  const page =
    !around || around === document.body || around === document.documentElement;
  const measure = () => {
    const top = page
      ? 0
      : Math.max(0, around?.getBoundingClientRect().top ?? 0);
    const room = Math.max(0, list.getBoundingClientRect().bottom - top);
    list.style.setProperty("--room-above", `${room}px`);
  };
  measure();
  const observer = new ResizeObserver(measure);
  if (list.parentElement) observer.observe(list.parentElement);
  window.addEventListener("resize", measure);
  window.addEventListener("scroll", measure, true);
  return () => {
    observer.disconnect();
    window.removeEventListener("resize", measure);
    window.removeEventListener("scroll", measure, true);
  };
}

/**
 * The list of names to pick from, under a field or above a box to write in. The focus stays
 * in the field, which handles the keys and names the active one with aria-activedescendant.
 */
export function NameList(props: {
  id: string;
  label: string;
  people: Choosable[];
  active: Choosable | undefined;
  onPick: (one: Choosable) => void;
  above?: boolean;
}) {
  const now = props.active && nameId(props.id, props.active);
  // The arrow keys can choose a name that the list doesn't show yet. Only the list scrolls, not the page.
  useEffect(() => {
    const name = now ? document.getElementById(now) : null;
    const list = name?.parentElement;
    if (!name || !list) return;
    const [one, all] = [
      name.getBoundingClientRect(),
      list.getBoundingClientRect(),
    ];
    if (one.top < all.top) list.scrollTop -= all.top - one.top;
    else if (one.bottom > all.bottom) list.scrollTop += one.bottom - all.bottom;
  }, [now]);
  return (
    <ul
      ref={props.above ? fitAbove : undefined}
      className={join("w-people-list", props.above && "w-people-list-above")}
      id={props.id}
      // biome-ignore lint/a11y/noNoninteractiveElementToInteractiveRole: a <select> can't show signs or be typed in
      role="listbox"
      aria-label={props.label}
    >
      {props.people.map((one) => (
        // biome-ignore lint/a11y/useKeyWithClickEvents: the keys are on the field
        <li
          className="w-people-option"
          id={nameId(props.id, one)}
          key={one.id}
          // biome-ignore lint/a11y/noNoninteractiveElementToInteractiveRole: see above
          role="option"
          tabIndex={-1}
          aria-selected={one === props.active}
          // Keeps the focus in the field.
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => props.onPick(one)}
        >
          <SignOf one={one} />
          {shownName(one.name)}
          {one.note && <span className="w-people-note">{one.note}</span>}
        </li>
      ))}
    </ul>
  );
}

function SignOf({ one }: { one: Choosable }) {
  if (one.everyone) {
    return (
      <span className="w-people-all">
        <Icon name="channel" />
      </span>
    );
  }
  const Sign = one.agent ? AgentSign : PersonSign;
  return <Sign name={one.name} small />;
}

export type MentionKind = "person" | "me" | "everyone" | "agent" | "gone";

/**
 * A name after "@" inside a message. One that means the reader ("me"), or everyone in the
 * channel, stands out more. An agent is outlined, like its sign. Somebody who left is quiet,
 * and a screen reader hears "left". With "href" it is a link to the person.
 */
export function Mention(props: {
  kind?: MentionKind;
  href?: string;
  children: ReactNode;
}) {
  const kind = props.kind ?? "person";
  const className = join("w-mention", kind !== "person" && `w-mention-${kind}`);
  const inside = (
    <>
      {props.children}
      {kind === "gone" && <span className="w-hidden-text"> (left)</span>}
    </>
  );
  return props.href ? (
    <a className={className} href={props.href}>
      {inside}
    </a>
  ) : (
    <span className={className}>{inside}</span>
  );
}

export type LabelKind = "plain" | "active" | "good" | "problem" | "needs-you";

/**
 * A short word about a state. A sign in front means the same as the color. A plain label
 * whose word says it all, like "Owner", needs no sign. Every other kind needs one.
 */
export function Label(
  props: { children: ReactNode } & (
    | { kind?: "plain"; icon?: IconName }
    | { kind: LabelKind; icon: IconName }
  ),
) {
  const kind = props.kind ?? "plain";
  return (
    <span className={join("w-label", kind !== "plain" && `w-label-${kind}`)}>
      {props.icon && <Icon name={props.icon} size={13} />}
      {props.children}
    </span>
  );
}

export const connectionStates = {
  online: { word: "Online", kind: "good" },
  offline: { word: "Offline", kind: "plain" },
  disconnected: { word: "Disconnected", kind: "plain" },
} as const satisfies Record<string, { word: string; kind: LabelKind }>;

export type ConnectionStateName = keyof typeof connectionStates;

/** Whether something like a computer is connected: one word and one shape for each state. */
export function ConnectionState(props: { state: ConnectionStateName }) {
  const { word, kind } = connectionStates[props.state];
  return (
    <Label kind={kind} icon={props.state}>
      {word}
    </Label>
  );
}

export const runStates = {
  waiting: { word: "Waiting", kind: "plain" },
  working: { word: "Working", kind: "active" },
  "needs-you": { word: "Needs you", kind: "needs-you" },
  finished: { word: "Finished", kind: "good" },
  failed: { word: "Failed", kind: "problem" },
  stopped: { word: "Stopped", kind: "plain" },
  interrupted: { word: "Interrupted", kind: "problem" },
  // The server can't be reached, and it hadn't ended when the page last heard of it.
  unknown: { word: "Unknown", kind: "plain" },
} as const satisfies Record<string, { word: string; kind: LabelKind }>;

export type RunStateName = keyof typeof runStates;

/** The state of an agent's run: one word and one shape for each of the seven states, and for not knowing it. */
export function RunState(props: { state: RunStateName }) {
  const { word, kind } = runStates[props.state];
  return (
    <Label kind={kind} icon={props.state}>
      {word}
    </Label>
  );
}

/** How many things wait for the person. Shows nothing when nothing waits. */
export function NeedsYouCount(props: { count: number }) {
  if (props.count < 1) return null;
  return (
    <span className="w-needs-count">
      {props.count}
      <span className="w-hidden-text"> waiting for you</span>
    </span>
  );
}

/** A decision that waits for the person. The facts stand above the buttons. */
export function NeedsYouCard(props: {
  title: string;
  /** For a card that opens after a click: the page can put the keyboard on its title. */
  titleRef?: Ref<HTMLHeadingElement>;
  /** The line above says "Needs you" already. */
  saidAbove?: boolean;
  children: ReactNode;
  actions: ReactNode;
}) {
  const id = useId();
  return (
    <section className="w-needs-card" aria-labelledby={id}>
      <div className="w-needs-card-head">
        {!props.saidAbove && (
          <Label kind="needs-you" icon="needs-you">
            Needs you
          </Label>
        )}
        <h3
          className="w-needs-card-title"
          id={id}
          ref={props.titleRef}
          tabIndex={props.titleRef ? -1 : undefined}
        >
          {props.title}
        </h3>
      </div>
      {props.children}
      <Buttons>{props.actions}</Buttons>
    </section>
  );
}

/** One fact with its name, like "Where: on your computer". */
export function Fact(props: { name: ReactNode; children: ReactNode }) {
  return (
    <p className="w-fact">
      <span className="w-fact-name">{props.name}</span>
      {props.children}
    </p>
  );
}

/** A soft frame around things that belong together. */
export function Card(props: { soft?: boolean; children: ReactNode }) {
  return (
    <div className={join("w-card", props.soft && "w-card-soft")}>
      {props.children}
    </div>
  );
}

/** What a list row hands to the link it is drawn with. */
export type RowLinkProps = {
  href: string;
  className: string;
  "aria-current"?: "page";
  children: ReactNode;
};

/**
 * One line to choose in a list, like a channel. A plain page gets a plain link. The product
 * passes its own link as "link", so a click opens the page without loading everything again.
 */
export function ListRow(props: {
  href: string;
  current?: boolean;
  /** Something here is new for the person. Shows a heavier name, a dot and the word "New". */
  unread?: boolean;
  /** Among what is new, something mentions the person. The sign stands in place of "New". */
  mention?: boolean;
  /** Something set aside, like a closed direct message. A word in "end" says what it is. */
  quiet?: boolean;
  end?: ReactNode;
  link?: ComponentType<RowLinkProps>;
  children: ReactNode;
}) {
  const Link = props.link ?? "a";
  return (
    <Link
      className={join(
        "w-row",
        props.unread && "w-row-unread",
        props.quiet && "w-row-quiet",
      )}
      href={props.href}
      aria-current={props.current ? "page" : undefined}
    >
      {props.children}
      {(props.unread || props.mention || props.end) && (
        <span className="w-row-end">
          {props.mention && <MentionSign />}
          {props.unread && !props.mention && (
            <span className="w-row-new">
              <Icon name="new" size={12} />
              New
            </span>
          )}
          {props.end}
        </span>
      )}
    </Link>
  );
}

/** Says in a row that something new there mentions the person. */
export function MentionSign() {
  return (
    <span className="w-row-mention" title="Mentions you">
      <span aria-hidden="true">@</span>
      <span className="w-hidden-text"> Mentions you</span>
    </span>
  );
}

/** The list of what waits for a person in their inbox. */
export function InboxList(props: { name: string; children: ReactNode }) {
  return (
    <ul className="w-inbox" aria-label={props.name}>
      {props.children}
    </ul>
  );
}

/**
 * One thing in the inbox: who did what, where and when, and the text. "action" is the button,
 * "Done" at first. When it is done, the row is quieter, says "Done", and the button takes
 * it back.
 */
export function InboxRow(props: {
  ref?: Ref<HTMLLIElement>;
  /** The sign of the person or the agent. */
  sign: ReactNode;
  who: string;
  /** What happened, like "mentioned you". */
  what: string;
  /** The link to the place, like a channel. The row writes "in" before it. */
  where?: ReactNode;
  when: ReactNode;
  done?: boolean;
  action: ReactNode;
  /** The text of the message. */
  children: ReactNode;
}) {
  return (
    <li
      ref={props.ref}
      className={join("w-inbox-row", props.done && "w-inbox-done")}
    >
      {props.sign}
      <div className="w-inbox-rest">
        <div className="w-inbox-main">
          <p className="w-inbox-head">
            <span className="w-inbox-what">
              <span
                className="w-inbox-who"
                dir={hasRightToLeft(props.who) ? "auto" : undefined}
              >
                {props.who}
              </span>{" "}
              {props.what}
              {props.where && <> in {props.where}</>}
            </span>{" "}
            <span className="w-inbox-when">{props.when}</span>
          </p>
          <div className="w-inbox-text">{props.children}</div>
        </div>
        <div className="w-inbox-action">
          {props.done && (
            <Label kind="good" icon="finished">
              Done
            </Label>
          )}
          {props.action}
        </div>
      </div>
    </li>
  );
}

/** The line in a list of messages where the new ones start. */
export function NewLine() {
  return (
    // biome-ignore lint/a11y/useSemanticElements: an <hr> can't hold the word
    <div className="w-new-line" role="separator" aria-label="New messages">
      <Icon name="new" size={12} />
      New
    </div>
  );
}

/**
 * The slim bar on top of a narrow screen: the sign, where the person is, and the button
 * that opens the menu over the page. The button says how much waits behind it.
 * With "phoneOnly" it is hidden on a wide screen, where the menu stands at the side.
 */
export function PhoneBar(props: {
  place: string;
  /** How many things wait for the person, as beside the inbox. */
  waiting?: number;
  /** Something in the menu is new. It's only said while nothing waits. */
  unread?: boolean;
  /** A message couldn't be sent. The menu says where. */
  unsent?: boolean;
  open: boolean;
  /** The id of the menu that the button opens. */
  menuId: string;
  onMenu: () => void;
  buttonRef?: Ref<HTMLButtonElement>;
  phoneOnly?: boolean;
}) {
  const waiting = props.waiting ?? 0;
  return (
    <div className={join("w-phone-bar", props.phoneOnly && "w-phone-only")}>
      <Logo size={24} />
      <span className="w-phone-place">{props.place}</span>
      <Button
        ref={props.buttonRef}
        aria-expanded={props.open}
        aria-controls={props.menuId}
        onClick={props.onMenu}
      >
        Menu
        {props.unsent && <span className="w-phone-unsent">Not sent</span>}
        <NeedsYouCount count={waiting} />
        {waiting < 1 && props.unread && (
          <span className="w-row-new">
            <Icon name="new" size={8} />
            New
          </span>
        )}
      </Button>
    </div>
  );
}

/** The dark list at the side of the product, with the ways to go. */
export function SideList(props: { name: string; children: ReactNode }) {
  return (
    <nav className="w-side-list" aria-label={props.name}>
      {props.children}
    </nav>
  );
}

/**
 * A channel's name in a heading or a list. A small sign stands in front: the # of a channel,
 * or the lock of a private one, which a screen reader calls "Private". Both are as big as
 * the text, so names stand in one line below each other. Screen readers hear "# general".
 * In running text, write "#general" as plain text instead.
 */
export function ChannelName(props: { name: string; private?: boolean }) {
  return (
    <span className="w-channel-name">
      <Icon name={props.private ? "private" : "channel"} />
      <span>
        <span className="w-hidden-text"># </span>
        {shownName(props.name)}
        {props.private && <span className="w-hidden-text"> Private</span>}
      </span>
    </span>
  );
}

/**
 * The heading of a group in the side list. "end" can hold one small sign to add something
 * to the group, such as a plus for a new message: a link or a button with the class
 * `w-side-add`, with its name in `aria-label` and in `title`.
 */
export function SideHeading(props: { children: ReactNode; end?: ReactNode }) {
  if (!props.end) return <h2 className="w-side-heading">{props.children}</h2>;
  return (
    <div className="w-side-heading w-side-heading-with-end">
      <h2>{props.children}</h2>
      {props.end}
    </div>
  );
}

/**
 * What opens beside the page, like a thread. The page gives it its place and its height:
 * beside the page, or over it on a narrow screen ("above" adds the shadow for that).
 * Only the body scrolls; the head, the place under the title and the foot stay.
 */
export function SidePanel(props: {
  title: string;
  /** Closes the panel. Without it there is no Close button and Escape does nothing. */
  onClose?: () => void;
  above?: boolean;
  /** Buttons for the whole panel. They stand in its head, under the title and "Close". */
  actions?: ReactNode;
  /** Let the title and the controls under it scroll with the body. */
  scrollHead?: boolean;
  /** A button and what it opens under the title. */
  top?: ReactNode;
  foot?: ReactNode;
  /** Gets the body, the only element that scrolls. */
  bodyRef?: Ref<HTMLDivElement>;
  /** Gets the title. It can take the focus when nothing inside can. */
  titleRef?: Ref<HTMLHeadingElement>;
  /** For the page's own class, which places the panel. */
  className?: string;
  children: ReactNode;
}) {
  const { onClose } = props;
  useEffect(() => {
    if (!onClose) return;
    const close = (event: globalThis.KeyboardEvent) => {
      // Escape first ends what is open inside, such as an edit, or picking a Japanese word.
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (!event.isComposing && event.keyCode !== 229) onClose();
    };
    window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [onClose]);

  const head = (
    <>
      <header className="w-panel-head">
        <h2 className="w-panel-title" ref={props.titleRef} tabIndex={-1}>
          {props.title}
        </h2>
        {props.actions && (
          <div className="w-panel-actions">{props.actions}</div>
        )}
        {onClose && <Button onClick={onClose}>Close</Button>}
      </header>
      {props.top && <div className="w-panel-top">{props.top}</div>}
    </>
  );

  return (
    <aside
      className={join(
        "w-panel",
        props.above && "w-panel-above",
        props.className,
      )}
      aria-label={props.title}
    >
      {!props.scrollHead && head}
      <div className="w-panel-body" ref={props.bodyRef}>
        {props.scrollHead && head}
        {props.children}
      </div>
      {props.foot && <div className="w-panel-foot">{props.foot}</div>}
    </aside>
  );
}

/** Optional help beside a problem, supplied by the page that knows what it means. */
export const ProblemHelp = createContext<ComponentType<{ message: string }>>(
  () => null,
);

export function Help({ message }: { message: string }) {
  const Action = useContext(ProblemHelp);
  return <Action message={message} />;
}

const noteIcons = {
  plain: "about",
  good: "finished",
  problem: "failed",
  warning: "about",
} as const;

/**
 * One or two sentences beside the work. A problem is read out at once. A warning is what
 * people must read before they go on: it has a frame, and it is not for things that went wrong.
 */
export function Note(props: {
  id?: string;
  kind?: "plain" | "good" | "problem" | "warning";
  children: ReactNode;
}) {
  const kind = props.kind ?? "plain";
  return (
    <>
      <p
        id={props.id}
        className={join("w-note", kind !== "plain" && `w-note-${kind}`)}
        role={kind === "problem" ? "alert" : undefined}
      >
        <Icon name={noteIcons[kind]} />
        <span>{props.children}</span>
      </p>
      {(kind === "problem" || kind === "plain") &&
        Children.map(props.children, (child) =>
          typeof child === "string" ? <Help message={child} /> : null,
        )}
    </>
  );
}

type StateProps = {
  title: string;
  /** The level of the title's heading. Right under a page's h1 it is 2. Without it: 3. */
  level?: 2 | 3 | 4;
  children: ReactNode;
  action?: ReactNode;
  picture?: ReactNode;
  /** "left" is for a page whose title and form stand on the left. Without it: in the middle. */
  align?: "left";
};

/** An area with nothing in it yet. Says what belongs here and how to start. */
export function EmptyState(props: StateProps) {
  const Heading = `h${props.level ?? 3}` as const;
  return (
    <div className={join("w-state", props.align && "w-state-left")}>
      {props.picture}
      <Heading className="w-state-title">{props.title}</Heading>
      <p className="w-state-text">{props.children}</p>
      {props.action && <Buttons>{props.action}</Buttons>}
    </div>
  );
}

/** An area that could not be shown. Says what happened and what the person can do. */
export function ErrorState(props: StateProps) {
  const Heading = `h${props.level ?? 3}` as const;
  return (
    <div
      className={join("w-state", props.align && "w-state-left")}
      role="alert"
    >
      {props.picture ?? <BrokenLine width={200} />}
      <Heading className="w-state-title">{props.title}</Heading>
      <p className="w-state-text">{props.children}</p>
      {props.action && <Buttons>{props.action}</Buttons>}
    </div>
  );
}

const patience = 500; // milliseconds

/** Whether half a second has passed. Anything faster would only flash. */
function useLate(): boolean {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), patience);
    return () => clearTimeout(timer);
  }, []);
  return late;
}

/** An area that is still on its way, such as "Loading Acme…". It shows after half a second. */
export function LoadingState(props: {
  align?: StateProps["align"];
  children: ReactNode;
}) {
  const late = useLate();
  // The place is always there, so that a screen reader hears the words when they come.
  return (
    <div className={join("w-state", props.align && "w-state-left")}>
      <div role="status">
        {late && (
          <p className="w-state-text w-loading">
            <Icon name="working" /> {props.children}
          </p>
        )}
      </div>
    </div>
  );
}

/** Gray lines in the place of a menu that is still on its way. Only a picture of it. */
export function LoadingLines() {
  const late = useLate();
  return (
    late && (
      <div className="w-loading-lines" aria-hidden="true">
        {[70, 45, 60, 80, 50, 65].map((width) => (
          <span key={width} style={{ width: `${width}%` }} />
        ))}
      </div>
    )
  );
}
