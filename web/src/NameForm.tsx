import { Button, Field, Note } from "./design";
import { useSubmit } from "./useSubmit";

type Props<Success> = {
  title: string;
  button: string;
  /** Another button is the main one of this screen. */
  second?: boolean;
  hint?: string;
  startName?: string;
  send: (name: string) => Promise<Success | { ok: false; message: string }>;
  onDone: (result: Success) => void;
};

/** Asks for the name of a workspace or channel, to create or rename one. */
export function NameForm<Success extends { ok: true }>(props: Props<Success>) {
  const { busy, problem, submit } = useSubmit(
    (text) => props.send(text("name")),
    props.onDone,
  );
  return (
    <form className="name-form" onSubmit={submit}>
      <h2>{props.title}</h2>
      <Field
        label="Name"
        hint={props.hint}
        name="name"
        defaultValue={props.startName}
        maxLength={80}
        autoComplete="off"
        required
      />
      {problem && <Note kind="problem">{problem}</Note>}
      <Button
        type="submit"
        kind={props.second ? "plain" : "main"}
        aria-disabled={busy}
      >
        {props.button}
      </Button>
    </form>
  );
}
