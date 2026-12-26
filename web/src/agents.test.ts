import { expect, test, vi } from "vitest";
import { agentGroups } from "./AgentsPage";
import {
  type Agent,
  createAgents,
  defaultFirst,
  ownComputers,
  peopleToAdd,
  putAgent,
  sharedWords,
  stateWords,
} from "./agents";
import type { Computer } from "./computers";

const url = "http://test.local";
const all = `${url}/api/v1/workspaces/1/agents`;
const claude: Agent = {
  id: "7",
  name: "Claude",
  instructions: "Run the tests.",
  tool: "claude",
  model: "",
  level: "",
  ownerId: "ana-1",
  ownerName: "Ana",
  computerId: "c",
  computerName: "Anas-MacBook",
  status: "online",
  lastSeenAt: "2027-01-02T14:02:00Z",
  archived: false,
  users: [],
};
const details = { id: "7", name: "Claude", instructions: "", computerId: "c" };

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    status === 204
      ? new Response(null, { status })
      : Response.json(body ?? null, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createAgents(
    url,
    "1",
    "ana-1",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    // Someone else may have signed in in another tab. Then the server refuses this.
    expect(request.headers.get("Workbench-Account")).toBe("ana-1");
    return `${request.method} ${request.url} ${await request.text()}`;
  };
  return { api, sent, onSignedOut };
}

test("the list", async () => {
  const { api, sent } = setup(200, { agents: [claude] });
  expect(await api.list()).toEqual({ ok: true, agents: [claude] });
  expect(await sent()).toBe(`GET ${all} `);
});

test("the default agent comes with the list, and stands first", async () => {
  const other = { ...claude, id: "8" };
  const { api } = setup(200, { agents: [claude, other], defaultAgentId: "8" });
  expect(await api.list()).toEqual({
    ok: true,
    agents: [claude, other],
    defaultId: "8",
  });
  expect(defaultFirst([claude, other], "8")).toEqual([other, claude]);
  expect(defaultFirst([claude, other])).toEqual([claude, other]);
  const refused = setup(403, { code: "not_yours", message: "Ask its owner." });
  expect(await refused.api.setDefault("8", true)).toEqual({
    ok: false,
    message: "Ask its owner.",
  });
  expect(await refused.sent()).toBe(`PUT ${all}/8/default `);
});

test("every change brings back the agent as it is now", async () => {
  const good = { ok: true, agent: claude };
  const create = setup(201, claude);
  expect(await create.api.create(details)).toEqual(good);
  expect(await create.sent()).toBe(`POST ${all} ${JSON.stringify(details)}`);
  const change = setup(200, claude);
  expect(
    await change.api.change("7", { computerId: { from: "c", to: "d" } }),
  ).toEqual(good);
  expect(await change.sent()).toBe(
    `PATCH ${all}/7 {"computerId":{"from":"c","to":"d"}}`,
  );
  const archive = setup(200, claude);
  expect(await archive.api.archive("7")).toEqual(good);
  expect(await archive.sent()).toBe(`PUT ${all}/7/archive `);
  const restore = setup(200, claude);
  expect(await restore.api.restore("7")).toEqual(good);
  expect(await restore.sent()).toBe(`DELETE ${all}/7/archive `);
  const share = setup(200, claude);
  expect(await share.api.share("7", "bo-1")).toEqual(good);
  expect(await share.sent()).toBe(`PUT ${all}/7/users/bo-1 `);
  const unshare = setup(200, claude);
  expect(await unshare.api.unshare("7", "bo-1")).toEqual(good);
  expect(await unshare.sent()).toBe(`DELETE ${all}/7/users/bo-1 `);
});

test("taking the instructions out of earlier runs brings nothing back", async () => {
  const took = setup(204);
  expect(await took.api.takeInstructionsOut("7")).toEqual({ ok: true });
  expect(await took.sent()).toBe(`DELETE ${all}/7/earlier-instructions `);
  const refusal = { code: "agent_busy", message: "It has a run." };
  expect(await setup(409, refusal).api.takeInstructionsOut("7")).toEqual({
    ok: false,
    message: refusal.message,
  });
});

test("a refusal or wrong data never looks like success", async () => {
  const everything = (api: ReturnType<typeof createAgents>) =>
    Promise.all([
      api.list(),
      api.create(details),
      api.change("7", {}),
      api.archive("7"),
      api.restore("7"),
      api.share("7", "bo-1"),
      api.unshare("7", "bo-1"),
    ]);
  const refusal = { code: "name_taken", message: "You already have one." };
  for (const got of await everything(setup(409, refusal).api)) {
    expect(got).toEqual({ ok: false, message: refusal.message });
  }
  const unreachable = "The server can't be reached. Try again in a moment.";
  for (const wrong of [
    {},
    { ...claude, status: "asleep" },
    { ...claude, archived: "no" },
    { ...claude, users: undefined },
    { ...claude, users: [{ id: "bo-1" }] },
  ]) {
    const body = { ...wrong, agents: [wrong] };
    for (const got of await everything(setup(200, body).api)) {
      expect(got).toEqual({ ok: false, message: unreachable });
    }
  }
  const signedOut = setup(401, { code: "not_signed_in", message: "No." });
  await everything(signedOut.api);
  expect(signedOut.onSignedOut).toHaveBeenCalledTimes(7);
});

test("each state has its own words and its own sign, so nobody needs the color", () => {
  const states = (["online", "offline", "needs_computer"] as const).map(
    (status) => stateWords({ ...claude, status }),
  );
  expect(states.map((state) => state.words)).toEqual([
    "Online",
    "Computer is offline",
    "Needs a computer",
  ]);
  expect(new Set(states.map((state) => state.icon)).size).toBe(3);
  expect(stateWords({ ...claude, archived: true }).words).toBe("Archived");
});

test("an agent can only go to your own computers that are connected", () => {
  const computer = (id: string, change: Partial<Computer> = {}): Computer => ({
    id,
    name: id,
    system: "macOS",
    ownerId: "ana-1",
    ownerName: "Ana",
    status: "online",
    lastSeenAt: "2027-01-02T14:02:00Z",
    ...change,
  });
  const list = [
    computer("on"),
    computer("off", { status: "offline" }), // work will wait for it
    computer("gone", { status: "disconnected" }),
    computer("bos", { ownerId: "bo-1" }),
  ];
  expect(ownComputers(list, "ana-1").map((one) => one.id)).toEqual([
    "on",
    "off",
  ]);
});

test("the list says whether you can use someone's agent, and whom to ask", () => {
  const shared = { ...claude, users: [{ id: "bo-1", name: "Bo" }] };
  expect(sharedWords(shared, "bo-1")).toBe("You can use it");
  expect(sharedWords(shared, "cleo-1")).toBe("Ask Ana to use it");
  expect(sharedWords(shared, "ana-1")).toBeUndefined(); // it's hers, and the list says so
  expect(sharedWords({ ...shared, archived: true }, "bo-1")).toBeUndefined();
});

test("only people who can't use it yet can be added", () => {
  const people = ["ana-1", "bo-1", "cleo-1"].map((id) => ({
    id,
    name: id,
    role: "member" as const,
    joinedAt: "2027-01-02T14:02:00Z",
  }));
  const shared = { ...claude, users: [{ id: "bo-1", name: "Bo" }] };
  expect(peopleToAdd(people, shared).map((one) => one.id)).toEqual(["cleo-1"]);
});

test("a changed agent takes the place of the old one", () => {
  const other = { ...claude, id: "8", name: "Reviewer" };
  const renamed = { ...claude, name: "Zoe" };
  expect(putAgent([claude, other], renamed)).toEqual([renamed, other]);
  expect(putAgent([other], claude)).toEqual([other, claude]);
});

test("finds parts of both names in either order and counts each choice", () => {
  const mine = { ...claude, name: "Café helper", ownerName: "João" };
  const other = {
    ...mine,
    id: "8",
    ownerId: "bo",
    status: "needs_computer" as const,
  };
  const agents = [mine, other, { ...claude, id: "9" }];
  for (const search of ["JOA afe", "CAFÉ   joa"]) {
    expect(agentGroups(agents, search, mine.ownerId)).toEqual({
      all: [mine, other],
      usable: [mine],
      yours: [mine],
      needs: [other],
    });
  }
});

test("the default comes before usable agents, then the rest, by name", () => {
  const shared = {
    ...claude,
    id: "8",
    name: "Beta",
    ownerId: "bo",
    users: [{ id: claude.ownerId, name: "Ana" }],
  };
  const first = { ...claude, id: "9", name: "Zulu" };
  const last = { ...shared, id: "10", name: "Alpha", users: [] };
  expect(
    agentGroups([last, claude, first, shared], "", claude.ownerId, first.id)
      .all,
  ).toEqual([first, shared, claude, last]);
});
