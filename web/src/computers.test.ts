import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
  type Computer,
  canDisconnect,
  createComputers,
  lastSeen,
  type Outcome,
  waitForAnswer,
} from "./computers";

const url = "http://test.local";
const all = `${url}/api/v1/workspaces/1`;
const laptop: Computer = {
  id: "7",
  name: "Anas-MacBook",
  system: "macOS (arm64)",
  ownerId: "1",
  ownerName: "Ana",
  status: "online",
  lastSeenAt: "2027-01-02T14:02:00",
};
const unreachable = "The server can't be reached. Try again in a moment.";
const ended = { code: "code_ended", message: "This code doesn't work." };

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body?: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    body === undefined
      ? new Response(null, { status })
      : Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createComputers(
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

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

test("the list", async () => {
  const { api, sent } = setup(200, { computers: [laptop] });
  expect(await api.list()).toEqual({ ok: true, computers: [laptop] });
  expect(await sent()).toBe(`GET ${all}/computers `);
});

test("disconnecting", async () => {
  const { api, sent } = setup(204);
  expect(await api.disconnect("7")).toEqual({ ok: true });
  expect(await sent()).toBe(`DELETE ${all}/computers/7 `);
});

test("asking a computer to look again", async () => {
  const { api, sent } = setup(204);
  expect(await api.check("7")).toEqual({ ok: true });
  expect(await sent()).toBe(`POST ${all}/computers/7/check `);
  const offline = { code: "computer_offline", message: "It's offline." };
  expect(await setup(409, offline).api.check("7")).toEqual({
    ok: false,
    message: "It's offline.",
  });
});

test("the approved folders, and taking one back", async () => {
  const folder = {
    projectId: "p",
    prefix: "APP",
    projectName: "Web app",
    name: "web-app",
    removed: false,
  };
  const { api, sent } = setup(200, { folders: [folder] });
  expect(await api.folders("7")).toEqual({ ok: true, folders: [folder] });
  expect(await sent()).toBe(`GET ${all}/computers/7/folders `);
  const remove = setup(204);
  expect(await remove.api.removeFolder("7", "p")).toEqual({ ok: true });
  expect(await remove.sent()).toBe(`DELETE ${all}/computers/7/folders/p `);
  const refused = setup(403, { code: "not_yours", message: "No." });
  const no = { ok: false, message: "No." };
  expect(await refused.api.removeFolder("7", "p")).toEqual(no);
  for (const wrong of [{}, { folders: [{ ...folder, removed: "no" }] }]) {
    expect((await setup(200, wrong).api.folders("7")).ok).toBe(false);
  }
});

test("looking up a code, then connecting", async () => {
  const found = { name: "Anas-MacBook", system: "macOS (arm64)" };
  const look = setup(200, found);
  expect(await look.api.lookUp("bktm wrzd")).toEqual({ ok: true, ...found });
  expect(await look.sent()).toBe(
    `POST ${all}/pairings/look-up {"code":"bktm wrzd"}`,
  );
  const claim = setup(200, { id: "p", state: "asked" });
  expect(await claim.api.claim("bktm wrzd")).toEqual({ ok: true, id: "p" });
  expect(await claim.sent()).toBe(
    `POST ${all}/pairings/claim {"code":"bktm wrzd"}`,
  );
});

test("how connecting went", async () => {
  for (const state of ["asked", "connected", "refused", "ended"]) {
    const { api, sent } = setup(200, { id: "p", state });
    expect(await api.outcome("p")).toEqual({ ok: true, state });
    expect(await sent()).toBe(`GET ${all}/pairings/p `);
  }
  // The server forgets a pairing after an hour. It may have been a yes, so don't call it too late.
  const forgotten = setup(404, ended);
  expect(await forgotten.api.outcome("p")).toEqual({
    ok: true,
    state: "forgotten",
  });
});

test("a refusal or wrong data never looks like success", async () => {
  const no = { ok: false, message: ended.message };
  expect(await setup(404, ended).api.list()).toEqual(no);
  expect(await setup(403, ended).api.disconnect("7")).toEqual(no);
  expect(await setup(404, ended).api.lookUp("x")).toEqual(no);
  expect(await setup(404, ended).api.claim("x")).toEqual(no);
  const wrong = { ok: false, message: unreachable };
  const { api } = setup(200, {});
  expect(await api.list()).toEqual(wrong);
  expect(await api.lookUp("x")).toEqual(wrong);
  expect(await api.claim("x")).toEqual(wrong);
  expect(await api.outcome("p")).toEqual(wrong);
  for (const change of [{ status: "asleep" }, { ownerId: undefined }]) {
    const computers = [{ ...laptop, ...change }];
    expect(await setup(200, { computers }).api.list()).toEqual(wrong);
  }
  expect(await setup(200, { id: "p", state: "new" }).api.outcome("p")).toEqual(
    wrong,
  );
  expect(await setup(502).api.disconnect("7")).toEqual(wrong);
});

test("being signed out is noticed", async () => {
  const problem = { code: "not_signed_in", message: "No." };
  const { api, onSignedOut } = setup(401, problem);
  await api.list();
  await api.disconnect("7");
  await api.lookUp("x");
  await api.claim("x");
  await api.outcome("p");
  expect(onSignedOut).toHaveBeenCalledTimes(5);
});

test("only its owner and workspace owners can disconnect a computer", () => {
  expect(canDisconnect(laptop, "1", "member")).toBe(true);
  expect(canDisconnect(laptop, "2", "member")).toBe(false);
  expect(canDisconnect(laptop, "2", "owner")).toBe(true);
  const gone = { ...laptop, status: "disconnected" as const };
  expect(canDisconnect(gone, "1", "owner")).toBe(false);
});

test("when it was last seen, with the day only when it isn't today", () => {
  const seen = (now: string) => lastSeen(laptop, new Date(now), "en-GB");
  expect(seen("2027-01-02T23:59:00")).toBe("Last seen 14:02");
  expect(seen("2027-01-03T00:01:00")).toBe("Last seen 2 January at 14:02");
  expect(seen("2028-01-02T14:03:00")).toBe("Last seen 2 January 2027 at 14:02");
});

test("it asks every 2 seconds until the computer has answered", async () => {
  const replies: Outcome[] = [
    { ok: true, state: "asked" },
    { ok: false, message: unreachable },
    { ok: true, state: "asked" },
    { ok: true, state: "connected" },
  ];
  const ask = vi.fn(async () => replies.shift() as Outcome);
  const heard: Outcome[] = [];
  waitForAnswer(ask, (outcome) => heard.push(outcome));
  await vi.advanceTimersByTimeAsync(0);
  expect(ask).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(1999);
  expect(ask).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(1);
  expect(ask).toHaveBeenCalledTimes(2);
  await vi.advanceTimersByTimeAsync(60_000);
  expect(ask).toHaveBeenCalledTimes(4);
  expect(heard.at(1)).toEqual({ ok: false, message: unreachable });
  expect(heard.at(-1)).toEqual({ ok: true, state: "connected" });
});

test("it stops asking when the person leaves", async () => {
  let answer = (_outcome: Outcome) => {};
  const ask = vi.fn(
    () =>
      new Promise<Outcome>((done) => {
        answer = done;
      }),
  );
  const heard = vi.fn();
  const stop = waitForAnswer(ask, heard);
  stop(); // while a question is on its way
  answer({ ok: true, state: "asked" });
  await vi.advanceTimersByTimeAsync(10_000);
  expect(heard).not.toHaveBeenCalled();
  expect(ask).toHaveBeenCalledTimes(1);

  const stopLater = waitForAnswer(ask, heard);
  answer({ ok: true, state: "asked" });
  await vi.advanceTimersByTimeAsync(1000);
  stopLater(); // between two questions
  await vi.advanceTimersByTimeAsync(10_000);
  expect(ask).toHaveBeenCalledTimes(2);
});
