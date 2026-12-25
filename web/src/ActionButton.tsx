import type { ReactNode } from "react";
import { SendButton } from "./design";

type Props<Success> = {
  send: () => Promise<Success | { ok: false; message: string }>;
  onDone: (result: Success) => void;
  primary?: boolean;
  children: ReactNode;
};

/**
 * The old name of SendButton from the design system. New code uses SendButton itself.
 * This file leaves when the last page has switched over.
 */
export function ActionButton<Success extends { ok: true }>(
  props: Props<Success>,
) {
  return (
    <SendButton
      send={props.send}
      onDone={props.onDone}
      kind={props.primary ? "main" : undefined}
    >
      {props.children}
    </SendButton>
  );
}
