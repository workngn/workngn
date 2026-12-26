import { useCallback, useState } from "react";
import { Link } from "react-router";
import { Button, Field, LoadingState, Note } from "./design";
import { TryAgain } from "./NotLoaded";
import type { Account, DeletionPlan, NamedWorkspace, Session } from "./session";
import { useAnswer } from "./useAnswer";
import { useSubmit } from "./useSubmit";

type Props = {
  account: Account;
  session: Session;
  onDeleted: () => void;
  onSessionEnded: () => void;
};

const title = "Delete your account";
const isProblem = (plan: DeletionPlan) => !plan.ok;

/** Says first what stands in the way, then what goes and what stays, and only then asks for the password. */
export function DeleteAccount(props: Props) {
  const { account, session, onSessionEnded } = props;
  const ask = useCallback(
    () => session.deletionPlan(account.id, onSessionEnded),
    [session, account.id, onSessionEnded],
  );
  const [plan, , reload] = useAnswer<DeletionPlan>(ask, isProblem);
  return (
    <div className="stack">
      <title>{`${title} – Workngn`}</title>
      <h1>{title}</h1>
      {!plan ? (
        <LoadingState>Loading…</LoadingState>
      ) : !plan.ok ? (
        <TryAgain problem={plan} onTry={reload} />
      ) : plan.onlyOwner.length > 0 ? (
        <OnlyOwner workspaces={plan.onlyOwner} />
      ) : (
        <Confirm {...props} alone={plan.alone} onRefused={reload} />
      )}
    </div>
  );
}

function OnlyOwner({ workspaces }: { workspaces: NamedWorkspace[] }) {
  return (
    <>
      <p>
        You're the only owner of{" "}
        {workspaces.length === 1 ? "a workspace" : "workspaces"} that other
        people use. Make someone else an owner there first, or delete the
        workspace.
      </p>
      <ul className="rows">
        {workspaces.map(({ id, name }) => (
          <li key={id}>
            <strong>{name}</strong>
            <span className="actions">
              <Link to={`/w/${id}/members`}>
                Choose an owner<span className="for-readers"> of {name}</span>
              </Link>
              <Link to={`/w/${id}/settings`}>
                Delete it<span className="for-readers">: {name}</span>
              </Link>
            </span>
          </li>
        ))}
      </ul>
    </>
  );
}

function Confirm(
  props: Props & { alone: NamedWorkspace[]; onRefused: () => void },
) {
  const { account, session, alone } = props;
  const hasPassword = account.email !== "";
  const [typed, setTyped] = useState("");
  const { busy, problem, submit } = useSubmit(
    async (text) => {
      const answer = await session.deleteAccount(
        account.id,
        {
          ...(hasPassword
            ? { password: text("password") }
            : { name: text("name") }),
          workspaces: alone.map(({ id }) => id),
        },
        props.onSessionEnded,
      );
      // Not after the form's own check: the live connection may have closed this page already.
      if (answer.ok) props.onDeleted();
      else props.onRefused(); // someone may have joined or left meanwhile
      return answer;
    },
    () => {},
  );
  const ready = hasPassword || typed.trim() === account.name;
  return (
    <>
      <p>
        <strong>This can't be undone.</strong> Nobody can bring your account
        back.
      </p>
      <section>
        <h2>What is deleted</h2>
        <ul>
          <li>
            {hasPassword
              ? "your name, email address and password"
              : "your name"}
          </li>
          <li>your personal settings, inbox and texts you haven't sent</li>
          <li>connections to your computers, and your agents' secrets</li>
          {alone.map(({ id, name }) => (
            <li key={id}>
              the workspace <strong>{name}</strong> with everything in it,
              because nobody else is there
            </li>
          ))}
        </ul>
      </section>
      <section>
        <h2>What stays</h2>
        <ul>
          <li>
            your messages, tickets and files in workspaces with other people,
            under the name “Deleted person”
          </li>
          <li>your agents there, archived. They stop working at once</li>
          <li>
            keys that you entered for AI services and connected tools there. If
            they're yours, remove them first
          </li>
          <li>code on your computers</li>
        </ul>
      </section>
      <form
        className="name-form"
        onSubmit={(event) => (ready ? submit(event) : event.preventDefault())}
      >
        {hasPassword ? (
          <Field
            label="Your password"
            name="password"
            type="password"
            autoComplete="current-password"
            required
          />
        ) : (
          <Field
            label={`Type your name: ${account.name}`}
            name="name"
            autoComplete="off"
            onChange={(event) => setTyped(event.target.value)}
            required
          />
        )}
        {problem && <Note kind="problem">{problem}</Note>}
        <div className="actions">
          <Button type="submit" kind="danger" aria-disabled={busy || !ready}>
            {busy ? "Deleting…" : "Delete my account"}
          </Button>
          <Link to="/">Keep my account</Link>
        </div>
      </form>
    </>
  );
}
