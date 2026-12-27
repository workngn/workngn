import { type ReactNode, useCallback, useMemo } from "react";
import { Link, useLocation } from "react-router";
import { BrandSide } from "./BrandSide";
import { Button, LoadingState, Note, nameInList } from "./design";
import { codeFromHash, createInvitations, type LookUp } from "./invitations";
import { InvitedBy, SignUp } from "./SignInPages";
import type { Account, Session } from "./session";
import { useAnswer } from "./useAnswer";
import { useSubmit } from "./useSubmit";
import type { Workspace } from "./workspaces";

const isProblem = (result: LookUp) => result.kind === "problem";
const nothing = () => {};
const origin = window.location.origin;

/** Reads the code from the address, and asks the server which workspace it's for. */
function useInviteLink(accountId: string | null, onSignedOut: () => void) {
  const code = codeFromHash(useLocation().hash);
  const api = useMemo(
    () => createInvitations(origin, accountId, onSignedOut),
    [accountId, onSignedOut],
  );
  const ask = useCallback(() => api.lookUp(code), [api, code]);
  const [found] = useAnswer<LookUp>(ask, isProblem);
  return { api, code, found };
}

type NewPersonProps = {
  session: Session;
  onDone: (account: Account, page: string) => void;
  notice?: ReactNode; // why the page before this one closed
};

/** What someone without an account sees when they open an invite link. */
export function JoinAsNewPerson(props: NewPersonProps) {
  // A different link must never reuse the previous workspace's name or form.
  return <NewPerson key={useLocation().hash} {...props} />;
}

function NewPerson(props: NewPersonProps) {
  const { session, onDone, notice } = props;
  const { code, found } = useInviteLink(null, nothing);
  if (!found) return <LoadingState>Checking invite link…</LoadingState>;
  if (found.kind !== "works") {
    return (
      <div className="entrance">
        <BrandSide />
        <main>
          {notice}
          <LinkProblem found={found}>
            <Link to="/sign-in">Sign in</Link>
          </LinkProblem>
        </main>
      </div>
    );
  }
  return (
    <SignUp
      session={session}
      notice={notice}
      invitation={{ ...found, code }}
      onDone={async (account) => {
        // The account already belongs to the workspace. This only finds its address.
        const own = createInvitations(origin, account.id, nothing);
        const joined = await own.accept(code);
        onDone(account, joined.ok ? `/w/${joined.workspace.id}` : "/");
      }}
    />
  );
}

type MemberProps = {
  account: Account;
  onSessionEnded: () => void;
  onJoined: (workspace: Workspace) => void;
};

/** What someone who is signed in sees when they open an invite link. */
export function JoinAsMyself(props: MemberProps) {
  return <Member key={useLocation().hash} {...props} />;
}

function Member({ account, onSessionEnded, onJoined }: MemberProps) {
  const { api, code, found } = useInviteLink(account.id, onSessionEnded);
  const { busy, problem, submit } = useSubmit(
    () => api.accept(code),
    (result) => onJoined(result.workspace),
  );
  if (!found) return <LoadingState>Checking invite link…</LoadingState>;
  if (found.kind !== "works") {
    return (
      <div className="stack">
        <LinkProblem found={found}>
          <Link to="/">Go to Home</Link>
        </LinkProblem>
      </div>
    );
  }
  return (
    <div className="stack">
      <title>{`Join ${nameInList(found.workspaceName)} – Workngn`}</title>
      <h1>
        Join <bdi>{found.workspaceName}</bdi>
      </h1>
      {found.invitedBy && (
        <InvitedBy
          name={found.invitedBy}
          to={found.workspaceName}
          welcome={found.welcome}
        />
      )}
      <p>
        You'll join as <bdi>{account.name}</bdi>
        {account.email &&
          ` (${account.email}). To use another account, sign out first`}
        .
      </p>
      <form onSubmit={submit}>
        <Button type="submit" kind="main" aria-disabled={busy}>
          Join <bdi>{found.workspaceName}</bdi>
        </Button>
        {problem && <Note kind="problem">{problem}</Note>}
      </form>
    </div>
  );
}

function LinkProblem(props: {
  found: Exclude<LookUp, { kind: "works" }>;
  children: ReactNode;
}) {
  const ended = props.found.kind === "ended";
  return (
    <>
      <title>Invite link – Workngn</title>
      <h1>
        {ended ? "This link has ended" : "This link can't be checked yet"}
      </h1>
      <Note kind="problem">
        {ended
          ? props.found.message
          : "The server can't be reached. Trying again…"}
      </Note>
      <p>{props.children}</p>
    </>
  );
}
