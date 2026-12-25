import { type ReactNode, useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Button, Question, SendButton } from "./design";

type AskProps<Success> = {
  button: ReactNode;
  text: string;
  yes: string;
  keep: string;
  send: () => Promise<Success | { ok: false; message: string }>;
  onDone: (result: Success) => void;
  /** Gives the keyboard a new place after the button is gone. */
  onFocusLost?: () => void;
};

/** A button that asks before it takes something away. */
export function AskFirst<Success extends { ok: true }>(
  props: AskProps<Success>,
) {
  const { onFocusLost } = props;
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);

  // Someone else can do the same first. Then this is gone together with the focus, and the
  // keyboard needs a new place.
  useEffect(
    () => () => {
      if (document.activeElement === document.body) onFocusLost?.();
    },
    [onFocusLost],
  );

  if (!asking)
    return (
      <Button ref={opener} onClick={() => setAsking(true)}>
        {props.button}
      </Button>
    );
  return (
    <Question
      text={props.text}
      keep={props.keep}
      onKeep={() => {
        flushSync(() => setAsking(false));
        opener.current?.focus();
      }}
    >
      <SendButton
        kind="danger"
        send={props.send}
        onDone={(result) => {
          setAsking(false);
          props.onDone(result);
          onFocusLost?.();
        }}
      >
        {props.yes}
      </SendButton>
    </Question>
  );
}
