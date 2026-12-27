import { useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Button, Field, Note } from "./design";
import { useSubmit } from "./useSubmit";
import type { Workspace, Workspaces } from "./workspaces";

type Props = {
  /** Someone whose account only the app opens has none. */
  hasPassword: boolean;
  workspace: Workspace;
  api: Workspaces;
  onDeleted: () => void;
};

/** Says what goes before it asks for the name, and for the password if the person has one. */
export function DeleteWorkspace(props: Props) {
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  function keep() {
    flushSync(() => setAsking(false));
    opener.current?.focus();
  }
  return (
    <section className="stack">
      <h2>Delete this workspace</h2>
      <p>
        It closes for everyone at once, and agents stop working. For 30 days,
        every owner can bring back its people, messages, tickets and files.
        After that, they are deleted for good.
      </p>
      {asking ? (
        <Confirm {...props} onKeep={keep} />
      ) : (
        <p>
          <Button ref={opener} onClick={() => setAsking(true)}>
            Delete workspace
          </Button>
        </p>
      )}
    </section>
  );
}

function Confirm(props: Props & { onKeep: () => void }) {
  const { hasPassword, workspace, api } = props;
  const [typed, setTyped] = useState("");
  const { busy, problem, submit } = useSubmit(
    async (text) => {
      const answer = await api.delete(
        workspace.id,
        text("name"),
        hasPassword ? text("password") : undefined,
      );
      // Not after the form's own check: the live connection may have closed this page already.
      if (answer.ok) props.onDeleted();
      return answer;
    },
    () => {},
  );
  const ready = typed.trim() === workspace.name;
  return (
    <form
      className="name-form"
      onSubmit={(event) => (ready ? submit(event) : event.preventDefault())}
    >
      <div>
        <p>These are gone at once, also if the workspace comes back:</p>
        <ul>
          <li>connections to computers</li>
          <li>invite links</li>
          <li>keys for AI services and connected tools</li>
          <li>agents' secrets</li>
        </ul>
        <p>
          Code on people's computers stays there. If you want a copy of the
          public channels,{" "}
          <a
            href={`/api/v1/workspaces/${workspace.id}/export`}
            target="_blank"
            rel="noreferrer"
          >
            download the export
          </a>{" "}
          first.
        </p>
      </div>
      <Field
        autoFocus
        label={`Type the name of the workspace: ${workspace.name}`}
        name="name"
        autoComplete="off"
        onChange={(event) => setTyped(event.target.value)}
        required
      />
      {hasPassword && (
        <Field
          label="Your password"
          name="password"
          type="password"
          autoComplete="current-password"
          required
        />
      )}
      {problem && <Note kind="problem">{problem}</Note>}
      <div className="actions">
        <Button type="submit" kind="danger" aria-disabled={busy || !ready}>
          Delete {workspace.name}
        </Button>
        <Button onClick={props.onKeep}>Keep {workspace.name}</Button>
      </div>
    </form>
  );
}
