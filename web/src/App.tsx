import {
  startTransition,
  useCallback,
  useEffect,
  useReducer,
  useState,
} from "react";
import {
  Navigate,
  Route,
  Routes,
  useLocation,
  useMatch,
  useNavigate,
} from "react-router";
import { justSignedIn } from "./arrival";
import { CopyDetails } from "./CopyDetails";
import { LoadingState, Note } from "./design";
import { icon } from "./desktopApp";
import { loadFirstPage } from "./firstPage";
import { codeFromHash, isInviteLink } from "./invitations";
import { JoinAsNewPerson } from "./JoinPages";
import { cleanAddress } from "./links";
import { loadPage } from "./loadPage";
import { TryAgain } from "./NotLoaded";
import { ChoosePassword, ForgotPassword } from "./ResetPages";
import { remembered } from "./remembered";
import { SignedOutNote } from "./SignedOutNote";
import {
  Entrance,
  OpensInApp,
  SetupLinkEnded,
  SignIn,
  SignUp,
} from "./SignInPages";
import {
  type Account,
  createSession,
  nextState,
  type SessionState,
  takeOneTimeCode,
} from "./session";
import { onLateSave, type Unsaved } from "./unsaved";
import { useAnswer } from "./useAnswer";

const SignedIn = loadPage(
  () => import("./SignedIn").then((m) => m.SignedIn),
  true,
);

const session = createSession(window.location.origin, fetch, takeOneTimeCode());
const signedOut: SessionState = { kind: "signed-out" };
const isProblem = (state: SessionState) => state.kind === "problem";

/** Finds out who is signed in, then shows the pages that person may see. */
export function App({ unsaved }: { unsaved: Unsaved }) {
  const [state, setState, reload] = useAnswer<SessionState>(
    session.load,
    isProblem,
    nextState,
  );
  // After the question above: a browser asks for only a few things at a time, and that one comes first.
  useEffect(() => loadFirstPage(window.location.pathname), []);
  const [, redraw] = useReducer((n: number) => n + 1, 0); // after a change in "unsaved"
  useEffect(() => onLateSave(redraw), []);
  // Also after a reload: the desktop app may still show something of the person before.
  const isOut = state?.kind === "signed-out";
  useEffect(() => {
    if (isOut) icon.end();
  }, [isOut]);
  // Nothing of a person stays in the browser once they are out, however that happened.
  useEffect(() => {
    if (!state || state.kind === "problem") return;
    const { before, now, asking } =
      state.kind === "signed-in"
        ? { before: undefined, now: state.account, asking: false }
        : state;
    remembered.forget(({ accountId }) =>
      asking ? accountId === before?.id : accountId !== now?.id,
    );
  }, [state]);
  const forgotten = useMatch("/forgot-password");
  const resetting = useMatch("/reset-password");
  const location = useLocation();
  const navigate = useNavigate();
  const [setupCode, forgetSetupCode] = useSetupLink();
  const onSessionEnded = useCallback(
    (accountId: string) => {
      setState((old) =>
        old?.kind === "signed-in" && old.account.id === accountId
          ? { kind: "signed-out", before: old.account, asking: true }
          : old,
      );
      // Perhaps someone else is signed in now. The page only explains itself once it knows.
      session.load().then((next) =>
        setState((old) => {
          if (old?.kind !== "signed-out" || !old.asking) return old;
          const known = next.kind === "problem" ? signedOut : next;
          return nextState(old, known);
        }),
      );
    },
    [setState],
  );

  // Another tab hears it from the server too, but not while its connection is broken.
  const here = state?.kind === "signed-in" ? state.account.id : undefined;
  useEffect(
    () =>
      here ? remembered.watch(here, () => onSessionEnded(here)) : undefined,
    [here, onSessionEnded],
  );

  /** Someone chose to sign out. "refused" says that the server had someone else by then, or nobody. */
  const onSignedOut = (accountId: string, refused: boolean) => {
    unsaved.forget(accountId);
    redraw();
    if (refused) return onSessionEnded(accountId);
    // The answer can come so late that the page already says who is signed in now, or is theirs.
    setState((old) => {
      const person =
        old?.kind === "signed-in"
          ? old.account
          : old?.kind === "signed-out" && !old.now
            ? old.before
            : undefined;
      return person?.id === accountId
        ? { kind: "signed-out", byChoice: true }
        : old;
    });
  };

  /** The page says that it worked, and asks what a new person can do here: it may have been the last account. */
  const onDeleted = (accountId: string) => {
    onSignedOut(accountId, false);
    navigate("/", { replace: true });
    const gone = { kind: "signed-out", byChoice: true, deleted: true } as const;
    const say = (next: SessionState) =>
      setState((old) =>
        old?.kind === "signed-out" && old.byChoice ? next : old,
      );
    say(gone);
    session.load().then((next) => {
      if (next.kind === "signed-out") say({ ...next, ...gone });
    });
  };

  // These work for everyone, also in a browser where someone is signed in.
  if (forgotten) return <ForgotPassword session={session} />;
  if (resetting) return <ChoosePassword session={session} onDone={reload} />;
  if (!state)
    return (
      <main className="notice">
        <title>Workngn</title>
        <LoadingState>Loading…</LoadingState>
      </main>
    );
  if (state.kind === "problem") {
    return (
      <Entrance title="The server can't be reached">
        <p role="alert">
          The server may still be starting. This page keeps trying, and opens as
          soon as the server answers.
        </p>
        <TryAgain problem={state} onTry={reload} />
        <CopyDetails message="The server can't be reached." />
      </Entrance>
    );
  }

  const { pathname, search, hash } = location;
  const address = pathname + search + hash;
  const clean = cleanAddress(address);
  if (clean !== address) return <Navigate to={clean} replace />;

  if (state.kind === "signed-out") {
    const { before, now, asking } = state;
    const onDone = (account: Account, page?: string) => {
      forgetSetupCode();
      const other = before && before.id !== account.id;
      navigate(page ?? pageAfterSignIn(location.state, other), {
        replace: true,
        state: justSignedIn,
      });
      // The router changes the address in a transition too. Without one here, the pages of this person could be
      // drawn at the old address first, and would lead from there to Home instead of to the page they wanted.
      startTransition(() => setState(() => ({ kind: "signed-in", account })));
    };
    // An invite link stays open, because it works for everyone.
    const onContinue = (account: Account) =>
      onDone(
        account,
        isInviteLink(location.pathname + location.hash)
          ? location.pathname + location.hash
          : undefined,
      );
    const notice = state.deleted ? (
      <div role="status">
        <Note kind="good">Your account is deleted.</Note>
      </div>
    ) : (
      before &&
      !asking && (
        <SignedOutNote
          before={before}
          now={now}
          kept={!unsaved.of(before.id).isEmpty()}
          onContinue={onContinue}
        />
      )
    );
    // Someone who chose to leave starts at Home, and so does the next person.
    // Workspace links can select filters, a message, a run or a section of an agent.
    const page = isEmailLink(pathname + hash)
      ? pathname + hash
      : pathname.startsWith("/w/")
        ? address
        : pathname + search;
    const from = state.byChoice ? "/" : page;
    // On a new server there is nothing to sign in to.
    const entrance = state.empty ? "/sign-up" : "/sign-in";
    return (
      <Routes>
        <Route
          path="/sign-in"
          element={
            state.opensInApp ? (
              <OpensInApp notice={notice} />
            ) : (
              <SignIn session={session} onDone={onDone} notice={notice} />
            )
          }
        />
        <Route
          path="/sign-up"
          element={
            state.opensInApp ? (
              <OpensInApp notice={notice} />
            ) : setupCode && !state.empty ? (
              <SetupLinkEnded onLeave={forgetSetupCode} />
            ) : (
              <SignUp
                session={session}
                onDone={onDone}
                notice={notice}
                needsCode={state.needsCode}
                linkCode={setupCode}
                firstAccount={state.empty}
              />
            )
          }
        />
        <Route
          path="/join"
          element={
            <JoinAsNewPerson
              session={session}
              onDone={onDone}
              notice={notice}
            />
          }
        />
        <Route
          path="*"
          element={
            state.opensInApp ? (
              <OpensInApp notice={notice} />
            ) : (
              <Navigate to={entrance} state={{ from }} replace />
            )
          }
        />
      </Routes>
    );
  }

  return (
    <SignedIn
      key={state.account.id} // another person starts with a clean page
      account={state.account}
      session={session}
      unsaved={unsaved.of(state.account.id)}
      onSessionEnded={onSessionEnded}
      onNameSaved={(account) =>
        setState((old) =>
          old?.kind === "signed-in" && old.account.id === account.id
            ? { ...old, account }
            : old,
        )
      }
      onSignedOut={onSignedOut}
      onDeleted={onDeleted}
      onChanged={(account) =>
        setState((old) =>
          old?.kind === "signed-in" && old.account.id === account.id
            ? { kind: "signed-in", account }
            : old,
        )
      }
    />
  );
}

/**
 * The code from the link that a new server prints. It leaves the address at once, so it's neither in
 * a bookmark nor on a shared screen. A reload forgets it, and the page asks for it again.
 */
function useSetupLink(): [code: string | undefined, forget: () => void] {
  const { pathname, hash, state } = useLocation();
  const navigate = useNavigate();
  const [code, setCode] = useState<string>();
  const arriving = pathname === "/sign-up" ? codeFromHash(hash) : "";
  useEffect(() => {
    if (!arriving) return;
    setCode(arriving);
    navigate("/sign-up", { replace: true, state });
  }, [arriving, navigate, state]);
  const forget = useCallback(() => setCode(undefined), []);
  return [arriving || code, forget];
}

const isEmailLink = (page: unknown): page is string =>
  typeof page === "string" && page.startsWith("/confirm-email#");

/**
 * The page someone wanted before signing in. Only our own pages, never another site. "other"
 * says that someone else had it open. An invite link works for everyone.
 */
function pageAfterSignIn(state: unknown, other = false): string {
  const from = (state as { from?: unknown } | null)?.from;
  if (isInviteLink(from)) return from;
  if (other) return "/";
  if (isEmailLink(from)) return from;
  if (typeof from !== "string") return "/";
  return from.startsWith("/w/") ||
    /^\/(?:account\/(?:name|delete)|password|confirm-email)?(?:\?|$)/.test(from)
    ? from
    : "/";
}
