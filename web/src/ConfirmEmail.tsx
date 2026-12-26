import { useState } from "react";
import { Link } from "react-router";
import { Button, Note } from "./design";
import type { Account, Session } from "./session";
import { useCodeFromAddress } from "./useCodeFromAddress";
import { useSubmit } from "./useSubmit";

type Props = {
  account: Account;
  session: Session;
  onChanged: (account: Account) => void;
  onSessionEnded: () => void;
};

/**
 * Where the link to a new email address leads. It changes nothing before the button is pressed, because some
 * mail programs open links by themselves.
 */
export function ConfirmEmail(props: Props) {
  const code = useCodeFromAddress();
  if (!props.account.email) {
    return (
      <div className="stack">
        <title>Email address – Workngn</title>
        <h1>Email address</h1>
        <p>This account has no email address.</p>
        <Link to="/password">Add an email and a password</Link>
      </div>
    );
  }
  return (
    <div className="stack">
      <title>Confirm your new email address – Workngn</title>
      <h1>Confirm your new email address</h1>
      {code !== undefined && <Confirm key={code} code={code} {...props} />}
    </div>
  );
}

function Confirm(props: Props & { code: string }) {
  const { account, session, code } = props;
  const [confirmed, setConfirmed] = useState(false);
  const { busy, problem, submit } = useSubmit(
    () => session.confirmEmail(account.id, code, props.onSessionEnded),
    (result) => {
      setConfirmed(true);
      props.onChanged(result.account);
    },
  );
  const settings = <Link to="/password">Email address and password</Link>;
  if (confirmed) {
    return (
      <>
        <div role="alert">
          <Note kind="good">
            From now on you sign in with {account.email}. Your password stays
            the same.
          </Note>
        </div>
        <p>
          <Link to="/">Go to Home</Link>
        </p>
      </>
    );
  }
  if (code === "") {
    return (
      <>
        <Note>
          For your safety, this page forgets the link when it's reloaded. Open
          the whole link again from your email.
        </Note>
        <p>{settings}</p>
      </>
    );
  }
  return (
    <form onSubmit={submit}>
      <p>
        You're signed in as {account.name}, with{" "}
        <strong>{account.email}</strong>. After this, you sign in with the
        address that got the link.
      </p>
      {problem && <Note kind="problem">{problem}</Note>}
      <div className="actions">
        <Button type="submit" kind="main" aria-disabled={busy}>
          {busy ? "Confirming…" : "Use the new address"}
        </Button>
        {settings}
      </div>
    </form>
  );
}
