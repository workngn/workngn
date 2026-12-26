import { expect, test, vi } from "vitest";
import { createSession, nextState } from "./session";

const url = "http://test.local";
const ana = { id: "1", name: "Ana", email: "ana@example.com" };
const unreachable = "The server can't be reached. Try again in a moment.";

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function server(status: number, body?: unknown, headers = {}) {
  return vi.fn(async (_request: Request) => {
    const text = body === undefined ? null : JSON.stringify(body);
    return new Response(text, {
      status,
      headers: { "Content-Type": "application/json", ...headers },
    });
  });
}

function session(fetchFn: unknown) {
  return createSession(url, fetchFn as typeof fetch);
}

const problem = (code: string, message: string) => ({ code, message });

test("who is signed in", async () => {
  expect(await session(server(200, ana)).load()).toEqual({
    kind: "signed-in",
    account: ana,
  });
  const nobody = server(401, problem("not_signed_in", "No."));
  expect(await session(nobody).load()).toEqual({ kind: "signed-out" });
  const newServer = server(401, problem("no_account_yet", "Nobody."));
  expect(await session(newServer).load()).toEqual({
    kind: "signed-out",
    empty: true,
  });
  const locked = server(401, problem("setup_code_needed", "Nobody."));
  expect(await session(locked).load()).toEqual({
    kind: "signed-out",
    empty: true,
    needsCode: true,
  });
});

test("the app signs in with its one-time code, once", async () => {
  const sent: string[] = [];
  let refuse = false;
  const asked = async (request: Request) => {
    sent.push(new URL(request.url).pathname);
    if (sent.length === 1) throw new TypeError("failed");
    return refuse
      ? server(404, problem("code_ended", "Too late."))(request)
      : server(200, { ...ana, email: "" })(request);
  };
  const app = createSession(url, asked as typeof fetch, "secret");
  expect((await app.load()).kind).toBe("problem"); // nothing arrived, so it's sent again
  const both = await Promise.all([app.load(), app.load()]);
  const signedIn = { kind: "signed-in", account: { ...ana, email: "" } };
  expect(both).toEqual([signedIn, signedIn]);
  await app.load();
  const open = "/api/v1/one-time-sign-in";
  expect(sent).toEqual([open, open, "/api/v1/me"]);

  sent.length = 1;
  refuse = true;
  const late = createSession(url, asked as typeof fetch, "old");
  await late.load();
  expect(sent.slice(1)).toEqual([open, "/api/v1/me"]);
});

test("only the app can open an account without a password", async () => {
  const inApp = { kind: "signed-out", opensInApp: true } as const;
  const reply = server(401, problem("opens_in_app", "In the app."));
  expect(await session(reply).load()).toEqual(inApp);
  // Nobody is told to sign in again, because they can't.
  expect(nextState({ kind: "signed-in", account: ana }, inApp)).toEqual(inApp);
});

test.each([
  ["a server error", server(500, problem("server_error", "Oops."))],
  ["a proxy's error page", server(502, "<h1>Bad gateway</h1>")],
  ["wrong data", server(200, { id: 1 })],
  [
    "nothing listening",
    async () => {
      throw new TypeError("failed");
    },
  ],
])("%s doesn't look like being signed out", async (_name, fetchFn) => {
  expect((await session(fetchFn).load()).kind).toBe("problem");
});

test("signing in sends the details and returns the account", async () => {
  const fetchFn = server(200, ana);
  const result = await session(fetchFn).signIn("ana@example.com", "secret");
  expect(result).toEqual({ ok: true, account: ana });
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(`${request.method} ${request.url}`).toBe(`POST ${url}/api/v1/session`);
  expect(await request.json()).toEqual({
    email: "ana@example.com",
    password: "secret",
  });
});

test("signing up sends the details and returns the account", async () => {
  const fetchFn = server(201, ana);
  const result = await session(fetchFn).signUp("Ana", "ana@example.com", "pw");
  expect(result).toEqual({ ok: true, account: ana });
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(`${request.method} ${request.url}`).toBe(
    `POST ${url}/api/v1/accounts`,
  );
  expect(await request.json()).toEqual({
    name: "Ana",
    email: "ana@example.com",
    password: "pw",
  });
});

test("signing up with an invite link sends its code", async () => {
  const fetchFn = server(201, ana);
  await session(fetchFn).signUp("Ana", "ana@example.com", "pw", {
    invitation: "ABC",
  });
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(await request.json()).toMatchObject({ invitation: "ABC" });
});

test("signing up shows how to shorten a long password", async () => {
  const message =
    "Use a shorter password. The limit is 1,024 bytes. Some characters take more than one byte.";
  const refused = server(400, problem("invalid_request", message));
  expect(
    await session(refused).signUp("Ana", ana.email, "é".repeat(513)),
  ).toEqual({ ok: false, message });
});

test("a refusal shows the server's own message", async () => {
  const refused = server(401, problem("wrong_credentials", "It's wrong."));
  expect(await session(refused).signIn("a@b.c", "x")).toEqual({
    ok: false,
    message: "It's wrong.",
  });
});

test.each([
  ["1", "Too many attempts. Try again in 1 second."],
  ["30", "Too many attempts. Try again in 30 seconds."],
  ["61", "Too many attempts. Try again in 2 minutes."],
  ["900", "Too many attempts. Try again in 15 minutes."],
  ["soon", "Wait."],
])("after too many attempts it says how long: %s", async (after, message) => {
  const refused = server(429, problem("too_many_attempts", "Wait."), {
    "Retry-After": after,
  });
  expect(await session(refused).signIn("a@b.c", "x")).toEqual({
    ok: false,
    message,
  });
});

test("asking for a reset link", async () => {
  const fetchFn = server(202);
  const result = await session(fetchFn).requestReset("ana@example.com");
  expect(result).toEqual({ ok: true });
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(`${request.method} ${request.url}`).toBe(
    `POST ${url}/api/v1/password-resets`,
  );
  expect(await request.json()).toEqual({ email: "ana@example.com" });
});

test("choosing a new password keeps the code out of the address", async () => {
  const fetchFn = server(204);
  const result = await session(fetchFn).resetPassword("ABC", "new password");
  expect(result).toEqual({ ok: true });
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(`${request.method} ${request.url}`).toBe(
    `POST ${url}/api/v1/password-resets/use`,
  );
  expect(await request.json()).toEqual({
    code: "ABC",
    password: "new password",
  });
});

test("a refused reset never looks like success", async () => {
  const noMail = server(409, problem("mail_not_set_up", "Ask someone."));
  expect(await session(noMail).requestReset("a@b.c")).toEqual({
    ok: false,
    message: "Ask someone.",
  });
  const wait = server(429, problem("too_many_attempts", "Wait."), {
    "Retry-After": "30",
  });
  expect(await session(wait).requestReset("a@b.c")).toEqual({
    ok: false,
    message: "Too many attempts. Try again in 30 seconds.",
  });
  const ended = server(404, problem("reset_link_ended", "It ended."));
  expect(await session(ended).resetPassword("ABC", "x")).toEqual({
    ok: false,
    message: "It ended.",
  });
  const proxy = server(502, "<h1>Bad gateway</h1>");
  expect(await session(proxy).requestReset("a@b.c")).toEqual({
    ok: false,
    message: unreachable,
  });
});

test("signing out", async () => {
  const fetchFn = server(204);
  const ended = vi.fn();
  expect(await session(fetchFn).signOut("1", ended)).toEqual({ ok: true });
  expect(ended).not.toHaveBeenCalled();
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(`${request.method} ${request.url}`).toBe(
    `DELETE ${url}/api/v1/session`,
  );
  expect(request.headers.get("Workbench-Account")).toBe("1");
});

test("a page can't sign out someone else, and learns that its own person is gone", async () => {
  const ended = vi.fn();
  const refused = server(401, problem("not_signed_in", "No."));
  const result = await session(refused).signOut("1", ended);
  expect(result).toEqual({ ok: false, message: "No." });
  expect(ended).toHaveBeenCalledTimes(1);
});

const signedIn = (account = ana) => ({ kind: "signed-in", account }) as const;
const cy = { id: "3", name: "Cy", email: "cy@example.com" };

test("a page never turns into someone else's by itself", () => {
  const left = { kind: "signed-out", before: ana } as const;
  expect(nextState(signedIn(), signedIn(cy))).toEqual({ ...left, now: cy });
  expect(nextState(signedIn(), { kind: "signed-out" })).toEqual(left);
  expect(nextState(left, signedIn(cy))).toEqual({ ...left, now: cy });
  expect(nextState({ ...left, now: cy }, { kind: "signed-out" })).toEqual(left);
});

test("the same person carries on, also after someone else", () => {
  const left = { kind: "signed-out", before: ana, now: cy } as const;
  expect(nextState(signedIn(), signedIn())).toEqual(signedIn());
  expect(nextState(left, signedIn())).toEqual(signedIn());
});

test("a page that nobody was using, or that its person left, opens for anyone", () => {
  const free = { kind: "signed-out" } as const;
  expect(nextState(free, signedIn(cy))).toEqual(signedIn(cy));
  const chosen = { kind: "signed-out", byChoice: true } as const;
  expect(nextState(chosen, signedIn(cy))).toEqual(signedIn(cy));
});

test("a lost connection is explained, and never looks like success", async () => {
  const lost = session(async () => {
    throw new TypeError("failed");
  });
  const failed = { ok: false, message: unreachable };
  expect(await lost.signIn("a@b.c", "x")).toEqual(failed);
  expect(await lost.signUp("A", "a@b.c", "x")).toEqual(failed);
  expect(await lost.signOut("1", () => {})).toEqual(failed);
  expect(await lost.requestReset("a@b.c")).toEqual(failed);
  expect(await lost.resetPassword("ABC", "x")).toEqual(failed);
});

test("while a page asks who is signed in now, it says nothing yet", () => {
  const asking = { kind: "signed-out", before: ana, asking: true } as const;
  expect(nextState(asking, signedIn(cy))).toEqual({
    kind: "signed-out",
    before: ana,
    now: cy,
  });
  expect(nextState(asking, { kind: "signed-out" })).toEqual({
    kind: "signed-out",
    before: ana,
  });
});

test("changes the email address and the password with the current one", async () => {
  const email = server(200, ana);
  const answer = await session(email).changeEmail(
    ana.id,
    "old words",
    "ana@example.org",
    () => {},
  );
  expect(answer).toEqual({ ok: true, account: ana });
  const first = email.mock.calls[0]?.[0] as Request;
  expect(`${first.method} ${first.url}`).toBe(`PUT ${url}/api/v1/me/email`);
  expect(first.headers.get("Workbench-Account")).toBe(ana.id);
  expect(await first.json()).toEqual({
    current: "old words",
    email: "ana@example.org",
  });

  const waiting = { email: "ana@example.org", expiresAt: "2026-12-26T10:00Z" };
  expect(
    await session(server(202, waiting)).changeEmail(
      ana.id,
      "old words",
      "ana@example.org",
      () => {},
    ),
  ).toEqual({ ok: true, waiting });

  // A wrong password says so, and ends no session.
  const wrong = server(
    403,
    problem("wrong_credentials", "That isn't your password."),
  );
  const ended = vi.fn();
  expect(
    await session(wrong).changePassword(ana.id, "wrong", "new words", ended),
  ).toEqual({ ok: false, message: "That isn't your password." });
  expect(ended).not.toHaveBeenCalled();
  const second = wrong.mock.calls[0]?.[0] as Request;
  expect(`${second.method} ${second.url}`).toBe(
    `PUT ${url}/api/v1/me/password`,
  );
  expect(await second.json()).toEqual({
    current: "wrong",
    password: "new words",
  });
});

test("change only the signed-in person's name and show a refused name", async () => {
  const saved = server(200, ana);
  expect(await session(saved).changeName(ana.id, () => {}, " Ana ")).toEqual({
    ok: true,
    account: ana,
  });
  const request = saved.mock.calls[0]?.[0] as Request;
  expect(request.method).toBe("PUT");
  expect(request.url).toBe(`${url}/api/v1/me/name`);
  expect(request.headers.get("Workbench-Account")).toBe(ana.id);
  expect(await request.json()).toEqual({ name: " Ana " });
  const refused = server(
    400,
    problem("invalid_request", "Choose a visible name."),
  );
  expect(await session(refused).changeName(ana.id, () => {}, " ")).toEqual({
    ok: false,
    message: "Choose a visible name.",
  });
});
