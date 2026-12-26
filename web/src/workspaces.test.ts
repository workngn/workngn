import { expect, test, vi } from "vitest";
import { createWorkspaces } from "./workspaces";

const url = "http://test.local";
const acme = { id: "1", name: "Acme", role: "owner" };
const unreachable = "The server can't be reached. Try again in a moment.";

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json(body ?? {}, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createWorkspaces(
    url,
    "ana-1",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  return { api, fetchFn, onSignedOut };
}

async function sentBy(fetchFn: ReturnType<typeof setup>["fetchFn"]) {
  const request = fetchFn.mock.calls[0]?.[0] as Request;
  expect(request.headers.get("Workbench-Account")).toBe("ana-1");
  return [request.method, request.url, await request.json()];
}

test("the list", async () => {
  const { api, onSignedOut } = setup(200, { workspaces: [acme] });
  expect(await api.list()).toEqual({ ok: true, workspaces: [acme] });
  expect(onSignedOut).not.toHaveBeenCalled();
});

test.each([
  ["a server error", 500, { code: "server_error", message: "Oops." }],
  ["wrong data", 200, { workspaces: [{ id: 1 }] }],
  ["no list", 200, {}],
])("%s is not an empty list", async (_name, status, body) => {
  const { api } = setup(status, body);
  expect(await api.list()).toEqual({ ok: false, message: unreachable });
});

test("creating", async () => {
  const { api, fetchFn } = setup(201, acme);
  expect(await api.create("Acme")).toEqual({ ok: true, workspace: acme });
  expect(await sentBy(fetchFn)).toEqual([
    "POST",
    `${url}/api/v1/workspaces`,
    { name: "Acme" },
  ]);
});

test("renaming", async () => {
  const { api, fetchFn } = setup(200, acme);
  expect(await api.rename("1", "Acme", "Old")).toEqual({
    ok: true,
    workspace: acme,
  });
  expect(await sentBy(fetchFn)).toEqual([
    "PATCH",
    `${url}/api/v1/workspaces/1`,
    { name: "Acme", nameFrom: "Old" },
  ]);
});

test("a refusal shows the server's own message", async () => {
  const { api } = setup(403, { code: "owners_only", message: "Owners only." });
  expect(await api.rename("1", "x")).toEqual({
    ok: false,
    message: "Owners only.",
  });
});

test("every request notices that the person was signed out", async () => {
  const { api, onSignedOut } = setup(401, {
    code: "not_signed_in",
    message: "No.",
  });
  await api.list();
  await api.create("x");
  await api.rename("1", "x");
  expect(onSignedOut).toHaveBeenCalledTimes(3);
});

test("a lost connection is explained, and doesn't sign anyone out", async () => {
  const onSignedOut = vi.fn();
  const api = createWorkspaces(url, "ana-1", onSignedOut, async () => {
    throw new TypeError("failed");
  });
  const failed = { ok: false, message: unreachable };
  expect(await api.list()).toEqual(failed);
  expect(await api.create("x")).toEqual(failed);
  expect(await api.rename("1", "x")).toEqual(failed);
  expect(onSignedOut).not.toHaveBeenCalled();
});

test("deleting, and bringing it back", async () => {
  const { api, fetchFn } = setup(200);
  expect(await api.delete("1", "Acme", "secret words")).toEqual({ ok: true });
  expect(await sentBy(fetchFn)).toEqual([
    "POST",
    `${url}/api/v1/workspaces/1/deletion`,
    { name: "Acme", password: "secret words" },
  ]);
  const gone = {
    id: "1",
    name: "Acme",
    deletedBy: "Ana",
    until: "2027-01-25T10:00:00Z",
    mayRestore: true,
  };
  expect(await setup(200, { workspaces: [gone] }).api.listDeleted()).toEqual({
    ok: true,
    workspaces: [gone],
  });
  expect((await setup(200, {}).api.listDeleted()).ok).toBe(false);
  expect(await setup(200, acme).api.restore("1")).toEqual({
    ok: true,
    workspace: acme,
  });
});

test("deciding about the example, and removing it", async () => {
  const pretend = (reply: Response) => {
    const fetchFn = vi.fn(async (_request: Request) => reply);
    const api = createWorkspaces(
      url,
      "ana-1",
      vi.fn(),
      fetchFn as typeof fetch,
    );
    return { api, fetchFn };
  };
  const saved = pretend(new Response(null, { status: 204 }));
  expect(await saved.api.decideExample("1", "sent_back")).toEqual({ ok: true });
  expect(await sentBy(saved.fetchFn)).toEqual([
    "PUT",
    `${url}/api/v1/workspaces/1/example`,
    { decision: "sent_back" },
  ]);
  const removed = pretend(new Response(null, { status: 204 }));
  expect(await removed.api.removeExample("1")).toEqual({ ok: true });
  expect(removed.fetchFn.mock.calls[0]?.[0].method).toBe("DELETE");
  const gone = setup(404, { code: "not_found", message: "No example." });
  expect(await gone.api.decideExample("1", "accepted")).toEqual({
    ok: false,
    message: "No example.",
  });
  const broken = setup(500);
  expect(await broken.api.removeExample("1")).toEqual({
    ok: false,
    message: unreachable,
  });
});
