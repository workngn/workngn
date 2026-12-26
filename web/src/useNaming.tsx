import {
  type RefObject,
  useCallback,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { type Asking, whatIsAsked } from "./askingAgents";
import { Button, ChoiceField, type Choosable, useMentionList } from "./design";
import {
  type Chosen,
  choose,
  follow,
  inCode,
  toldBy,
  typedOutsiders,
  type Written,
} from "./naming";
import { nameInList, type Somebody } from "./people";
import { type Nameable, WhoToNameContext } from "./whoToName";

type Options = {
  field: RefObject<HTMLTextAreaElement | null>;
  channelId: string;
  /** The box is in a thread. */
  reply?: boolean;
  /** What is in the box at first. */
  start: Written;
  /** Who knows already, from before an edit. The server doesn't tell them again. */
  known?: Chosen[];
  /** For a new message, which can ask an agent: whether files go with it. An edit asks nobody. */
  asks?: { files: boolean; onChoice: () => void };
};

/**
 * Lets people choose a name after "@" in a box to write in, and remembers who was meant. The
 * box keeps its own text, so call "changed" whenever it changes.
 */
export function useNaming(options: Options) {
  const { field, channelId, reply, start, known = [], asks } = options;
  const { live, whoToName, reach } = useContext(WhoToNameContext);
  const written = useRef(start);
  const picked = useRef<Choosable>(undefined);
  const id = useId();
  const [names, setNames] = useState(start.names);
  const [{ offered: all, outside, agents, readers, silent = [] }, setPeople] =
    useState<Nameable>(nobody);
  const [text, setText] = useState(start.text);
  const [missed, setMissed] = useState<Somebody[]>([]); // by the message just sent
  const [asking, setAsking] = useState(false);
  const [projectId, setProjectId] = useState(""); // for an agent that reads several here
  const [code, setCode] = useState(false); // "@" means nobody there

  const request = useRef(0);
  const load = useCallback(async () => {
    const mine = ++request.current;
    const found = await whoToName(channelId);
    // Without an answer, the old ones are better.
    if (found && mine === request.current) setPeople(found);
  }, [whoToName, channelId]);
  useEffect(() => {
    // The channel list can change while the box still has focus.
    if (request.current) void load();
    return live?.subscribe(({ kind }) => {
      if (request.current && ["members", "channels", "reload"].includes(kind))
        void load();
    });
  }, [live, load]);
  const offered = asks ? all : all.filter(({ agent }) => !agent);
  // A draft can name an agent already, before anyone is in the box.
  const mustKnow = asks && !agents && names.some(({ agent }) => agent);
  useEffect(() => {
    if (mustKnow && !request.current) void load();
  }, [mustKnow, load]);

  const list = useMentionList({
    field,
    people: code ? [] : offered,
    write: (one) => {
      picked.current = one; // the box changes right after this
      return `@${one.name}`;
    },
    onType: () => {
      const box = field.current;
      if (box) setCode(inCode(box.value.slice(0, box.selectionStart)));
    },
  });

  function put(next: Written) {
    written.current = next;
    setNames(next.names);
    setText(next.text);
    setMissed([]);
    setAsking(false);
    return next;
  }
  /** Follows a change of the text, and returns what is in the box now. */
  function changed(): Written {
    const box = field.current;
    if (!box) return written.current;
    const before = written.current;
    const caret = box.selectionEnd;
    let next = follow(before.names, before.text, box.value, caret);
    const one = picked.current;
    picked.current = undefined;
    if (one) {
      const { name } = one;
      const note = one.agent ? undefined : one.note;
      const who = {
        name,
        ...(!one.everyone && { id: one.id }),
        ...(one.agent && { agent: true as const }),
      };
      next = choose(next, note ? { ...who, note } : who, caret);
    }
    return put({ text: box.value, names: next });
  }

  const inside = all.filter((one) => !one.everyone);
  const cannotSee = typedOutsiders({ text, names }, outside, inside);
  const namesAgent =
    asks && typedOutsiders({ text, names }, silent, inside).length > 0;
  const before = toldBy(known);
  const now = toldBy(names, text);
  const everyone = now.everyone && !before.everyone;
  const [others, setOthers] = useState<number>(); // in the channel, once it's known
  useEffect(() => {
    if (!everyone || !reach) return;
    let stopped = false;
    const count = async () => {
      const found = await reach(channelId);
      if (!stopped) setOthers(found);
    };
    void count();
    const stop = live?.subscribe(({ kind }) => {
      if (["members", "channels", "reload"].includes(kind)) void count();
    });
    return () => {
      stopped = true;
      stop?.();
    };
  }, [everyone, reach, channelId, live]);
  // At most so many, because whoever muted the channel doesn't hear it. Only they know that.
  const audience = others
    ? `up to ${others} ${others === 1 ? "person" : "people"} in this channel`
    : "everyone in this channel";
  const told = now.people.filter(
    (one) => !before.people.some((other) => other.id === one.id),
  );

  const asked: Asking = asks
    ? whatIsAsked(now.agents, agents, { projectId, files: asks.files })
    : { kind: "nobody" };
  const projects = "projects" in asked ? asked.projects : undefined;

  const lines = [
    asked.line,
    namesAgent && "Agents work on tickets, and don't answer in channels yet.",
    (everyone || told.length > 0) &&
      whoIsTold(everyone ? audience : undefined, told),
    cannotSee.length > 0 &&
      `${namesOf(cannotSee)} can't see this, so this doesn't tell them.`,
  ].filter(Boolean);

  return {
    load,
    list: list.list,
    onKeyDown: list.onKeyDown,
    fieldProps: {
      ...list.fieldProps,
      // Before anyone types "@", so that a quick Enter chooses a name and doesn't send.
      onFocus: load,
    },
    text,
    changed,
    /** What sending this would ask an agent. */
    asked,
    /** Only there if the agent can read several projects here. */
    projectChoice: projects && (
      <ChoiceField
        label="Project"
        value={projects.some(({ id }) => id === projectId) ? projectId : ""}
        onChange={(event) => {
          setProjectId(event.target.value);
          asks?.onChoice();
        }}
      >
        <option value="">Choose a project</option>
        {projects.map(({ id, name }) => (
          <option key={id} value={id}>
            {name}
          </option>
        ))}
      </ChoiceField>
    ),
    /** The box is empty again, after sending. */
    clear() {
      put({ text: "", names: [] });
      setMissed(cannotSee);
      setProjectId("");
    },
    written: () => written.current,
    /** Asks first if the message tells everyone. Answers true if it has to wait for that. */
    mustAsk() {
      if (everyone) setAsking(true);
      return everyone;
    },
    /** Belongs to the box, so that a screen reader reads it there. */
    describedBy: lines.length > 0 ? id : undefined,
    line: (
      <>
        {asks && readers && (
          <p className="told quiet" aria-live="polite">
            {reply && "Replies here stay together, in a thread. "}
            {readers}
          </p>
        )}
        {lines.length > 0 ? (
          <p className="told quiet" id={id}>
            {lines.join(" ")}
          </p>
        ) : (
          missed.length > 0 && (
            <p className="told quiet" role="status">
              {namesOf(missed)} can't see this, so they weren't told.
            </p>
          )
        )}
      </>
    ),
    question: (send: () => void) =>
      asking && (
        <div className="confirm">
          <p role="alert">Tell {audience}?</p>
          <Button
            onClick={() => {
              setAsking(false);
              send();
            }}
          >
            Tell everyone
          </Button>
          <Button
            // Pressing Enter twice must not answer the question.
            ref={focusOnce}
            onClick={() => {
              setAsking(false);
              field.current?.focus();
            }}
          >
            Keep writing
          </Button>
        </div>
      ),
  };
}

function focusOnce(button: HTMLButtonElement | null) {
  button?.focus();
}

const words = new Intl.ListFormat("en");
const nobody: Nameable = { offered: [], outside: [] };
const namesOf = (people: Somebody[]) =>
  words.format(people.map(({ name }) => nameInList(name)));

function whoIsTold(
  audience: string | undefined,
  people: Omit<Chosen, "start">[],
) {
  const each = people.map(({ name, note }) =>
    note ? `${nameInList(name)} (${note})` : nameInList(name),
  );
  return `This tells ${words.format(audience ? [audience, ...each] : each)}.`;
}
