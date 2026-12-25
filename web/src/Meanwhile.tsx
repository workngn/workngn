import type { ReactNode } from "react";
import { Button, Buttons, Card, Note } from "./design";

type Props = {
  /** What happened, as a sentence without "Nothing is lost". */
  says: string;
  /** The other text, as it is saved now. */
  children: ReactNode;
  /** They have seen the other one, and want their own. They still have to save it. */
  onMine: () => void;
  onTheirs: () => void;
};

/** Stands above a field whose text was changed elsewhere while the person was typing another one. */
export function Meanwhile({ says, children, onMine, onTheirs }: Props) {
  return (
    <Card>
      <div className="meanwhile">
        <Note kind="problem">
          {says} Nothing is lost: this is the new one, and yours is below.
        </Note>
        {children}
        <Buttons>
          <Button onClick={onMine}>Keep mine</Button>
          <Button onClick={onTheirs}>Use the new one</Button>
        </Buttons>
      </div>
    </Card>
  );
}
