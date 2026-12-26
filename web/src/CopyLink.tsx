import { useEffect, useRef, useState } from "react";
import { Button, Card, Field } from "./design";

const shownFor = 3000; // milliseconds
const blockedWords =
  "Your browser blocked copying. The link is selected: copy it.";

/** Copies a link. If the browser refuses, the link is selected in the field, so the person can do it. */
export function useCopy(link: string) {
  const field = useRef<HTMLInputElement>(null);
  const [state, setState] = useState<"copied" | "blocked">();
  async function copy() {
    try {
      await navigator.clipboard.writeText(link);
      setState("copied");
      return true;
    } catch {
      // Browsers allow copying only over HTTPS or on this computer.
      field.current?.select();
      setState("blocked");
      return false;
    }
  }
  const said = state === "copied" ? "Copied." : state && blockedWords;
  return { field, said, copy };
}

/**
 * Says "Copied." for a moment on the button that was pressed, so nothing on the page moves. "onBlocked"
 * is for a browser that refuses.
 */
export function useCopyButton(
  link: string,
  onBlocked: () => void,
  label = "Copy link",
) {
  // Empty while it copies: a screen reader only reads what comes into a part that is there already.
  const [said, setSaid] = useState<"" | "Copied.">();
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  const { copy } = useCopy(link);
  async function press() {
    clearTimeout(timer.current);
    setSaid("");
    if (!(await copy())) {
      setSaid(undefined);
      onBlocked();
      return;
    }
    setSaid("Copied.");
    timer.current = setTimeout(() => setSaid(undefined), shownFor);
  }
  return {
    press,
    word: said || label,
    status: said !== undefined && (
      <span className="w-hidden-text" role="status">
        {said}
      </span>
    ),
  };
}

/** The link in a field, selected, for a browser that refuses to copy. */
export function BlockedLink(props: {
  label: string;
  link: string;
  onClose: () => void;
}) {
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    field.current?.focus();
    field.current?.select();
  }, []);
  return (
    <Card soft>
      <div className="new-link">
        <Field label={props.label} ref={field} readOnly value={props.link} />
        <Button onClick={props.onClose}>Close</Button>
        <p role="alert">{blockedWords}</p>
      </div>
    </Card>
  );
}

/** A button of its own that copies a link, such as the one of a ticket. */
export function CopyLink({ label, link }: { label: string; link: string }) {
  const button = useRef<HTMLButtonElement>(null);
  const [blocked, setBlocked] = useState(false);
  const { press, word, status } = useCopyButton(link, () => setBlocked(true));
  return (
    <>
      <Button kind="quiet" ref={button} onClick={press}>
        {word}
      </Button>
      {status}
      {blocked && (
        <BlockedLink
          label={label}
          link={link}
          onClose={() => {
            setBlocked(false);
            button.current?.focus();
          }}
        />
      )}
    </>
  );
}
