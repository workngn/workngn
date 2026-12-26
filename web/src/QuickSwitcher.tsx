import {
  type KeyboardEvent,
  type ReactNode,
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { createPortal, flushSync } from "react-dom";
import { useLocation, useNavigate } from "react-router";
import type { Channel } from "./channels";
import { useCloseWithBack } from "./closeWithBack";
import { asTyped, Button, GroupSign, Icon, Note, PersonSign } from "./design";
import type { Conversation, Direct } from "./direct";
import { limitInput } from "./excess";
import { focusOn } from "./focus";
import type { Live } from "./live";
import { personChat } from "./MessagePerson";
import type { MemberList, Members } from "./members";
import type { Project } from "./projects";
import {
  findPlaces,
  type Jump,
  lastPlaces,
  placeAt,
  placesOf,
  ticketPlace,
  workspacePlaces,
} from "./quickSwitch";
import { formSave } from "./SaveFeedback";
import {
  createSearch,
  emptyTitle,
  mostSigns,
  onlySigns,
  readSearch,
  type TicketsView,
  unquoted,
} from "./search";
import { hint, isShortcut, keyText, onMac } from "./shortcuts";
import type { Ticket, Tickets } from "./tickets";
import { useAnswer } from "./useAnswer";
import { useOpenOverPage } from "./useOpenOverPage";
import type { Workspace } from "./workspaces";
import "./quickSwitch.css";

type WindowProps = {
  /** Closes the window, and the keyboard goes back to where it was. */
  onClose: () => void;
  /** Goes to an address, and closes the window. */
  onJump: (to: string, state?: object) => void;
};

/**
 * The button that opens the window with the places, and the keys that do the same on every page.
 * The window lies over the page, so nothing below it changes and nothing that was typed is lost.
 */
function Switcher(props: { children: (window: WindowProps) => ReactNode }) {
  const [open, setOpen] = useOpenOverPage();
  const button = useRef<HTMLButtonElement>(null);
  const goBack = useRef(() => {}); // to what had the focus
  const jump = useJump();

  // At once, because a phone only shows its keyboard as a direct answer to a tap.
  const show = useCallback(
    (from: Element | null) => {
      goBack.current = wayBackTo(from);
      flushSync(() => setOpen(true));
    },
    [setOpen],
  );
  const close = useCallback(() => {
    flushSync(() => setOpen(false));
    goBack.current();
  }, [setOpen]);
  useCloseWithBack(open, close);

  useEffect(() => {
    const onKey = (event: globalThis.KeyboardEvent) => {
      if (!isShortcut(event, onMac)) return;
      event.preventDefault(); // some browsers go to their own search
      if (event.repeat) return;
      if (open) close();
      else show(document.activeElement);
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [open, show, close]);

  return (
    <div className="jump-opener">
      <Button
        ref={button}
        aria-haspopup="dialog"
        {...hint("jump")}
        onClick={() => show(button.current)}
      >
        Jump to…
        <span className="jump-keys" aria-hidden="true">
          {keyText("jump")}
        </span>
      </Button>
      {open &&
        // The menu around the button is hidden on a phone, and the window must not be.
        createPortal(
          props.children({
            onClose: close,
            onJump: (to, state) => {
              setOpen(false);
              jump(to, state);
            },
          }),
          document.body,
        )}
    </div>
  );
}

export function useJump(writing = false) {
  const navigate = useNavigate();
  const { key: visit } = useLocation();
  const jumped = useRef(false);

  // biome-ignore lint/correctness/useExhaustiveDependencies: every visit can be the end of a jump
  useEffect(() => {
    if (!jumped.current) return;
    jumped.current = false;
    return focusOnPage(writing);
  }, [visit, writing]);

  return (to: string, state?: object) => {
    jumped.current = true;
    navigate(to, { state });
  };
}

/** Remembers where the keyboard is, in a text also the exact spot. */
function wayBackTo(element: Element | null) {
  if (!(element instanceof HTMLElement)) return () => {};
  const text = element instanceof HTMLTextAreaElement && {
    from: element.selectionStart,
    to: element.selectionEnd,
  };
  return () => {
    // Chrome gives the focus back by itself, but leaves the cursor in the window that is gone.
    // Letters would then go nowhere, until the box gets the focus anew.
    element.blur();
    element.focus({ preventScroll: true });
    if (text && element instanceof HTMLTextAreaElement)
      element.setSelectionRange(text.from, text.to);
  };
}

/**
 * Gives the keyboard a place on the page that just opened. With a mouse that is the box to write in,
 * as soon as the messages are there. On a phone, its keyboard would cover half of what people came
 * to read. Answers with what ends the waiting.
 */
function focusOnPage(writing: boolean) {
  const start =
    document.querySelector<HTMLElement>("main h1") ??
    document.querySelector("main");
  focusOn(start);
  if (!writing && !window.matchMedia("(hover: hover)").matches) return;
  const look = () => {
    // Whoever is elsewhere by now stays there.
    if (document.activeElement !== start) return watch.disconnect();
    const box = document.querySelector<HTMLElement>(
      "main .channel > .below textarea",
    );
    if (!box) return;
    box.focus({ preventScroll: true });
    watch.disconnect();
  };
  const watch = new MutationObserver(look);
  watch.observe(document.body, { subtree: true, childList: true });
  look();
  return () => watch.disconnect();
}

/** Outside a workspace, it leads to the person's workspaces. */
export function HomeSwitcher({ workspaces }: { workspaces: Workspace[] }) {
  if (workspaces.length === 0) return null;
  const places = workspacePlaces(workspaces);
  return (
    <Switcher>
      {(window) => <HomeWindow {...window} places={places} />}
    </Switcher>
  );
}

function HomeWindow({ places, ...window }: WindowProps & { places: Jump[] }) {
  const [typed, setTyped] = useState("");
  return (
    <JumpWindow
      {...window}
      label="Jump to a workspace"
      typed={typed}
      onType={setTyped}
      places={typed.trim() ? findPlaces(places, typed, []) : places}
      onPick={({ to }) => to && window.onJump(to)}
    />
  );
}

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  workspaceId: string;
  accountId: string;
  channels: Channel[];
  conversations: Conversation[];
  projects: Project[];
  workspaces: Workspace[]; // the other ones
  members: Members;
  direct: Direct;
  tickets: Tickets;
  live: Live;
  onSessionEnded: () => void;
};

/** Inside a workspace, it leads to everything the person can see there. */
export function WorkspaceSwitcher(props: Props) {
  const { workspaceId, accountId } = props;
  const { pathname } = useLocation();
  const here = placeAt(pathname);
  useEffect(() => {
    if (here) lastPlaces.add(accountId, workspaceId, here);
  }, [accountId, workspaceId, here]);
  return (
    <Switcher>
      {(window) => <WorkspaceWindow {...props} {...window} here={here} />}
    </Switcher>
  );
}

const pause = 150; // milliseconds without a new letter, before the server is asked
const mostLast = 8;
const isProblem = (answer: { ok: boolean }) => !answer.ok;
/** What was found, and for which words. */
type FoundTickets = TicketsView & { words: string };

function WorkspaceWindow(
  props: Props & WindowProps & { here: string | undefined },
) {
  const { base, workspaceId, accountId, onSessionEnded } = props;
  const { projects, tickets, live, here } = props;
  const [typed, setTyped] = useState("");
  const words = typed.trim();
  const [asked, setAsked] = useState("");
  useEffect(() => {
    const timer = setTimeout(() => setAsked(words), pause);
    return () => clearTimeout(timer);
  }, [words]);

  const [members, , reloadMembers] = useAnswer<MemberList>(
    props.members.list,
    isProblem,
  );
  const search = useMemo(
    () =>
      createSearch(
        window.location.origin,
        workspaceId,
        accountId,
        onSessionEnded,
      ),
    [workspaceId, accountId, onSessionEnded],
  );
  const find = useCallback(
    async (): Promise<FoundTickets> => ({
      ...(asked
        ? await search.findTickets(readSearch({ words: asked }))
        : { ok: true, tickets: [], earlier: false }),
      words: asked,
    }),
    [search, asked],
  );
  const [saved, , reloadFound, failure] = useAnswer(find, isProblem);
  const found = failure ?? saved;

  const [last] = useState(() => lastPlaces.of(accountId, workspaceId));
  const loadLast = useCallback(async () => {
    const ids = last
      .filter((key) => key.startsWith("t/") && key !== here)
      .slice(0, mostLast)
      .map((key) => key.slice(2));
    const all = await Promise.all(ids.map(tickets.get));
    return {
      ok: true,
      tickets: all.flatMap((one) => (one.ok ? [one.ticket] : [])),
    };
  }, [last, here, tickets]);
  const [lastTickets, , reloadLast] = useAnswer(loadLast, isProblem);

  // Whatever the person loses meanwhile goes away here too.
  useEffect(
    () =>
      live.subscribe(({ kind }) => {
        if (kind === "members" || kind === "reload") reloadMembers();
        if (["tickets", "projects", "channels", "reload"].includes(kind)) {
          reloadFound();
          reloadLast();
        }
      }),
    [live, reloadMembers, reloadFound, reloadLast],
  );

  const known = placesOf({
    ...props,
    people: members?.ok ? members.members : [],
  });
  const asPlaces = (list: Ticket[]) =>
    list.flatMap((ticket) => ticketPlace(base, ticket, projects) ?? []);
  let places: Jump[] = [];
  let looking = !members;
  if (words) {
    // What was found for other words could be the wrong ticket for a quick Enter.
    const fresh = found?.words === words ? found : undefined;
    looking ||= !fresh;
    const those = fresh?.ok ? asPlaces(fresh.tickets) : [];
    const wanted = unquoted(words).toUpperCase();
    const exact = those.filter(
      ({ number }) => number === wanted || number?.replace("-", "") === wanted,
    );
    places = [
      ...exact,
      ...findPlaces(known, words, last),
      ...those.filter((one) => !exact.includes(one)),
    ];
  } else if (lastTickets) {
    const all = [...known, ...asPlaces(lastTickets.tickets)];
    places = last
      .filter((key) => key !== here)
      .flatMap((key) => all.find((one) => one.key === key) ?? [])
      .slice(0, mostLast);
  } else looking = true;

  const [problem, setProblem] = useState("");
  const [starting, setStarting] = useState(false);
  const closed = useRef(false);
  useLayoutEffect(() => {
    closed.current = false;
    return () => {
      closed.current = true;
    };
  }, []);
  async function pick({ to, start }: Jump) {
    if (starting) return;
    if (to) return props.onJump(to);
    if (!start) return;
    // Nobody else sees the conversation before its first message.
    setStarting(true);
    setProblem("");
    const chat = personChat(props, props.onJump);
    const result = await chat.start(start);
    if (closed.current) return;
    setStarting(false);
    if (!result.ok) return setProblem(result.message);
    chat.open(result);
  }

  const problems = [
    problem,
    members && !members.ok && `People can't be shown. ${members.message}`,
    words &&
      found?.words === words &&
      !found.ok &&
      `Tickets can't be searched. ${found.message}`,
  ].filter(Boolean);
  return (
    <JumpWindow
      starting={starting}
      onClose={props.onClose}
      label="Jump to a channel, person, project or ticket"
      hint="A ticket's number works too, such as APP-12."
      typed={typed}
      onType={(text) => {
        setTyped(text);
        setProblem("");
      }}
      heading={words ? undefined : "Used last"}
      empty="The places you open will stand here. Type to find any other."
      places={places}
      looking={looking}
      problem={problems.join(" ")}
      onPick={pick}
    />
  );
}

export function sayAfterPause(count: number, say: (words: string) => void) {
  const timer = setTimeout(() => say(`${count} to choose from.`), pause);
  return () => clearTimeout(timer);
}

/** Draws the window: one field, and the places below it. The focus stays in the field. */
function JumpWindow(props: {
  label: string;
  hint?: string;
  typed: string;
  onType: (typed: string) => void;
  heading?: string;
  /** What to say before anything was typed, if there is no place to show. */
  empty?: string;
  places: Jump[];
  /** An answer is still missing. */
  looking?: boolean;
  starting?: boolean;
  problem?: string;
  onPick: (place: Jump) => void;
  onClose: () => void;
}) {
  const { typed, places, looking, onPick, onClose } = props;
  const saving = formSave(!!props.starting);
  const id = useId();
  const box = useRef<HTMLDialogElement>(null);
  const field = useRef<HTMLInputElement>(null);
  const [chosen, setChosen] = useState<string>(); // by key, because more places can arrive
  const [waiting, setWaiting] = useState(false); // Enter came before the answer
  const at = Math.max(
    places.findIndex(({ key }) => key === chosen),
    0,
  );
  const active = places[at];
  const idOf = ({ key }: Jump) => `${id}-${key}`;

  useLayoutEffect(() => {
    const dialog = box.current;
    if (dialog && !dialog.open) dialog.showModal();
    field.current?.focus();
    return () => dialog?.close();
  }, []);
  const activeId = active && idOf(active);
  useEffect(() => {
    if (activeId)
      document.getElementById(activeId)?.scrollIntoView({ block: "nearest" });
  }, [activeId]);
  const pick = useRef(onPick);
  useEffect(() => {
    pick.current = onPick;
  });
  useEffect(() => {
    if (!waiting || (looking && !active)) return;
    setWaiting(false);
    if (active) pick.current(active);
  }, [waiting, looking, active]);

  function onKeyDown(event: KeyboardEvent) {
    // Enter can also end the picking of a Japanese word.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (step) {
      const next = places[(at + step + places.length) % places.length];
      setChosen(next?.key);
    } else if (event.key === "Enter") {
      if (active) onPick(active);
      else setWaiting(Boolean(looking));
    } else if (event.key === "Escape") {
      event.stopPropagation(); // a thread behind the window stays open
      onClose();
    } else return;
    event.preventDefault();
  }

  const [count, setCount] = useState("");
  // biome-ignore lint/correctness/useExhaustiveDependencies: each letter restarts the pause even if the count stays the same
  useEffect(() => {
    setCount("");
    if (!looking && places.length)
      return sayAfterPause(places.length, setCount);
  }, [typed, looking, places.length]);

  let said = looking && !props.problem ? "Looking…" : "";
  if (active) said = count;
  else if (!looking && !props.problem)
    said = typed.trim()
      ? onlySigns(typed)
        ? `${emptyTitle(typed)}.`
        : "Nothing found. You only find what you can see."
      : (props.empty ?? "");
  return (
    <dialog
      ref={box}
      className="jump"
      aria-label="Jump to"
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onMouseDown={(event) => event.target === event.currentTarget && onClose()}
    >
      <div className="jump-inside">
        <div className="jump-head">
          <label className="w-field-label" htmlFor={id}>
            {props.label}
          </label>
          <Button large onClick={onClose}>
            Close
          </Button>
        </div>
        <input
          ref={field}
          readOnly={saving.readOnly}
          id={id}
          // Not "text", because what stands here is nothing that anyone wants to keep.
          type="search"
          className="w-field-input"
          role="combobox"
          aria-expanded={places.length > 0}
          aria-controls={`${id}-list`}
          aria-autocomplete="list"
          aria-activedescendant={activeId}
          aria-describedby={props.hint && `${id}-hint`}
          autoComplete="off"
          {...asTyped}
          enterKeyHint="go"
          value={typed}
          onChange={({ target }) => {
            props.onType(limitInput(target, mostSigns));
            setChosen(undefined);
            setWaiting(false);
          }}
          onKeyDown={onKeyDown}
        />
        {props.hint && (
          <p className="w-field-hint" id={`${id}-hint`}>
            {props.hint}
          </p>
        )}
        {saving.status}
        {props.problem && <Note kind="problem">{props.problem}</Note>}
        {places.length > 0 && (
          <>
            {props.heading && <p className="jump-heading">{props.heading}</p>}
            <ul
              className="jump-list"
              id={`${id}-list`}
              // biome-ignore lint/a11y/noNoninteractiveElementToInteractiveRole: a <select> can't show signs or be typed in
              role="listbox"
              aria-label="Places"
            >
              {places.map((place) => (
                // biome-ignore lint/a11y/useKeyWithClickEvents: the keys are on the field
                <li
                  key={place.key}
                  id={idOf(place)}
                  className="w-people-option"
                  // biome-ignore lint/a11y/noNoninteractiveElementToInteractiveRole: see above
                  role="option"
                  tabIndex={-1}
                  aria-selected={place === active}
                  // Keeps the focus in the field.
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => onPick(place)}
                >
                  <Sign place={place} />
                  <span className="jump-name">
                    {place.number && (
                      <span className="ticket-number">{place.number} </span>
                    )}
                    {place.name}
                  </span>
                  <span className="w-people-note">{place.note}</span>
                </li>
              ))}
            </ul>
          </>
        )}
        <p
          role="status"
          className={places.length > 0 ? "w-hidden-text" : "jump-said"}
        >
          {said}
        </p>
      </div>
    </dialog>
  );
}

export function Sign({ place }: { place: Jump }) {
  const { sign, name, others = 0 } = place;
  if (sign === "person") return <PersonSign name={name} small />;
  if (sign === "group") return <GroupSign count={others} small />;
  const icon = { project: "menu", workspace: "opens" } as const;
  return (
    <span className="w-people-all">
      <Icon
        name={sign === "project" || sign === "workspace" ? icon[sign] : sign}
      />
    </span>
  );
}
