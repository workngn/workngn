import { type FormEvent, useEffect, useRef, useSyncExternalStore } from "react";
import { Button, Buttons, Field, Note } from "./design";
import type { NewTickets } from "./newTickets";
import type { Ticket } from "./tickets";

type Props = {
  /** Which form, see columnForm. */
  name: string;
  /** The column, such as "Todo". */
  column: string;
  forms: NewTickets;
  onCreated: (ticket: Ticket) => void;
  onClose: () => void;
};

/** A new ticket at the top of a column. It stays open, because people often add several. */
export function AddTicket(props: Props) {
  const { name, column, forms, onCreated, onClose } = props;
  const form = useSyncExternalStore(forms.subscribe, () => forms.read(name));
  const { draft, busy, problems, created } = form;
  const box = useRef<HTMLFormElement>(null);
  useEffect(() => box.current?.querySelector("input")?.focus(), []);
  async function submit(event: FormEvent) {
    event.preventDefault();
    const ticket = await forms.send(name);
    if (!ticket) return;
    forms.seen(name);
    onCreated(ticket);
  }
  return (
    <form
      className="board-add"
      ref={box}
      onSubmit={submit}
      onKeyDown={(event) => {
        if (event.key !== "Escape" || event.nativeEvent.isComposing) return;
        event.preventDefault(); // so that the ticket beside the board stays open
        onClose();
      }}
    >
      <Field
        label={`New ticket in ${column}`}
        value={draft.title}
        onChange={(event) => forms.edit(name, "title", event.target.value)}
        problem={problems.title}
        autoComplete="off"
        required
      />
      {problems.other && <Note kind="problem">{problems.other}</Note>}
      {created?.older && (
        <Note kind="problem">
          A ticket was created with an earlier version of this title. Adding it
          makes another one.
        </Note>
      )}
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy}>
          {busy ? "Adding…" : "Add ticket"}
        </Button>
        <Button onClick={onClose}>Close</Button>
      </Buttons>
    </form>
  );
}
