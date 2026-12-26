import { type ReactNode, useEffect, useRef, useState } from "react";
import { Button, Card, Field, Note } from "./design";
import { NewPassword } from "./SignInPages";
import type { Account, Session } from "./session";
import { useSubmit } from "./useSubmit";

type Props = {
  account: Account;
  session: Session;
  onChanged: (account: Account) => void;
  onSessionEnded: () => void;
};

/** Where somebody who has both changes their email address or their password. Each needs the current password. */
export function ChangeSignIn(props: Props) {
  const { account, session, onSessionEnded } = props;
  return (
    <>
      <ChangeForm
        title="Email address"
        about={
          <p>
            You sign in with <strong>{account.email}</strong>. You stay signed
            in everywhere, and links to reset your password that are still open
            stop working.
          </p>
        }
        button="Change email address"
        said="Email address changed."
        send={(text) =>
          session.changeEmail(
            account.id,
            text("current"),
            text("email"),
            onSessionEnded,
          )
        }
        onDone={({ account: saved }) => props.onChanged(saved)}
      >
        <Field
          label="New email address"
          name="email"
          type="email"
          autoComplete="email"
          required
        />
      </ChangeForm>
      <ChangeForm
        title="Password"
        about={
          <p>
            You stay signed in here, and are signed out everywhere else. Your
            computers stay connected. If somebody else knew your password, look
            at “Computers” in each workspace and disconnect what you don't know.
          </p>
        }
        button="Change password"
        said="Password changed. You're signed out everywhere else."
        // Without it, the browser doesn't know whose password it saves.
        email={account.email}
        send={(text) =>
          session.changePassword(
            account.id,
            text("current"),
            text("password"),
            onSessionEnded,
          )
        }
        onDone={() => {}}
      >
        <NewPassword label="New password" />
      </ChangeForm>
    </>
  );
}

function ChangeForm<Success extends { ok: true }>(props: {
  title: string;
  about: ReactNode;
  button: string;
  said: string;
  email?: string;
  send: (
    text: (field: string) => string,
  ) => Promise<Success | { ok: false; message: string }>;
  onDone: (result: Success) => void;
  children: ReactNode;
}) {
  // A new form after each change, so no password stays in its fields.
  const [times, setTimes] = useState(0);
  const button = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (times > 0) button.current?.focus(); // the one they pressed is gone
  }, [times]);
  const { busy, problem, submit } = useSubmit(props.send, (result) => {
    setTimes((n) => n + 1);
    props.onDone(result);
  });
  return (
    <Card>
      <div className="stack">
        <h2>{props.title}</h2>
        {props.about}
        <form className="name-form" key={times} onSubmit={submit}>
          {props.email && (
            <input
              type="text"
              name="username"
              autoComplete="username"
              defaultValue={props.email}
              hidden
            />
          )}
          {props.children}
          <Field
            label="Current password"
            name="current"
            type="password"
            autoComplete="current-password"
            required
          />
          {problem && <Note kind="problem">{problem}</Note>}
          <Button ref={button} type="submit" kind="main" aria-disabled={busy}>
            {busy ? "Saving…" : props.button}
          </Button>
        </form>
        <div role="status">
          {times > 0 && !busy && !problem && (
            <Note kind="good">{props.said}</Note>
          )}
        </div>
      </div>
    </Card>
  );
}
