import {
  type ReactNode,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { Link, useLocation } from "react-router";
import { Button, Icon, PersonSign, Question, SideList } from "./design";
import { canSwitchServer, switchServer } from "./desktopApp";
import { UnsentContext } from "./SafetyNet";
import { ShortcutWindow } from "./ShortcutWindow";
import { SideLink } from "./SideLink";
import type { Account } from "./session";
import { ThemePicker } from "./ThemePicker";
import { useHealth } from "./useHealth";

/** The foot of the menu: one line with the person, which opens the colors and "Sign out". */
export function AccountMenu(props: {
  account: Account;
  onSignOut: () => void;
  signingOut: boolean;
  /** Something else that only this person has, such as their example. */
  own?: ReactNode;
  /** Such as why signing out failed. */
  children: ReactNode;
}) {
  const { account } = props;
  const [open, setOpen] = useState(false);
  const id = useId();
  const whole = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);

  // Whoever goes to another place is done here.
  const { key: visit } = useLocation();
  // biome-ignore lint/correctness/useExhaustiveDependencies: every visit closes it
  useEffect(() => setOpen(false), [visit]);
  useEffect(() => {
    if (!open) return;
    whole.current?.scrollIntoView({ block: "nearest" }); // on a low screen the foot scrolls away
    const onClick = ({ target }: MouseEvent) => {
      // What was pressed can be gone already, because the question took its place.
      if (!(target instanceof Node && target.isConnected)) return;
      if (target instanceof Element && target.closest("dialog")) return;
      if (!whole.current?.contains(target)) setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.isComposing) return;
      if (event.target instanceof Element && event.target.closest("dialog"))
        return; // a window above closes first
      // Only this closes, not the menu or a thread.
      event.preventDefault();
      event.stopImmediatePropagation();
      setOpen(false);
      button.current?.focus();
    };
    // The window hears a key before everything inside it, but the menu of a phone listens there
    // too, and first. It leaves the key alone while this is open, see Frame.tsx.
    document.addEventListener("click", onClick);
    window.addEventListener("keydown", onKey, true);
    return () => {
      document.removeEventListener("click", onClick);
      window.removeEventListener("keydown", onKey, true);
    };
  }, [open]);

  return (
    <div className="person" ref={whole}>
      <button
        type="button"
        className="account"
        ref={button}
        aria-expanded={open}
        aria-controls={id}
        onClick={() => {
          setOpen(!open);
          button.current?.focus(); // Safari doesn't do it by itself
        }}
      >
        <PersonSign name={account.name} />
        <span className="account-name">
          <strong>{account.name}</strong>
          <span>{account.email || "Only on this computer"}</span>
        </span>
        <span className="w-hidden-text">, your account</span>
        <Icon name="opens" size={12} />
      </button>
      {/* It stands above the name, so that the name stays where it was pressed. */}
      <div className="account-more" id={id} hidden={!open}>
        {open && (
          <>
            <ThemePicker />
            <SideList name="Account">
              <SideLink to="/account/name">Change name</SideLink>
              {account.email && (
                <SideLink to="/password">Change email or password</SideLink>
              )}
              <SideLink to="/account/delete">Delete account</SideLink>
            </SideList>
          </>
        )}
        <ShortcutWindow menuOpen={open} />
        {open && (
          <>
            {props.own}
            <SwitchServer />
            {account.email ? (
              <SignOut
                signingOut={props.signingOut}
                onSignOut={props.onSignOut}
                onStay={() => {
                  setOpen(false);
                  button.current?.focus();
                }}
              />
            ) : (
              // Without a password, they couldn't sign in again by hand.
              <p className="only-name">
                Only the app on this computer opens your account.{" "}
                <Link to="/password" className="only-name-link">
                  Add an email and a password
                </Link>
              </p>
            )}
            <About />
          </>
        )}
      </div>
      {props.children}
    </div>
  );
}

/** Only inside the desktop app, which then shows its list of servers. */
function SwitchServer() {
  const [can, setCan] = useState(false);
  useEffect(() => {
    let left = false;
    canSwitchServer().then((yes) => !left && setCan(yes));
    return () => {
      left = true;
    };
  }, []);
  return can && <Button onClick={switchServer}>Switch server</Button>;
}

/** What runs here, its source, and the licenses of the software of others in it. Licenses ask for both. */
function About() {
  const health = useHealth();
  if (health?.kind !== "ok") return null;
  const link = {
    className: "about-link",
    target: "_blank",
    rel: "noopener noreferrer",
  };
  return (
    <p className="about">
      <span className="about-version">Workngn {health.version}</span>
      {health.source && (
        <a href={health.source} {...link}>
          Source code
        </a>
      )}
      <a href="/licenses.txt" {...link}>
        Licenses
      </a>
    </p>
  );
}

/** Signing out ends everything that isn't sent, so whoever has something like that is asked first. */
function SignOut(props: {
  signingOut: boolean;
  onSignOut: () => void;
  onStay: () => void;
}) {
  const unsent = useContext(UnsentContext);
  const [asking, setAsking] = useState(false);
  if (props.signingOut) return <Button aria-disabled>Signing out…</Button>;
  if (!asking)
    return (
      <Button
        onClick={() => (unsent.isEmpty() ? props.onSignOut() : setAsking(true))}
      >
        Sign out
      </Button>
    );
  return (
    <Question
      text="Sign out and lose what you wrote?"
      detail="Signing out deletes your unsent messages and unsaved changes here for good. Sent messages and saved changes stay."
      keep="Stay signed in"
      onKeep={props.onStay}
    >
      <Button kind="danger" onClick={props.onSignOut}>
        Sign out anyway
      </Button>
    </Question>
  );
}
