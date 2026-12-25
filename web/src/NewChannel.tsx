import { useRef, useState } from "react";
import type { ChannelResult } from "./channels";
import { Button, Buttons, ChoiceField, Field, Note } from "./design";
import { newId } from "./messages";
import { channelNameProblem } from "./nameProblem";
import { useSubmit } from "./useSubmit";

type Props = {
  /** What a name may look like. */
  hint: string;
  /** With the same request ID again, the server doesn't create a second channel. */
  create: (
    name: string,
    hidden: boolean,
    requestId: string,
  ) => Promise<ChannelResult>;
  onDone: (result: Extract<ChannelResult, { ok: true }>) => void;
  onCancel: () => void;
};

/** Creates a channel, for everyone or only for some people. */
export function NewChannel({ hint, create, onDone, onCancel }: Props) {
  const [nameError, setNameError] = useState<string>();
  const [who, setWho] = useState("public");
  const last = useRef({ form: "", id: "" });
  const { busy, problem, submit } = useSubmit(
    (text) => {
      // The answer may have got lost, so trying again with the same words is the same request.
      const form = `${text("who")} ${text("name")}`;
      if (last.current.form !== form) last.current = { form, id: newId() };
      return create(text("name"), text("who") === "private", last.current.id);
    },
    (result) => {
      // The same words again are another channel. The first one may be archived by then.
      last.current = { form: "", id: "" };
      onDone(result);
    },
  );
  return (
    <form
      className="name-form"
      onSubmit={(event) => (nameError ? event.preventDefault() : submit(event))}
    >
      <h2>Create a channel</h2>
      <Field
        label="Name"
        hint={hint}
        name="name"
        problem={nameError}
        onChange={(event) =>
          setNameError(channelNameProblem(event.target.value))
        }
        autoComplete="off"
        required
      />
      <ChoiceField
        label="Who can see it"
        hint={
          who === "private"
            ? "Workspace owners can't see it either, unless someone adds them. It can never become public."
            : undefined
        }
        name="who"
        value={who}
        onChange={(event) => setWho(event.target.value)}
      >
        <option value="public">Everyone in the workspace</option>
        <option value="private">Only you and people who are added</option>
      </ChoiceField>
      {problem && <Note kind="problem">{problem}</Note>}
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy || !!nameError}>
          Create channel
        </Button>
        <Button onClick={onCancel}>Cancel</Button>
      </Buttons>
    </form>
  );
}
