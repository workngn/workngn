import { useRef, useState } from "react";
import type { ChannelResult } from "./channels";
import { Button, Buttons, ChoiceField, Field, Note, Waiting } from "./design";
import { newId } from "./messages";
import { channelNameProblem } from "./nameProblem";
import { useSubmit } from "./useSubmit";

type Props = {
  startName?: string;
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

export type CreateChannel = Props["create"];
export const channelNameHint =
  "Letters, numbers, - and _. Capitals become lowercase, and spaces become -.";

export function useChannelRequest(create: CreateChannel) {
  const last = useRef({ form: "", id: "" });
  return async (name: string, who: string) => {
    // Trying again with the same words after a lost answer is the same request.
    const form = `${who} ${name}`;
    if (last.current.form !== form) last.current = { form, id: newId() };
    const result = await create(name, who === "private", last.current.id);
    if (result.ok) last.current = { form: "", id: "" };
    return result;
  };
}

export function useChannelVisibility(disabled = false) {
  const [who, setWho] = useState("public");
  return (
    <ChoiceField
      label="Who can see it"
      hint={
        who === "private"
          ? "Workspace owners can't see it either, unless someone adds them. It can never become public."
          : undefined
      }
      disabled={disabled}
      name="who"
      value={who}
      onChange={(event) => setWho(event.target.value)}
    >
      <option value="public">Everyone in the workspace</option>
      <option value="private">Only you and people who are added</option>
    </ChoiceField>
  );
}

/** Creates a channel, for everyone or only for some people. */
export function NewChannel({
  startName,
  hint,
  create,
  onDone,
  onCancel,
}: Props) {
  const [nameError, setNameError] = useState(() =>
    channelNameProblem(startName ?? ""),
  );
  const send = useChannelRequest(create);
  const { busy, problem, submit } = useSubmit(
    (text) => send(text("name"), text("who")),
    onDone,
  );
  const visibility = useChannelVisibility(busy);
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
        defaultValue={startName}
        readOnly={busy}
        problem={nameError}
        onChange={(event) =>
          setNameError(channelNameProblem(event.target.value))
        }
        autoComplete="off"
        required
      />
      {visibility}
      {problem && <Note kind="problem">{problem}</Note>}
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy || !!nameError}>
          Create channel
        </Button>
        <Button aria-disabled={busy} onClick={busy ? undefined : onCancel}>
          Cancel
        </Button>
        {busy && <Waiting>Creating…</Waiting>}
      </Buttons>
    </form>
  );
}
