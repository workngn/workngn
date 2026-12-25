import { type ReactNode, useRef, useSyncExternalStore } from "react";
import { Button, Buttons, LongField } from "./design";
import { focusOn } from "./focus";
import { type Outbox, type Place, wordsOf } from "./outbox";
import "./CannotReply.css";

type Props = {
  place: Place;
  outbox: Outbox;
  /** Why the person can't reply, and what they can do about it. */
  children: ReactNode;
};

/**
 * Stands where the box to write in would be. If the person started a reply before, they can
 * still read and copy it here, and throw it away.
 */
export function CannotReply({ place, outbox, children }: Props) {
  const reason = useRef<HTMLDivElement>(null);
  const text = useSyncExternalStore(outbox.subscribe, () =>
    wordsOf(outbox.draft(place)),
  );
  return (
    <>
      {text && (
        <div className="unfinished">
          <LongField label="Your unfinished reply" readOnly value={text} />
          <Buttons>
            <Button
              onClick={() => {
                outbox.discardDraft(place);
                focusOn(reason.current); // the button is gone
              }}
            >
              Discard reply
            </Button>
          </Buttons>
        </div>
      )}
      <div className="write" ref={reason}>
        {children}
      </div>
    </>
  );
}
