import { type ReactNode, useId, useState } from "react";
import { Link, useLocation } from "react-router";
import { BrandSide } from "./BrandSide";
import { Button, Field, Note, nameInList, PersonSign } from "./design";
import { inviteLink, isInviteLink } from "./invitations";
import { useNewPage } from "./newPage";
import type { Account, Session } from "./session";
import { useSubmit } from "./useSubmit";

type Props = {
  session: Session;
  onDone: (account: Account) => void;
  notice?: ReactNode; // why the page before this one closed
};

export function SignIn({ session, onDone, notice }: Props) {
  // Someone who came from an invite link needs it again to create an account.
  const from: unknown = useLocation().state?.from;
  const signUpPage = isInviteLink(from) ? from : "/sign-up";
  return (
    <EntranceForm
      title="Sign in"
      notice={notice}
      button="Sign in"
      busyButton="Signing in…"
      send={(text) => session.signIn(text("email"), text("password"))}
      onDone={(result) => onDone(result.account)}
      other={
        <>
          <Link to="/forgot-password">Forgot your password?</Link>
          <Link to={signUpPage}>Create an account</Link>
        </>
      }
    >
      {(problemId) => (
        <>
          <Email problemId={problemId} />
          <Field
            problemId={problemId}
            label="Password"
            name="password"
            type="password"
            autoComplete="current-password"
            required
          />
        </>
      )}
    </EntranceForm>
  );
}

type SignUpProps = Props & {
  firstAccount?: boolean;
  invitation?: {
    code: string;
    workspaceName: string;
    invitedBy?: string;
    welcome?: string;
  };
  needsCode?: boolean; // for the first account of a server
  linkCode?: string; // the setup code from the link that the server printed
};

export function SignUp(props: SignUpProps) {
  const { session, onDone, invitation, needsCode, linkCode } = props;
  const [oldLink, setOldLink] = useState<string>(); // its code was refused, so another one can be typed
  const typesCode = needsCode && (!linkCode || linkCode === oldLink);
  const from = invitation && inviteLink("", invitation.code);
  return (
    <EntranceForm<{ ok: true; account: Account }>
      title={
        invitation
          ? `Join ${nameInList(invitation.workspaceName)}`
          : "Create an account"
      }
      notice={props.notice}
      button={invitation ? "Create account and join" : "Create account"}
      busyButton="Creating account…"
      send={async (text) => {
        const result = await session.signUp(
          text("name"),
          text("email"),
          text("password"),
          invitation
            ? { invitation: invitation.code }
            : needsCode
              ? { setupCode: typesCode ? text("setup-code") : linkCode }
              : {},
        );
        if ("wrongSetupCode" in result) setOldLink(linkCode);
        return result;
      }}
      onDone={(result) => onDone(result.account)}
      other={
        <Link to="/sign-in" state={{ from }}>
          I already have an account
        </Link>
      }
    >
      {invitation?.invitedBy && (
        <InvitedBy
          name={invitation.invitedBy}
          to={invitation.workspaceName}
          welcome={invitation.welcome}
        />
      )}
      {!invitation && !props.firstAccount && (
        <p>
          If your team invited you, open its invite link. You can create an
          account here if this server lets anyone sign up.
        </p>
      )}
      {needsCode && !typesCode && (
        <p>You're the first person here. This creates the first account.</p>
      )}
      {typesCode && (
        <Field
          label="Setup code"
          hint="You're the first person here. When it last started, the server wrote this code into its log, and a link that fills it in."
          name="setup-code"
          autoComplete="off"
          required
        />
      )}
      <Field
        label="Name"
        name="name"
        autoComplete="name"
        maxLength={80}
        required
      />
      <Email />
      <NewPassword label="Password" />
    </EntranceForm>
  );
}

/** On somebody's own computer, while no account has a password. The app gets a new sign-in at each start. */
export function OpensInApp({ notice }: { notice?: ReactNode }) {
  return (
    <Entrance title="Open Workngn in the app">
      {notice}
      <p>
        No account here has a password yet, so nobody can sign in on this page.
        The Workngn app on this computer opens it.
      </p>
      <p>If you see this in the app, quit the app and open it again.</p>
    </Entrance>
  );
}

/** What the link for the first account shows once somebody has an account. */
export function SetupLinkEnded({ onLeave }: { onLeave: () => void }) {
  return (
    <Entrance title="This link was already used">
      <p>
        It worked once, for the first account on this server. If that was you,
        sign in. Otherwise ask someone in your team for an invite link.
      </p>
      <p>
        <Link to="/sign-in" onClick={onLeave}>
          Sign in
        </Link>
      </p>
    </Entrance>
  );
}

export function NewPassword({ label }: { label: string }) {
  const [bytes, setBytes] = useState(0);
  const [problem, setProblem] = useState("");
  return (
    <Field
      label={label}
      hint={
        bytes > 1024
          ? `That's ${bytes.toLocaleString("en")} bytes.`
          : "At least 12 characters. A few random words work well."
      }
      problem={problem}
      name="password"
      type="password"
      autoComplete="new-password"
      onChange={({ currentTarget }) => {
        const { value } = currentTarget;
        const length = new TextEncoder().encode(value).length;
        setBytes(length);
        const message =
          length > 1024
            ? "Use a shorter password. The limit is 1,024 bytes. Some characters take more than one byte."
            : value !== "" && [...value].length < 12
              ? "Use at least 12 characters."
              : "";
        // Too short is no fault while somebody still types. The browser says it when they send.
        setProblem(length > 1024 ? message : "");
        currentTarget.setCustomValidity(message);
      }}
      required
    />
  );
}

export function Email({ problemId }: { problemId?: string }) {
  return (
    <Field
      problemId={problemId}
      label="Email"
      name="email"
      type="email"
      autoComplete="username"
      required
    />
  );
}

/**
 * Who made the link, and what they wrote for the people who open it. It stands above the field for the
 * password, so it must never look like words of Workngn: the name is in front, and quotation marks around it.
 */
export const InvitedBy = (props: {
  name: string;
  to: string;
  welcome?: string;
}) => (
  <div className="invited-by">
    <PersonSign name={props.name} />
    <div>
      <p>
        <bdi>{props.name}</bdi> invited you to <bdi>{props.to}</bdi>.
      </p>
      {props.welcome && (
        <p className="invited-welcome">
          <bdi>{props.name}</bdi> writes: “<bdi>{props.welcome}</bdi>”
        </p>
      )}
    </div>
  </div>
);

type FormProps<Success> = {
  title: string;
  notice?: ReactNode;
  button: string;
  busyButton: string;
  kind?: "main" | "danger";
  send: (
    text: (field: string) => string,
  ) => Promise<Success | { ok: false; message: string }>;
  onDone: (result: Success) => void;
  other: ReactNode;
  children: ReactNode | ((problemId?: string) => ReactNode);
};

/** A form for people who aren't signed in, with its messages. */
export function EntranceForm<Success extends { ok: true }>(
  props: FormProps<Success>,
) {
  const problemId = useId();
  const { busy, problem, submit } = useSubmit(props.send, props.onDone);

  return (
    <Entrance title={props.title}>
      {props.notice}
      <form onSubmit={submit}>
        {typeof props.children === "function"
          ? props.children(problem ? problemId : undefined)
          : props.children}
        {problem && (
          <Note id={problemId} kind="problem">
            {problem}
          </Note>
        )}
        <Button type="submit" kind={props.kind ?? "main"} aria-disabled={busy}>
          {busy ? props.busyButton : props.button}
        </Button>
      </form>
      <p className="actions">{props.other}</p>
    </Entrance>
  );
}

/** What every page before signing in shares: the brand side and the title. */
export function Entrance(props: { title: string; children: ReactNode }) {
  useNewPage(props.title);
  return (
    <div className="entrance">
      <title>{`${props.title} – Workngn`}</title>
      <BrandSide />
      <main>
        <h1>{props.title}</h1>
        {props.children}
      </main>
    </div>
  );
}
