import { type Ref, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link, useNavigate } from "react-router";
import { Button, Question } from "./design";

function useQuestion<T extends HTMLElement>(when: boolean) {
  const opener = useRef<T>(null);
  const [asking, setAsking] = useState(false);
  if (asking && !when) setAsking(false);
  function keep() {
    flushSync(() => setAsking(false));
    opener.current?.focus();
  }
  return { opener, asking: asking && when, ask: () => setAsking(true), keep };
}

export function Discard(props: {
  label: string;
  /** What it's about, for a screen reader, where several stand on one page. */
  about?: string;
  question: string;
  keep: string;
  confirm?: string;
  when?: boolean;
  onDiscard: () => void;
  buttonRef?: Ref<HTMLButtonElement>;
}) {
  const { when = true, onDiscard, label } = props;
  const named = (words: string) => props.about && `${words}: ${props.about}`;
  const { opener, asking, ask, keep } = useQuestion<HTMLButtonElement>(when);
  if (!asking)
    return (
      <Button
        ref={opener}
        aria-label={named(label)}
        onClick={when ? ask : onDiscard}
      >
        {label}
      </Button>
    );
  return (
    <Question
      text={props.question}
      detail="Only your unsaved work is lost. You can't undo this."
      keep={props.keep}
      onKeep={keep}
    >
      <Button
        kind="danger"
        ref={props.buttonRef}
        aria-label={named(props.confirm ?? label)}
        onClick={onDiscard}
      >
        {props.confirm ?? label}
      </Button>
    </Question>
  );
}

export function CancelChanges({
  to,
  state,
  changed,
  onDiscard,
}: {
  to: string;
  state?: unknown; // for the page that it leads to
  changed: boolean;
  onDiscard: () => void;
}) {
  const navigate = useNavigate();
  const { opener, asking, ask, keep } = useQuestion<HTMLAnchorElement>(changed);
  if (!asking)
    return (
      <Link
        className="w-button"
        to={to}
        state={state}
        ref={opener}
        onClick={(event) => {
          if (!changed) return onDiscard();
          event.preventDefault();
          ask();
        }}
      >
        Cancel
      </Link>
    );
  return (
    <Question
      text="Discard your unsaved changes?"
      detail="Saved changes stay. You can't undo this."
      keep="Keep editing"
      onKeep={keep}
    >
      <Button
        kind="danger"
        onClick={() => {
          onDiscard();
          navigate(to, { state });
        }}
      >
        Discard changes
      </Button>
    </Question>
  );
}
