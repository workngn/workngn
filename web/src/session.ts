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
      empty?: true; // nobody has an account on this server yet
      needsCode?: true; // and the first one needs the code that the server printed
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
  if (next.kind === "signed-out") return { kind: "signed-out", before };
  if (next.account.id === before.id) return next;
  return { kind: "signed-out", before, now: next.account };
}

type Failure = { ok: false; message: string };

/** The answer to signing in or up: the account, or a message to show. */
export type SignInResult = { ok: true; account: Account } | Failure;
type SignUpResult = SignInResult | (Failure & { wrongSetupCode: true });

export type Session = ReturnType<typeof createSession>;

/** Everything the page can ask about signing in. Nothing here throws. */
export function createSession(baseUrl: string, fetchFn: typeof fetch = fetch) {
  // These work without signing in, or find out who is. A wrong password ends no session.
  const client = connect(baseUrl, null, () => {}, fetchFn);

  return {
    async load(): Promise<SessionState> {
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

function isAccount(value: unknown): value is Account {
  return hasTexts(value, ["id", "name", "email"]);
}
