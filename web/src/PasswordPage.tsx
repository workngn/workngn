import { useState } from "react";
import { Link } from "react-router";
import { ChangeSignIn } from "./ChangeSignIn";
import { Button, Note } from "./design";
import { Email, NewPassword } from "./SignInPages";
import type { Account, Session } from "./session";
import { useSubmit } from "./useSubmit";

/** How somebody signs in. Whoever began with only a name adds an address and a password here. Everybody else changes them. */
export function PasswordPage(props: {
  account: Account;
  session: Session;
  onChanged: (account: Account) => void;
  onSessionEnded: () => void;
}) {
  const { account, session } = props;
  const title = "Email address and password";
  const [added, setAdded] = useState(false);
  const { busy, problem, submit } = useSubmit(
    (text) =>
      session.addPassword(
        account.id,
        text("email"),
        text("password"),
        props.onSessionEnded,
      ),
    (result) => {
      setAdded(true);
      props.onChanged(result.account);
    },
  );
  return (
    <div className="stack">
      <title>{`${title} – Workngn`}</title>
      <h1>{title}</h1>
      {account.email && !added ? (
        <ChangeSignIn {...props} />
      ) : account.email ? (
        <>
          <div role="alert">
            <Note kind="good">You sign in with {account.email}.</Note>
          </div>
          <p>
            <Link to="/">Go to Home</Link>
          </p>
        </>
      ) : (
        <>
          <p>
            Your account has only a name, so only the Workngn app on this
            computer opens it. With an email address and a password you can also
            sign in yourself, for example in a browser.
          </p>
          <form onSubmit={submit}>
            <Email />
            <NewPassword label="Password" />
            {problem && <Note kind="problem">{problem}</Note>}
            <Button type="submit" kind="main" aria-disabled={busy}>
              {busy ? "Adding…" : "Add email and password"}
            </Button>
          </form>
        </>
      )}
    </div>
  );
}
