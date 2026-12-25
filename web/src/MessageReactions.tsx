import {
  type ComponentProps,
  type KeyboardEvent,
  useContext,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { Button, Buttons, Field } from "./design";
import { Say } from "./JustArrived";
import { commonEmoji, type Reaction, whoReacted } from "./reactions";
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
 * without pressing, so it gets a button for the names.
 */
export function Reactions(props: Props) {
  const { reactions, me, canReact, onChoose, onFocusLost } = props;
  const [high, setHigh] = useState(false); // then there is more room for the names below
  const [open, setOpen] = useState(false);
  const names = useId();
  const look = ({ currentTarget }: { currentTarget: Element }) =>
    setHigh(currentTarget.getBoundingClientRect().top < window.innerHeight / 2);
  return (
    <>
      <div className={high ? "reactions reactions-high" : "reactions"}>
        {reactions.map(({ emoji, people }) => {
          const mine = people.some(({ id }) => id === me);
          const who = whoReacted(people, me);
          return (
            <ReactionButton
              key={emoji}
              onFocusLost={onFocusLost}
              aria-pressed={mine}
              aria-label={`${emoji} ${who}`}
              aria-disabled={canReact ? undefined : true}
              onPointerEnter={look}
              onFocus={look}
              onClick={() => canReact && onChoose(emoji, !mine)}
            >
              {emoji} {people.length}
              <span className="reaction-who">{who}</span>
            </ReactionButton>
          );
        })}
        <Button
          kind="quiet"
          className="reaction-names-button"
          aria-expanded={open}
          aria-controls={open ? names : undefined}
          onClick={() => setOpen(!open)}
        >
          {open ? "Hide names" : "Show names"}
        </Button>
      </div>
      {open && (
        <ul className="reaction-names" id={names} aria-label="Who reacted">
          {reactions.map(({ emoji, people }) => (
            <li key={emoji}>
              {emoji} {whoReacted(people, me)}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

type ReactionButtonProps = ComponentProps<"button"> & {
  onFocusLost: () => void;
};

function ReactionButton({ onFocusLost, ...rest }: ReactionButtonProps) {
  const button = useRef<HTMLButtonElement>(null);
  const lost = useRef(onFocusLost);
  lost.current = onFocusLost;
  useLayoutEffect(() => {
    const { current } = button;
    // Someone else can take the last one back while the keyboard is on it. This runs just
    // before the button leaves the page.
    return () => {
      if (current && current === document.activeElement) lost.current();
    };
  }, []);
  return <Button ref={button} className="reaction" {...rest} />;
}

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
    for (;;) {
      const { wanted } = mine;
      const result = await send(emoji, wanted);
      if (result.ok && mine.wanted !== wanted) continue; // clicked again meanwhile
      sending.current.delete(emoji);
      show();
      if (!result.ok) setProblem(result.message);
      else if (wanted) say("Reaction added.");
      return result.ok;
    }
  }
  function react(emoji: string, wanted: boolean): Promise<boolean> {
    setProblem("");
    let mine = sending.current.get(emoji);
    if (mine) mine.wanted = wanted;
    else {
      mine = { wanted, done: Promise.resolve(false) };
      sending.current.set(emoji, mine);
      mine.done = sendLatest(emoji, mine);
    }
    show();
    return mine.done;
  }
  return { react, wishes, problem, forget: () => setProblem("") };
}
