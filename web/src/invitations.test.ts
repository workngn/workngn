import { expect, test, vi } from "vitest";
import {
  codeFromHash,
  createInvitations,
  inviteLink,
  isInviteLink,
  opensOnlyHere,
} from "./invitations";

const url = "http://test.local";
const acme = { id: "1", name: "Acme", role: "member" };
const link = { id: "7", createdBy: "Ana", expiresAt: "2027-01-01T00:00:00Z" };
const unreachable = "The server can't be reached. Try again in a moment.";
const ended = { code: "invitation_ended", message: "It ended." };

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    body === undefined
      ? new Response(null, { status })
      : Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createInvitations(
    url,
    "ana-1",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    expect(request.headers.get("Workbench-Account")).toBe("ana-1");
    return `${request.method} ${request.url} ${await request.text()}`;
  };
  return { api, sent, onSignedOut };
}

test("the code stays after the #, where browsers keep it to themselves", () => {
  const made = inviteLink("https://chat.example.com", "ABC");
  expect(made).toBe("https://chat.example.com/join#ABC");
  expect(new URL(made).pathname).toBe("/join");
  expect(codeFromHash(new URL(made).hash)).toBe("ABC");
  expect(codeFromHash("")).toBe("");
});

test("only our own join page counts as an invite link", () => {
  expect(isInviteLink("/join#ABC")).toBe(true);
  for (const other of ["/join", "/w/1", "//evil.com/join#A", undefined, 3]) {
    expect(isInviteLink(other)).toBe(false);
  }
});

test("looking up a link", async () => {
  const { api, sent } = setup(200, { workspaceName: "Acme" });
  expect(await api.lookUp("ABC")).toEqual({
    kind: "works",
    workspaceName: "Acme",
  });
  expect(await sent()).toBe(
    `POST ${url}/api/v1/invitations/look-up {"code":"ABC"}`,
  );
});

test("a link says who made it, if the server knows", async () => {
  const reply = { workspaceName: "Acme", invitedBy: "Bo" };
  const { api } = setup(200, reply);
  expect(await api.lookUp("ABC")).toEqual({ kind: "works", ...reply });
  const more = { ...reply, welcome: "We plan the shop here." };
  expect(await setup(200, more).api.lookUp("ABC")).toEqual({
    kind: "works",
    ...more,
  });
});

test("only an address of this computer itself works for nobody else", () => {
  for (const own of [
    "http://localhost:8080",
    "http://acme.localhost",
    "http://127.0.0.1:8080",
    "http://[::1]",
    "http://0.0.0.0:8080",
    "http://[::]",
  ])
    expect(opensOnlyHere(new URL(own).hostname), own).toBe(true);
  for (const shared of [
    "https://chat.example.com",
    "http://192.168.1.20:8080",
    "http://10.0.0.4",
    "http://anas-mac.local:8080",
    "http://office",
    "https://localhost.example.com",
    "http://[fd00::1]",
  ])
    expect(opensOnlyHere(new URL(shared).hostname), shared).toBe(false);
});

test("a link that ended is different from a server that can't be reached", async () => {
  expect(await setup(404, ended).api.lookUp("ABC")).toEqual({
    kind: "ended",
    message: "It ended.",
  });
  expect(
    await setup(502, { code: "x", message: "y" }).api.lookUp("ABC"),
  ).toEqual({ kind: "problem", message: unreachable });
});

test("accepting", async () => {
  const { api, sent } = setup(200, acme);
  expect(await api.accept("ABC")).toEqual({ ok: true, workspace: acme });
  expect(await sent()).toBe(
    `POST ${url}/api/v1/invitations/accept {"code":"ABC"}`,
  );
  expect(await setup(404, ended).api.accept("ABC")).toEqual({
    ok: false,
    message: "It ended.",
  });
});

test("the list, a new link and cancelling", async () => {
  const list = setup(200, { invitations: [link] });
  expect(await list.api.list("1")).toEqual({ ok: true, invitations: [link] });
  expect(await list.sent()).toBe(`GET ${url}/api/v1/workspaces/1/invitations `);

  const created = setup(201, { invitation: link, code: "ABC" });
  expect(await created.api.create("1", "Hello")).toEqual({
    ok: true,
    invitation: link,
    code: "ABC",
  });
  expect(await created.sent()).toBe(
    `POST ${url}/api/v1/workspaces/1/invitations {"welcome":"Hello"}`,
  );

  const cancelled = setup(204);
  expect(await cancelled.api.cancel("1", "7")).toEqual({ ok: true });
  expect(await cancelled.sent()).toBe(
    `DELETE ${url}/api/v1/workspaces/1/invitations/7 `,
  );
});

test("a refusal or wrong data never looks like success", async () => {
  const refused = { code: "owners_only", message: "Owners only." };
  const no = { ok: false, message: "Owners only." };
  expect(await setup(403, refused).api.list("1")).toEqual(no);
  expect(await setup(403, refused).api.create("1", "")).toEqual(no);
  expect(await setup(403, refused).api.cancel("1", "7")).toEqual(no);
  const wrong = { ok: false, message: unreachable };
  expect(await setup(200, {}).api.list("1")).toEqual(wrong);
  expect(await setup(201, { invitation: link }).api.create("1", "")).toEqual(
    wrong,
  );
});

test("being signed out is noticed", async () => {
  const { api, onSignedOut } = setup(401, {
    code: "not_signed_in",
    message: "No.",
  });
  await api.accept("ABC");
  expect(onSignedOut).toHaveBeenCalledOnce();
});
