import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import {
  failure,
  hasTexts,
  isProblem,
  limit,
  type Problem,
  unreachable,
} from "./replies";

export type Account = components["schemas"]["Account"];

/** What the app knows about who is using it. */
export type SessionState =
  | { kind: "signed-in"; account: Account }
  | {
      kind: "signed-out";
      byChoice?: true;
      deleted?: true; // they deleted their account just now
      empty?: true; // nobody has an account on this server yet
      needsCode?: true; // and the first one needs the code that the server printed
      opensInApp?: true; // only the app on the server's own computer can sign in here
      before?: Account; // whose page this was, if they didn't choose to leave
      now?: Account; // who signed in to this browser instead
      asking?: true; // the page is finding out about "now"
    }
  | { kind: "problem"; message: string };

/**
 * What the page shows after a new answer about who is signed in. When someone else signed in in
 * another tab, the page doesn't become theirs by itself: it says so, and lets the person choose.
 */
export function nextState(old: SessionState, next: SessionState): SessionState {
  const before =
    old.kind === "signed-in"
      ? old.account
      : old.kind === "signed-out"
        ? old.before
        : undefined;
  if (!before || next.kind === "problem") return next;
  if (next.kind === "signed-out")
    return next.opensInApp ? next : { kind: "signed-out", before };
  if (next.account.id === before.id) return next;
  return { kind: "signed-out", before, now: next.account };
}

type Failure = { ok: false; message: string };

export type NamedWorkspace = components["schemas"]["NamedWorkspace"];
export type DeletionPlan =
  { ok: true; onlyOwner: NamedWorkspace[]; alone: NamedWorkspace[] } | Failure;

/** The answer to signing in or up: the account, or a message to show. */
export type SignInResult = { ok: true; account: Account } | Failure;
export type WaitingEmail = components["schemas"]["WaitingEmail"];
export type MyEmail =
  { ok: true; email: string; waiting?: WaitingEmail } | Failure;
export type EmailChangeResult =
  SignInResult | { ok: true; waiting: WaitingEmail };
type SignUpResult = SignInResult | (Failure & { wrongSetupCode: true });

export type Session = ReturnType<typeof createSession>;

/** Everything the page can ask about signing in. Nothing here throws. */
export function createSession(
  baseUrl: string,
  fetchFn: typeof fetch = fetch,
  oneTimeCode = "", // from takeOneTimeCode. It works once, so it is only sent once
) {
  // These work without signing in, or find out who is. A wrong password ends no session.
  const client = connect(baseUrl, null, () => {}, fetchFn);

  let opening: Promise<SessionState | undefined> | undefined;
  /** Signs in with the one-time code. If that is refused, the page finds out who is signed in, as always. */
  async function open(): Promise<SessionState | undefined> {
    const result = await accountFrom(
      client.POST("/api/v1/one-time-sign-in", {
        body: { code: oneTimeCode },
        ...limit(),
      }),
    );
    if (result.ok) return { kind: "signed-in", account: result.account };
    if (result.message !== unreachable) return undefined;
    opening = undefined; // the next try sends it again
    return { kind: "problem", message: unreachable };
  }

  return {
    async load(): Promise<SessionState> {
      if (oneTimeCode) {
        opening ??= open(); // React asks twice while developing
        const opened = await opening;
        if (opened?.kind !== "problem") oneTimeCode = "";
        if (opened) return opened;
      }
      try {
        const { data, error } = await client.GET("/api/v1/me", limit());
        if (isAccount(data)) return { kind: "signed-in", account: data };
        if (isProblem(error) && error.code === "not_signed_in") {
          return { kind: "signed-out" };
        }
        if (isProblem(error) && error.code === "no_account_yet") {
          return { kind: "signed-out", empty: true };
        }
        if (isProblem(error) && error.code === "setup_code_needed") {
          return { kind: "signed-out", empty: true, needsCode: true };
        }
        if (isProblem(error) && error.code === "opens_in_app") {
          return { kind: "signed-out", opensInApp: true };
        }
      } catch {
        // Fall through: it's the same problem for the person.
      }
      return { kind: "problem", message: unreachable };
    },

    signIn(email: string, password: string): Promise<SignInResult> {
      const body = { email, password };
      return accountFrom(client.POST("/api/v1/session", { body, ...limit() }));
    },

    signUp(
      name: string,
      email: string,
      password: string,
      codes: { invitation?: string; setupCode?: string } = {},
    ): Promise<SignUpResult> {
      const body = { name, email, password, ...codes };
      return accountFrom(client.POST("/api/v1/accounts", { body, ...limit() }));
    },

    requestReset(email: string): Promise<{ ok: true } | Failure> {
      const body = { email };
      return done(client.POST("/api/v1/password-resets", { body, ...limit() }));
    },

    /** The code goes in the body, because addresses end up in server logs. */
    resetPassword(
      code: string,
      password: string,
    ): Promise<{ ok: true } | Failure> {
      const body = { code, password };
      return done(
        client.POST("/api/v1/password-resets/use", { body, ...limit() }),
      );
    },

    /** For an account with only a name. It works once. onSessionEnded hears if nobody is signed in any more. */
    addPassword(
      accountId: string,
      email: string,
      password: string,
      onSessionEnded: () => void,
    ): Promise<SignInResult> {
      const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
      const body = { email, password };
      return accountFrom(own.POST("/api/v1/me/password", { body, ...limit() }));
    },

    /** A wrong password ends no session. onSessionEnded hears if nobody is signed in any more. */
    changeEmail(
      accountId: string,
      current: string,
      email: string,
      onSessionEnded: () => void,
    ): Promise<EmailChangeResult> {
      const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
      const body = { current, email };
      return waitingOr(own.PUT("/api/v1/me/email", { body, ...limit() }));
    },

    /** The present address, and a new one that waits until the link sent to it is used. */
    async myEmail(
      accountId: string,
      onSessionEnded: () => void,
    ): Promise<MyEmail> {
      try {
        const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
        const { data, error } = await own.GET("/api/v1/me/email", limit());
        if (hasTexts(data, ["email"]) && data) {
          const { email, waiting } = data;
          return isWaiting(waiting)
            ? { ok: true, email, waiting }
            : { ok: true, email };
        }
        return failure(error);
      } catch {
        return failure();
      }
    },

    sendEmailLinkAgain(
      accountId: string,
      onSessionEnded: () => void,
    ): Promise<{ ok: true } | Failure> {
      const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
      return done(own.POST("/api/v1/me/email/waiting", limit()));
    },

    giveUpEmail(
      accountId: string,
      onSessionEnded: () => void,
    ): Promise<{ ok: true } | Failure> {
      const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
      return done(own.DELETE("/api/v1/me/email/waiting", limit()));
    },

    /** The code goes in the body, because addresses end up in server logs. */
    confirmEmail(
      accountId: string,
      code: string,
      onSessionEnded: () => void,
    ): Promise<SignInResult> {
      const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
      const body = { code };
      return accountFrom(
        own.POST("/api/v1/me/email/confirm", { body, ...limit() }),
      );
    },

    changePassword(
      accountId: string,
      current: string,
      password: string,
      onSessionEnded: () => void,
    ): Promise<{ ok: true } | Failure> {
      const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
      const body = { current, password };
      return done(own.PUT("/api/v1/me/password", { body, ...limit() }));
    },

    changeName(
      accountId: string,
      onSignedOut: () => void,
      name: string,
    ): Promise<SignInResult> {
      const own = connect(baseUrl, accountId, onSignedOut, fetchFn);
      return accountFrom(
        own.PUT("/api/v1/me/name", { body: { name }, ...limit() }),
      );
    },

    /** What stands in the way of deleting the account, and what would go with it. */
    async deletionPlan(
      accountId: string,
      onSessionEnded: () => void,
    ): Promise<DeletionPlan> {
      const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
      try {
        const { data, error } = await own.GET("/api/v1/me/deletion", limit());
        return areNamed(data?.onlyOwner) && areNamed(data?.alone)
          ? { ok: true, onlyOwner: data.onlyOwner, alone: data.alone }
          : failure(error);
      } catch {
        return failure();
      }
    },

    deleteAccount(
      accountId: string,
      body: components["schemas"]["AccountDeletion"],
      onSessionEnded: () => void,
    ): Promise<{ ok: true } | Failure> {
      const own = connect(baseUrl, accountId, onSessionEnded, fetchFn);
      return done(own.POST("/api/v1/me/deletion", { body, ...limit() }));
    },

    /** It never signs out someone else. onSignedOut hears when this person already is. */
    async signOut(
      accountId: string,
      onSignedOut: () => void,
    ): Promise<{ ok: true } | Failure> {
      const own = connect(baseUrl, accountId, onSignedOut, fetchFn);
      try {
        const { response, error } = await own.DELETE(
          "/api/v1/session",
          limit(),
        );
        return response.ok ? { ok: true } : failure(error);
      } catch {
        return failure();
      }
    },
  };
}

/**
 * The code in the link that the app on the server's own computer opens. It leaves the address at once, before
 * the page asks for anything, so it's neither in the history nor on a shared screen.
 */
export function takeOneTimeCode(): string {
  if (window.location.pathname !== "/open") return "";
  const code = window.location.hash.slice(1);
  window.history.replaceState(null, "", "/");
  return code;
}

type Reply = Promise<{ data?: unknown; error?: unknown; response: Response }>;

/** For requests whose good answer is empty. */
async function done(request: Reply): Promise<{ ok: true } | Failure> {
  try {
    const { error, response } = await request;
    if (response.ok) return { ok: true };
    if (isProblem(error)) {
      return { ok: false, message: messageFor(error, response) };
    }
  } catch {
    // Fall through.
  }
  return { ok: false, message: unreachable };
}

/** A new address counts at once, or it waits until its link is used. */
async function waitingOr(request: Reply): Promise<EmailChangeResult> {
  const reply = await request.catch(() => undefined);
  if (reply?.response.status === 202 && isWaiting(reply.data)) {
    return { ok: true, waiting: reply.data };
  }
  return accountFrom(reply ? Promise.resolve(reply) : request);
}

const isWaiting = (value: unknown): value is WaitingEmail =>
  hasTexts(value, ["email", "expiresAt"]);

async function accountFrom(request: Reply): Promise<SignUpResult> {
  try {
    const { data, error, response } = await request;
    if (isAccount(data)) return { ok: true, account: data };
    if (isProblem(error)) {
      const message = messageFor(error, response);
      return error.code === "wrong_setup_code"
        ? { ok: false, message, wrongSetupCode: true }
        : { ok: false, message };
    }
  } catch {
    // Fall through.
  }
  return { ok: false, message: unreachable };
}

function messageFor(problem: Problem, response: Response): string {
  const seconds = Number(response.headers.get("Retry-After"));
  if (problem.code !== "too_many_attempts" || !(seconds > 0)) {
    return problem.message;
  }
  const [amount, unit] =
    seconds <= 60 ? [seconds, "second"] : [Math.ceil(seconds / 60), "minute"];
  const plural = amount === 1 ? "" : "s";
  return `Too many attempts. Try again in ${amount} ${unit}${plural}.`;
}

const areNamed = (value: unknown): value is NamedWorkspace[] =>
  Array.isArray(value) && value.every((one) => hasTexts(one, ["id", "name"]));

function isAccount(value: unknown): value is Account {
  return hasTexts(value, ["id", "name", "email"]);
}
