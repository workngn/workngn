import { useCallback, useEffect, useId, useRef, useState } from "react";
import { useLocation } from "react-router";
import { Button, Buttons, type Choosable, Note, PeopleChoice } from "./design";
import { type ConversationResult, type Direct, mostPeople } from "./direct";
import { formSave } from "./SaveFeedback";
import { useSubmit } from "./useSubmit";

type NewProps = {
  people: Choosable[];
  start: Direct["start"];
  onDone: (result: Extract<ConversationResult, { ok: true }>) => void;
  onCancel: () => void;
};

/** Keep the group intact until the writer removes anyone who left. */
export function recipients(selected: Choosable[], people: Choosable[]) {
  let left = false;
  const chosen = selected.map(({ id, name }) => {
    const current = people.find((one) => one.id === id);
    if (current) return current;
    left = true;
    return { id, name: `${name} (left)` };
  });
  return { chosen, left };
}

/** Chooses who to write to. */
export function NewConversation(props: NewProps) {
  const { people, start, onDone, onCancel } = props;
  const [selected, setSelected] = useState<Choosable[]>([]);
  const { chosen, left } = recipients(selected, people);
  // Remember the last name even if the person leaves after a rename.
  const latest = selected.map(
    (one) => people.find(({ id }) => id === one.id) ?? one,
  );
  if (latest.some((one, i) => one.name !== selected[i]?.name))
    setSelected(latest);
  const [typed, setTyped] = useState("");
  const [missing, setMissing] = useState("");
  const field = useRef<HTMLInputElement>(null);
  const heading = useId();
  function choose(next: Choosable[]) {
    setSelected(
      next.map((one) => selected.find(({ id }) => id === one.id) ?? one),
    );
    setMissing("");
  }
  const type = useCallback((text: string) => {
    setTyped(text.trim());
    setMissing("");
  }, []);
  const { busy, problem, submit } = useSubmit(
    () => start(chosen.map(({ id }) => id)),
    onDone,
  );
  const saving = formSave(busy);
  // Whoever came through "New message" in the menu writes at once.
  const { key, state } = useLocation();
  const write = Boolean((state as { write?: boolean } | null)?.write);
  // biome-ignore lint/correctness/useExhaustiveDependencies: every such visit puts the cursor there again
  useEffect(() => {
    if (!write) return;
    // After the menu of a phone has closed, which gives its button the focus.
    const later = setTimeout(() => field.current?.focus());
    return () => clearTimeout(later);
  }, [write, key]);
  return (
    <form
      className="stack"
      aria-labelledby={heading}
      onSubmit={(event) => {
        // Whoever typed a name believes that this person is in the conversation.
        if (left) return event.preventDefault();
        if (chosen.length > 0 && !typed) return submit(event);
        event.preventDefault();
        setMissing(
          typed
            ? `Choose "${typed}" from the list, or clear the field.`
            : "Choose at least one person.",
        );
        field.current?.focus();
      }}
    >
      <h2 id={heading}>New message</h2>
      <PeopleChoice
        label="Write to"
        readOnly={saving.readOnly}
        hint="One person or a small group. Only they can see it. With one more person, a new conversation begins, and the earlier messages stay where they are."
        problem={
          left
            ? "Remove anyone who left before starting."
            : missing || undefined
        }
        people={people}
        chosen={chosen}
        onChange={choose}
        onType={type}
        most={mostPeople}
        fieldRef={field}
        beside={
          <Buttons>
            <Button type="submit" kind="main" aria-disabled={busy || left}>
              Start conversation
            </Button>
            <Button onClick={onCancel}>Cancel</Button>
          </Buttons>
        }
      />
      {saving.status}
      {problem && <Note kind="problem">{problem}</Note>}
    </form>
  );
}
