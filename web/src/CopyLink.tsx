import { useEffect, useRef, useState } from "react";
import { Button, Buttons, Card, ChoiceMenu, Field } from "./design";
import { ticketBranch, titleOf } from "./ticketWords";

const shownFor = 3000; // milliseconds
const blockedWords =
  "Your browser blocked copying. The link is selected: copy it.";

export async function writeText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // Browsers allow copying only over HTTPS or on this computer.
    return false;
  }
}

/** Copies a link. If the browser refuses, the link is selected in the field, so the person can do it. */
export function useCopy(link: string) {
  const field = useRef<HTMLInputElement>(null);
  const [state, setState] = useState<"copied" | "blocked">();
  async function copy() {
    const copied = await writeText(link);
    if (!copied) field.current?.select();
    setState(copied ? "copied" : "blocked");
    return copied;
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
  const { press, said, status } = useCopyFeedback(onBlocked);
  return { press: () => press(link), word: said || label, status };
}

function useCopyFeedback(onBlocked: (text: string) => void) {
  // Empty while it copies: a screen reader only reads what comes into a part that is there already.
  const [said, setSaid] = useState<"" | "Copied.">();
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  async function press(text: string) {
    clearTimeout(timer.current);
    setSaid("");
    if (!(await writeText(text))) {
      setSaid(undefined);
      onBlocked(text);
      return;
    }
    setSaid("Copied.");
    timer.current = setTimeout(() => setSaid(undefined), shownFor);
  }
  return {
    press,
    said,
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
  message?: string;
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
        <p role="alert">{props.message ?? blockedWords}</p>
      </div>
    </Card>
  );
}

/** Copies a ticket's link, its number, a name for a commit or one for a branch. */
export function TicketCopy(props: {
  link: string;
  number: string;
  title: string;
}) {
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLButtonElement>(null);
  const [blocked, setBlocked] = useState<string>();
  const copy = useCopyFeedback(setBlocked);
  const [isLink, setIsLink] = useState(false);
  function press(text: string) {
    setBlocked(undefined);
    setIsLink(text === props.link);
    return copy.press(text);
  }
  const choices = [
    props.number,
    `${props.number} ${titleOf(props)}`,
    ticketBranch(props.number, props.title),
  ].map((name) => ({ id: name, name }));
  return (
    <>
      <Buttons>
        <Button kind="quiet" ref={button} onClick={() => press(props.link)}>
          {(isLink && copy.said) || "Copy link"}
        </Button>
        <ChoiceMenu
          label={(!isLink && copy.said) || "Copy…"}
          buttonRef={menu}
          groups={[{ name: "Copy", choices }]}
          onChoose={press}
        />
        {copy.status}
      </Buttons>
      {blocked && (
        <BlockedLink
          key={blocked}
          label={isLink ? "Link to this ticket" : "Text to copy"}
          link={blocked}
          message={
            isLink
              ? blockedWords
              : "Your browser blocked copying. The text is selected: copy it."
          }
          onClose={() => {
            setBlocked(undefined);
            (isLink ? button : menu).current?.focus();
          }}
        />
      )}
    </>
  );
}
