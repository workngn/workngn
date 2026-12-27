import {
  type KeyboardEvent,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { Button, Buttons, Field } from "./design";
import { onFocusLost } from "./focus";
import { Say } from "./JustArrived";
import {
  commonEmoji,
  plain,
  type Reaction,
  reactionPreview,
  whoReacted,
} from "./reactions";
import "./reactions.css";

type Props = {
  reactions: Reaction[];
  me: string;
  canReact: boolean;
  onChoose: (emoji: string, wanted: boolean) => void;
  /** Called when the button with the keyboard's focus goes away. */
  onFocusLost: () => void;
};

/**
 * The emoji under a message. The names show when the pointer or the keyboard is on one. So
 * the buttons are there for everyone, also for people who can't react. A finger can't point
 * without pressing, so it gets a button for the names. After many names, everyone gets that
 * button, because the emoji then shows only the first ones.
 */
export function Reactions(props: Props) {
  const { reactions, me, canReact, onChoose } = props;
  const follow = (button: HTMLButtonElement | null) =>
    onFocusLost(button, props.onFocusLost);
  const [high, setHigh] = useState(false); // then there is more room for the names below
  const [open, setOpen] = useState(false);
  const names = useId();
  const many = reactions.some(({ people }) => people.length > reactionPreview);
  const saving = reactions.filter((one) => one.pending).map((one) => one.emoji);
  const look = ({ currentTarget }: { currentTarget: Element }) =>
    setHigh(currentTarget.getBoundingClientRect().top < window.innerHeight / 2);
  return (
    <>
      <div className={high ? "reactions reactions-high" : "reactions"}>
        {reactions.map(({ emoji, people }) => {
          const mine = people.some(({ id }) => id === me);
          const who = whoReacted(people, me);
          return (
            <Button
              className="reaction"
              key={emoji}
              ref={follow}
              aria-pressed={mine}
              aria-label={`${emoji} ${who}`}
              aria-disabled={canReact ? undefined : true}
              onPointerEnter={look}
              onFocus={look}
              onClick={() => canReact && onChoose(emoji, !mine)}
            >
              {emoji} {people.length}
              <span className="reaction-who">{who}</span>
            </Button>
          );
        })}
        <Button
          kind="quiet"
          className={many ? undefined : "reaction-names-button"}
          ref={follow}
          aria-expanded={open}
          aria-controls={open ? names : undefined}
          onClick={() => setOpen(!open)}
        >
          {open ? "Hide names" : many ? "Show all names" : "Show names"}
        </Button>
        {saving.length > 0 && <Saving emoji={saving.join(" ")} />}
      </div>
      {open && (
        <ul
          className="reaction-names"
          id={names}
          aria-label="Who reacted"
          ref={showNames}
        >
          {reactions.map(({ emoji, people }) => (
            <li key={emoji}>
              {emoji} {whoReacted(people, me, "all")}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

const slow = 1000; // milliseconds. Most choices are saved long before

function Saving({ emoji }: { emoji: string }) {
  const [late, setLate] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setLate(true), slow);
    return () => clearTimeout(timer);
  }, []);
  return <output>{late && `Saving ${emoji}…`}</output>;
}

// Below the newest message, the box to write in would cover them.
const showNames = (list: HTMLElement | null) =>
  list?.scrollIntoView({ block: "nearest" });

type PickerProps = {
  problem: string;
  onChoose: (emoji: string) => void;
  onClose: () => void;
};

/** Offers a few common emoji, and a box for any other. */
export function EmojiPicker({ problem, onChoose, onClose }: PickerProps) {
  function closeOnEscape(event: KeyboardEvent) {
    if (event.key !== "Escape" || event.nativeEvent.isComposing) return;
    event.preventDefault(); // so that it doesn't close a thread too
    onClose();
  }
  return (
    <fieldset className="reaction-picker" ref={show} onKeyDown={closeOnEscape}>
      <legend className="w-hidden-text">React to this message</legend>
      <div className="reaction-choices">
        {commonEmoji.map((emoji) => (
          <Button key={emoji} onClick={() => onChoose(emoji)}>
            {emoji}
          </Button>
        ))}
      </div>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          const typed = new FormData(event.currentTarget).get("emoji");
          onChoose(String(typed).trim());
        }}
      >
        <Field
          label="Another emoji"
          hint="Use your emoji keyboard. It opens with Control+Command+Space on a Mac, and with Windows key+full stop on Windows."
          problem={problem}
          name="emoji"
          required
          autoComplete="off"
        />
        <Buttons>
          <Button type="submit">Add emoji</Button>
          <Button onClick={onClose}>Cancel</Button>
        </Buttons>
      </form>
    </fieldset>
  );
}

function show(picker: HTMLElement | null) {
  picker?.querySelector("button")?.focus({ preventScroll: true });
  picker?.scrollIntoView({ block: "nearest" }); // styles.css keeps it clear of the box to write in
}

type Sending = { wanted: boolean; done: Promise<boolean> };

/**
 * Sends the person's choices, and remembers why one failed. "wishes" has the ones on their
 * way, so that the page can show them at once. The last click on an emoji wins, and the same
 * choice twice is sent once. "react" says whether it worked in the end.
 */
export function useReacting(
  send: (
    emoji: string,
    wanted: boolean,
  ) => Promise<{ ok: true } | { ok: false; message: string }>,
) {
  const say = useContext(Say);
  const sending = useRef(new Map<string, Sending>());
  const [wishes, setWishes] = useState<[emoji: string, wanted: boolean][]>([]);
  const [problem, setProblem] = useState("");
  const show = () =>
    setWishes([...sending.current].map(([emoji, one]) => [emoji, one.wanted]));

  async function sendLatest(emoji: string, mine: Sending) {
    // When switching, keep the old choice on the server until the new one sticks.
    if (!mine.wanted) {
      const adding = [...sending.current.values()].find((one) => one.wanted);
      if (adding && !(await adding.done) && !mine.wanted) {
        sending.current.delete(plain(emoji));
        show();
        return false;
      }
    }
    for (;;) {
      const { wanted } = mine;
      const result = await send(emoji, wanted);
      // A lost reply can still mean the first choice took effect.
      if (mine.wanted !== wanted) continue;
      sending.current.delete(plain(emoji));
      show();
      if (!result.ok) setProblem(result.message);
      else if (wanted) say("Reaction added.");
      return result.ok;
    }
  }
  function react(emoji: string, wanted: boolean): Promise<boolean> {
    setProblem("");
    const key = plain(emoji);
    let mine = sending.current.get(key);
    if (mine) mine.wanted = wanted;
    else {
      mine = { wanted, done: Promise.resolve(false) };
      sending.current.set(key, mine);
      mine.done = sendLatest(emoji, mine);
    }
    show();
    return mine.done;
  }
  return { react, wishes, problem, forget: () => setProblem("") };
}
