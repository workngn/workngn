import { useEffect, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { resetPassword } from "./confirmationWords";
import { Note } from "./design";
import { Email, Entrance, EntranceForm, NewPassword } from "./SignInPages";
import type { Session } from "./session";

/** Asks for an email with a reset link. */
export function ForgotPassword({ session }: { session: Session }) {
  const [sent, setSent] = useState(false);
  const back = <Link to="/sign-in">Back to signing in</Link>;
  if (sent) {
    return (
      <Entrance title="Check your email">
        <div role="alert">
          <Note>
            If that email has an account, a link is on its way. It works once,
            for 1 hour.
          </Note>
        </div>
        <p>{back}</p>
      </Entrance>
    );
  }
  return (
    <EntranceForm
      title="Forgot your password?"
      button="Email me a link"
      busyButton="Sending…"
      send={(text) => session.requestReset(text("email"))}
      onDone={() => setSent(true)}
      other={back}
    >
      <Email />
    </EntranceForm>
  );
}

type ChooseProps = {
  session: Session;
  onDone: () => void; // this browser may be signed out now
};

/** Where a reset link leads. Every link that is opened starts with a clean page. */
export function ChoosePassword(props: ChooseProps) {
  const code = useCodeFromAddress();
  return code === undefined ? null : <ChooseForm code={code} {...props} />;
}

function ChooseForm({ code, session, onDone }: ChooseProps & { code: string }) {
  const [changed, setChanged] = useState(false);
  if (changed) {
    return (
      <Entrance title="Your password is changed">
        <div role="alert">
          <Note kind="good">
            Every device is signed out of your account, and your computers are
            disconnected.
          </Note>
        </div>
        <p>
          <Link to="/sign-in">Sign in with the new password</Link>
        </p>
      </Entrance>
    );
  }
  const another = <Link to="/forgot-password">Ask for a new link</Link>;
  if (code === "") {
    return (
      <Entrance title="Open the link again">
        <div role="alert">
          <Note>
            For your safety, this page forgets the link when it's reloaded. Open
            the whole link again from where you got it.
          </Note>
        </div>
        <p>{another}</p>
      </Entrance>
    );
  }
  return (
    <EntranceForm
      title="Choose a new password"
      button="Change password"
      kind="danger"
      busyButton="Changing password…"
      send={(text) => session.resetPassword(code, text("password"))}
      onDone={() => {
        setChanged(true);
        onDone();
      }}
      other={another}
    >
      <NewPassword label="New password" />
      <Note kind="warning">{resetPassword}</Note>
    </EntranceForm>
  );
}

/**
 * Takes the secret code out of the address at once, so it doesn't stay on the screen or in the
 * browser's history. The result is undefined for a moment, and empty if there was no code.
 */
function useCodeFromAddress(): string | undefined {
  const { hash, pathname } = useLocation();
  const navigate = useNavigate();
  const [code, setCode] = useState("");
  useEffect(() => {
    if (!hash) return;
    setCode(hash.slice(1));
    navigate(pathname, { replace: true });
  }, [hash, pathname, navigate]);
  return hash ? undefined : code;
}
