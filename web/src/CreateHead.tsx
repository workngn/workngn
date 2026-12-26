import { type ReactNode, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Button } from "./design";

type Props = {
  title: string;
  closed?: ReactNode;
  /** Such as "Create channel". */
  button: string;
  /** Changes when something else on the page asks for the form, such as "New message" in the menu. */
  wanted?: string | undefined;
  /** The form. Without it, there is no button either. */
  children?: ((close: () => void) => ReactNode) | undefined;
};

/** The top of a page: its title, and one button that opens the form to create something. */
export function CreateHead({ title, button, wanted, closed, children }: Props) {
  const [open, setOpen] = useState(wanted !== undefined);
  // Once it was open, the form only hides. What somebody typed is still there the next time.
  const [used, setUsed] = useState(open);
  const [lastWanted, setLastWanted] = useState(wanted);
  if (wanted !== lastWanted) {
    setLastWanted(wanted);
    if (wanted !== undefined) {
      setOpen(true);
      setUsed(true);
    }
  }
  const place = useRef<HTMLDivElement>(null);
  /** The button and the form take each other's place, so the keyboard needs a new one. */
  function show(next: boolean) {
    flushSync(() => {
      setOpen(next);
      setUsed(true);
    });
    place.current
      ?.querySelector<HTMLElement>(next ? "input" : ".create-head > button")
      ?.focus();
  }
  return (
    <div className="stack" ref={place}>
      <div className="create-head">
        <h1>{title}</h1>
        {children && !open && (
          <Button kind="main" aria-expanded={false} onClick={() => show(true)}>
            {button}
          </Button>
        )}
      </div>
      {!open && closed}
      {children && used && (
        <div hidden={!open}>{children(() => show(false))}</div>
      )}
    </div>
  );
}
