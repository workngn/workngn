import { useEffect } from "react";
import { Button, Buttons, Note } from "./design";
import { insideApp } from "./desktopApp";
import { focusOn } from "./focus";
import type { Account } from "./session";

type Props = {
  before: Account;
  now?: Account;
  /** Whether this tab keeps something that "before" wrote but didn't send. */
  kept: boolean;
  /** Opens the page of the person who is signed in now. */
  onContinue: (now: Account) => void;
};

/**
 * Says why the page of "before" closed by itself: they were signed out, or someone else signed
 * in to the same browser. It shows nothing of what they wrote, because someone else may be looking.
 */
export function SignedOutNote({ before, now, kept, onContinue }: Props) {
  const app = globalThis.window && insideApp();
  // What had the focus is gone with the page. Someone who is already typing here keeps it.
  useEffect(() => {
    if (document.activeElement === document.body)
      focusOn(document.querySelector<HTMLElement>("main h1"));
  }, []);
  return (
    <div className="signed-out">
      <div role="alert" className="signed-out">
        <Note>
          {now
            ? `${now.name}${now.email && ` (${now.email})`} signed in to this ${app ? "app" : "browser"}, so this ${app ? "window" : "tab"} stopped working for ${before.name}. Sign in as ${before.name} to go on here. ${now.name} is then signed out.`
            : `${before.name} was signed out. Sign in again to go on.`}
        </Note>
        {kept && (
          <Note>
            {before.name} has unsent text here. This {app ? "window" : "tab"}{" "}
            keeps it until you close or reload it, and shows it when{" "}
            {before.name} signs in.
          </Note>
        )}
      </div>
      {now && (
        <Buttons>
          <Button onClick={() => onContinue(now)}>
            Continue as {now.name}
          </Button>
        </Buttons>
      )}
    </div>
  );
}
