import { expect, test, vi } from "vitest";
import { askOwner, createMembers, inviteHint, onlyOwner } from "./members";

const url = "http://test.local";
const ana = {
  id: "7",
  name: "Ana",
  role: "owner" as const,
  joinedAt: "2027-01-01T00:00:00Z",
};
const bo = { ...ana, id: "8", name: "Bo", role: "member" as const };
const unreachable = "The server can't be reached. Try again in a moment.";

test("the invitation hint names up to two owners", () => {
  const cy = { ...ana, id: "9", name: "Cy" };
  const dan = { ...ana, id: "10", name: "Dan" };
  expect(inviteHint([ana, bo])).toBe("Ana can invite people and change roles.");
  expect(inviteHint([ana, bo, cy])).toBe(
    "Ana and Cy can invite people and change roles.",
  );
  expect(inviteHint([ana, bo, cy, dan])).toBe(
    "The owners can invite people and change roles.",
  );
});

test("a member hears whom to ask", () => {
  const cy = { ...ana, id: "9", name: "Cy" };
  const dan = { ...ana, id: "10", name: "Dan" };
  expect(askOwner([ana, bo])).toBe("Ask Ana.");
  expect(askOwner([ana, bo, cy])).toBe("Ask Ana or Cy.");
  expect(askOwner([ana, bo, cy, dan])).toBe("Ask one of them.");
});

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    body === undefined
      ? new Response(null, { status })
      : Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createMembers(
    url,
    "1",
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

test("the list", async () => {
  const { api, sent } = setup(200, { members: [ana, bo] });
  expect(await api.list()).toEqual({ ok: true, members: [ana, bo] });
  expect(await sent()).toBe(`GET ${url}/api/v1/workspaces/1/members `);
});

test("changing a role", async () => {
  const { api, sent } = setup(200, { ...bo, role: "owner" });
  expect(await api.changeRole("8", "owner")).toEqual({ ok: true });
  expect(await sent()).toBe(
    `PATCH ${url}/api/v1/workspaces/1/members/8 {"role":"owner"}`,
  );
});

test("removing someone", async () => {
  const { api, sent } = setup(204);
  expect(await api.remove("8")).toEqual({ ok: true });
  expect(await sent()).toBe(`DELETE ${url}/api/v1/workspaces/1/members/8 `);
});

test("a refusal or wrong data never looks like success", async () => {
  const refused = { code: "last_owner", message: "The last owner." };
  const no = { ok: false, message: "The last owner." };
  expect(await setup(404, refused).api.list()).toEqual(no);
  expect(await setup(409, refused).api.changeRole("7", "member")).toEqual(no);
  expect(await setup(409, refused).api.remove("7")).toEqual(no);
  const wrong = { ok: false, message: unreachable };
  expect(await setup(200, {}).api.list()).toEqual(wrong);
  expect(await setup(200, { members: [{ id: "7" }] }).api.list()).toEqual(
    wrong,
  );
  expect(await setup(502).api.remove("7")).toEqual(wrong);
});

test("being signed out is noticed", async () => {
  const problem = { code: "not_signed_in", message: "No." };
  const { api, onSignedOut } = setup(401, problem);
  await api.list();
  await api.changeRole("8", "owner");
  await api.remove("8");
  expect(onSignedOut).toHaveBeenCalledTimes(3);
});

test("only the last owner has to stay", () => {
  expect(onlyOwner([ana, bo], ana)).toBe(true);
  expect(onlyOwner([ana, bo], bo)).toBe(false);
  expect(onlyOwner([ana, { ...bo, role: "owner" }], ana)).toBe(false);
});
