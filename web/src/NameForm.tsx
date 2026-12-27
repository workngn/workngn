import { useEffect, useRef, useState } from "react";
import { Button, Field, Note } from "./design";
import { Meanwhile } from "./Meanwhile";
import { nameProblem } from "./nameProblem";
import { formSave } from "./SaveFeedback";
import { useSubmit } from "./useSubmit";

type Props<Success> = {
  title: string;
  button: string;
  /** Another button is the main one of this screen. */
  second?: boolean;
  hint?: string;
  checkName?: (name: string) => string | undefined;
  startName?: string;
  savedMessage?: string;
  /** "from" is the name that the new one started from. */
  send: (
    name: string,
    from: string | undefined,
  ) => Promise<Success | { ok: false; message: string }>;
  onDone: (result: Success) => void;
};

/** Asks for the name of a workspace or channel, to create or rename one. */
export function NameForm<Success extends { ok: true }>(props: Props<Success>) {
  const { startName, checkName = nameProblem } = props;
  const [saved, setSaved] = useState<string>();
  const [first] = useState(startName);
  const box = useRef<HTMLInputElement>(null);
  const [typed, setTyped] = useState<string>(); // only what is different
  const [from, setFrom] = useState<string>(); // the name when they began to type
  const { busy, problem, submit, forget } = useSubmit(
    (text) => props.send(text("name"), from ?? startName),
    (result) => {
      props.onDone(result);
      setSaved(typed?.trim());
      setFrom(undefined);
      // What they typed in the meantime stays.
      if (startName !== undefined && box.current?.value === typed)
        setTyped(undefined);
    },
  );
  // Without a text of their own, the field follows other people's changes.
  useEffect(() => {
    if (typed !== undefined || startName === undefined || !box.current) return;
    box.current.defaultValue = startName;
    box.current.value = startName;
  }, [typed, startName]);
  // An empty box isn't a mistake yet. The browser asks for a name when they send it.
  const nameError = typed ? checkName(typed) : undefined;
  const conflict =
    !busy &&
    typed !== undefined &&
    startName !== undefined &&
    from !== undefined &&
    from !== startName &&
    typed.trim() !== startName;
  const confirmed = saved && saved === startName && !busy && !problem;
  const saving = formSave(
    busy,
    confirmed ? (props.savedMessage ?? "Saved.") : undefined,
  );
  function decide(choice: () => void) {
    choice();
    forget();
    box.current?.focus(); // the buttons are gone
  }
  return (
    <form
      className="name-form"
      onSubmit={(event) =>
        conflict || nameError ? event.preventDefault() : submit(event)
      }
    >
      <h2>{props.title}</h2>
      {conflict && (
        <Meanwhile
          says="Someone else changed the name while you were typing."
          onMine={() => decide(() => setFrom(startName))}
          onTheirs={() =>
            decide(() => {
              setTyped(undefined);
              setFrom(undefined);
            })
          }
        >
          <p className="text">{startName}</p>
        </Meanwhile>
      )}
      <Field
        ref={box}
        readOnly={saving.readOnly}
        label={conflict ? "Your name for it" : "Name"}
        hint={props.hint}
        name="name"
        defaultValue={first}
        onChange={(event) => {
          const text = event.target.value;
          setSaved(undefined);
          setTyped(text === startName ? undefined : text);
          setFrom(text === startName ? undefined : (from ?? startName));
        }}
        problem={nameError}
        autoComplete="off"
        required
      />
      {problem && !conflict && <Note kind="problem">{problem}</Note>}
      <Button
        type="submit"
        kind={props.second ? "plain" : "main"}
        aria-disabled={busy || conflict || !!nameError}
      >
        {props.button}
      </Button>
      {saving.status}
    </form>
  );
}
