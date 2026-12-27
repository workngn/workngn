import { expect, test, vi } from "vitest";
import { changeWithQuestions } from "./StartQuestion";
import { createTickets, holds, newer, type Ticket } from "./tickets";

const url = "http://test.local";
const ticket: Ticket = {
  id: "t",
  projectId: "p",
  number: 12,
  title: "Login fails",
  description: "Only in Safari",
  status: "todo",
  priority: "none",
  creator: { id: "b", name: "Bo" },
  createdAt: "2026-12-24T10:00:00Z",
  channelId: "c",
  threadId: "m",
  version: 1,
  descriptionVersion: 1,
  place: "nnnnnnnn",
};
const draft = { id: "t", title: "Login fails", description: "Only in Safari" };
const unreachable = "The server can't be reached. Try again in a moment.";

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createTickets(
    url,
    "1",
    "a",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    const path = request.url.replace(`${url}/api/v1/workspaces/1`, "");
    return `${request.method} ${path} ${await request.text()}`.trim();
  };
  const address = (n: number) => fetchFn.mock.calls[n]?.[0].url ?? "";
  return { api, sent, address, onSignedOut };
}

test("the list, in the server's order", async () => {
  const { description: _, ...short } = ticket;
  const tickets = [{ ...short, id: "2" }, short];
  const { api, sent } = setup(200, { tickets });
  expect(await api.list("p")).toEqual({ ok: true, tickets });
  expect(await sent()).toBe("GET /projects/p/tickets");

  const own = setup(200, { tickets });
  expect(await own.api.mine()).toEqual({ ok: true, tickets });
  expect(await own.sent()).toBe("GET /my-tickets");
  const runs = [
    { ticket: short, number: 2, since: ticket.createdAt, question: "Which?" },
    { ticket: short, number: 1, since: ticket.createdAt },
    { ticket: short, number: 2, since: ticket.createdAt, ended: "failed" },
  ];
  const waiting = setup(200, { runs });
  expect(await waiting.api.myRuns()).toEqual({ ok: true, runs });
  expect(await waiting.sent()).toBe("GET /my-runs");
  const broken = setup(200, { runs: [{ ticket: short }] });
  expect((await broken.api.myRuns()).ok).toBe(false);
  const named = setup(200, { tickets });
  expect(await named.api.named(["APP-12"])).toEqual({ ok: true, tickets });
  expect(await named.sent()).toBe('POST /tickets/named {"names":["APP-12"]}');
});

test("one ticket, and a new one", async () => {
  const one = setup(200, ticket);
  expect(await one.api.get("t")).toEqual({ ok: true, ticket });
  expect(await one.sent()).toBe("GET /tickets/t");
  const added = setup(201, ticket);
  expect(await added.api.create("p", draft)).toEqual({ ok: true, ticket });
  expect(await added.sent()).toBe(
    'POST /projects/p/tickets {"id":"t","title":"Login fails","description":"Only in Safari"}',
  );
});

test("a change that starts an agent needs a yes", async () => {
  const one = setup(409, { code: "start_needs_yes", message: "No." });
  expect(await one.api.change("t", { status: "todo" })).toEqual({
    ok: false,
    message: "No.",
    needsYes: true,
  });
  const late = setup(409, { code: "changed_meanwhile", message: "Late." });
  expect(await late.api.change("t", { status: "todo" })).toMatchObject({
    changed: true,
  });
  const stops = setup(409, { code: "stop_needs_yes", message: "Works." });
  expect(await stops.api.change("t", { status: "done" })).toMatchObject({
    stops: true,
  });
  const start = {
    agentId: "a",
    computerId: "",
    text: "t",
    minutes: 60,
    cost: 10,
    model: "",
    level: "",
    ticketStatus: "backlog",
    ticketAgentId: "",
    ticketRun: 0,
  };
  const names = {
    agentName: "Claude",
    ownerName: "Bo",
    computerName: "",
    needsFolder: false,
    text: { parts: [], leftOut: 0 },
  };
  const preview = setup(200, { ...names, start });
  expect(await preview.api.preview("t", "a")).toEqual({
    ok: true,
    preview: { ...names, start },
  });
  expect(await preview.sent()).toBe("GET /tickets/t/run-preview?agentId=a");
  const strange = setup(200, { ...names, start: {} });
  expect(await strange.api.preview("t")).toMatchObject({ ok: false });
});

test("a change, and the history", async () => {
  const assignee = { kind: "person" as const, id: "b", name: "Bo" };
  const changed = { ...ticket, assignee, version: 2 };
  const one = setup(200, changed);
  expect(await one.api.change("t", { assigneeId: "b" })).toEqual({
    ok: true,
    ticket: changed,
  });
  expect(await one.sent()).toBe('PATCH /tickets/t {"assigneeId":"b"}');

  const person = { id: "b", name: "Bo" };
  const changedAt = "2026-12-24T10:00:00Z";
  const changes = [{ number: 1, field: "title", person, changedAt }];
  const past = setup(200, { changes, earlier: false });
  expect(await past.api.history("t")).toEqual({
    ok: true,
    changes,
    earlier: false,
  });
  expect(await past.sent()).toBe("GET /tickets/t/changes");
  await past.api.history("t", 7);
  expect(new URL(past.address(1)).search).toBe("?before=7");
  const broken = setup(200, { changes: [{ ...changes[0], person: {} }] });
  expect(await broken.api.history("t")).toEqual({
    ok: false,
    message: unreachable,
  });
});

test("of two answers, the newer one counts", () => {
  const answer = (version: number) => ({
    ok: true as const,
    ticket: { ...ticket, version },
  });
  const missing = {
    ok: false as const,
    message: "Gone.",
    missing: true as const,
  };
  expect(newer(answer(2), answer(1))).toEqual(answer(2));
  expect(newer(answer(2), answer(3))).toEqual(answer(3));
  expect(newer(answer(2), missing)).toBe(missing);
  expect(newer(missing, answer(1))).toEqual(answer(1));
});

test("only a ticket that isn't there counts as missing", async () => {
  const problem = (code: string) => ({ code, message: "Sorry." });
  expect(await setup(404, problem("not_found")).api.get("t")).toEqual({
    ok: false,
    message: "Sorry.",
    missing: true,
  });
  expect(await setup(500, problem("server_error")).api.get("t")).toEqual({
    ok: false,
    message: "Sorry.",
  });
});

test("an answer that can't be read is a problem", async () => {
  const problem = { ok: false, message: unreachable };
  for (const body of [
    {},
    { ...ticket, number: "12" },
    { ...ticket, creator: {} },
    { ...ticket, title: 1 },
    { ...ticket, version: undefined },
    { ...ticket, assignee: {} },
  ]) {
    expect(await setup(200, body).api.get("t")).toEqual(problem);
    expect(await setup(200, { tickets: [body] }).api.list("p")).toEqual(
      problem,
    );
  }
});

test("the page hears that nobody is signed in", async () => {
  const code = "not_signed_in";
  const { api, onSignedOut } = setup(401, { code, message: "Sign in." });
  await api.list("p");
  expect(onSignedOut).toHaveBeenCalled();
});

test("a ticket holds a draft, whatever the space around it", () => {
  const typed = {
    ...draft,
    title: " Login fails ",
    description: "\n\nOnly in Safari\u0085 ",
  };
  expect(holds(ticket, typed)).toBe(true);
  expect(
    holds(
      { ...ticket, description: undefined },
      { ...draft, description: " " },
    ),
  ).toBe(true);
  expect(holds(ticket, { ...draft, title: "Login" })).toBe(false);
  expect(holds(ticket, { ...draft, description: "" })).toBe(false);
});

test("the ticket of a thread", async () => {
  const thread = { channelId: "c", messageId: "m" };
  const free = setup(200, { taken: false });
  expect(await free.api.ofThread(thread)).toEqual({ ok: true, taken: false });
  expect(await free.sent()).toBe("GET /channels/c/messages/m/ticket");
  const hidden = setup(200, { taken: true });
  expect(await hidden.api.ofThread(thread)).toEqual({ ok: true, taken: true });
  const seen = setup(200, { taken: true, ticket });
  expect(await seen.api.ofThread(thread)).toEqual({
    ok: true,
    taken: true,
    ticket,
  });
  const strange = setup(200, { taken: true, ticket: { id: "t" } });
  expect(await strange.api.ofThread(thread)).toEqual({
    ok: false,
    message: unreachable,
  });
  const added = setup(201, ticket);
  const { id, title } = draft;
  expect(await added.api.createFromThread("p", { id, title }, thread)).toEqual({
    ok: true,
    ticket,
  });
  expect(await added.sent()).toBe(
    'POST /projects/p/tickets {"id":"t","title":"Login fails","thread":{"channelId":"c","messageId":"m"}}',
  );
});

const assigned = {
  ...ticket,
  assignee: { kind: "agent", id: "a", name: "Claude" },
} as const;
const run = {
  agent: { id: "a", name: "Claude" },
  id: "r",
  state: "waiting",
  stopping: false,
} as const;

const pretend = () => ({
  change: vi.fn(),
  get: vi.fn(),
  preview: vi.fn(),
  runs: vi.fn(),
});

test("a no keeps the ticket and the agent's work unchanged", async () => {
  const api = pretend();
  const ask = vi.fn();
  for (const state of ["waiting", "working", "paused"] as const) {
    api.runs.mockResolvedValue({ ok: true, runs: [{ ...run, state }] });
    for (const changes of [
      { status: "done" },
      { status: "cancelled" },
      { assigneeId: "b" },
      { assigneeId: "" },
      { agentId: "other" },
    ] as const) {
      ask.mockClear();
      expect(await changeWithQuestions(api, assigned, changes, ask)).toEqual({
        ok: false,
        message: "",
      });
      expect(ask).toHaveBeenCalledWith({ stop: "Claude" });
      expect(api.change).not.toHaveBeenCalled();
    }
  }
});

test("only a move that can stop work checks runs, and a yes keeps the drop position", async () => {
  const api = {
    ...pretend(),
    change: vi.fn().mockResolvedValue({ ok: true, ticket }),
  };
  const ask = vi.fn().mockResolvedValue(true);
  const move = { status: "done", place: { above: "next" } } as const;
  await changeWithQuestions(api, ticket, move, ask);
  await changeWithQuestions(api, assigned, { priority: "low" }, ask);
  await changeWithQuestions(api, assigned, { agentId: "a" }, ask);
  await changeWithQuestions(api, assigned, { status: assigned.status }, ask);
  expect(api.runs).not.toHaveBeenCalled();
  for (const state of ["finished", "failed", "interrupted", "stopped"]) {
    api.runs.mockResolvedValue({ ok: true, runs: [{ ...run, state }] });
    await changeWithQuestions(api, assigned, move, ask);
  }
  expect(ask).not.toHaveBeenCalled();
  expect(api.change).toHaveBeenCalledTimes(8);
  api.change.mockClear();
  api.runs.mockResolvedValue({ ok: true, runs: [run] });
  await changeWithQuestions(api, assigned, move, ask);
  expect(ask).toHaveBeenCalledOnce();
  expect(api.change).toHaveBeenCalledExactlyOnceWith("t", {
    ...move,
    stop: run.id,
  });
});

test("exactly the moves that stop the agent ask", async () => {
  const asksFor = async (state: string, stopping = false) => {
    const asked: string[] = [];
    for (const status of [
      "backlog",
      "in_progress",
      "in_review",
      "done",
      "cancelled",
    ] as const) {
      const api = pretend();
      api.change.mockResolvedValue({ ok: true, ticket });
      api.runs.mockResolvedValue({
        ok: true,
        runs: [{ ...run, state, stopping }],
      });
      const from = { ...assigned, status: "todo" } as const;
      await changeWithQuestions(api, from, { status }, async () => {
        asked.push(status);
        return true;
      });
    }
    return asked;
  };
  const allButProgress = ["backlog", "in_review", "done", "cancelled"];
  expect(await asksFor("waiting")).toEqual([
    "backlog",
    "in_progress",
    "in_review",
    "done",
    "cancelled",
  ]);
  expect(await asksFor("working")).toEqual(allButProgress);
  expect(await asksFor("paused")).toEqual(allButProgress);
  expect(await asksFor("finished")).toEqual([]);
  expect(await asksFor("working", true)).toEqual([]); // it stops already
});

test("a suggestion to close the ticket also waits for a yes", async () => {
  const api = pretend();
  const accept = vi.fn().mockResolvedValue({ ok: true, ticket });
  const ask = vi
    .fn()
    .mockResolvedValueOnce(undefined)
    .mockResolvedValueOnce(true);
  const close = () =>
    changeWithQuestions(
      api,
      assigned,
      { status: "done" },
      ask,
      undefined,
      accept,
    );
  const failure = { ok: false, message: unreachable };
  api.runs
    .mockResolvedValueOnce(failure)
    .mockResolvedValue({ ok: true, runs: [run] });
  expect(await close()).toEqual(failure);
  expect(ask).not.toHaveBeenCalled();
  expect(await close()).toEqual({ ok: false, message: "" });
  expect(accept).not.toHaveBeenCalled();
  expect(await close()).toEqual({ ok: true, ticket });
  expect(accept).toHaveBeenCalledExactlyOnceWith(run.id);
  expect(api.change).not.toHaveBeenCalled();
});

test("an agent that began after the page looked isn't stopped without a yes", async () => {
  const stops = { ok: false, message: "Works.", stops: true };
  const saved = { ok: true, ticket };
  const working = { ...run, state: "working" };
  const move = { status: "done" } as const;
  for (const suggested of [false, true]) {
    for (const from of [ticket, assigned]) {
      const attempt = async (says: true | undefined, now = [working]) => {
        const api = pretend();
        const save = suggested ? vi.fn() : api.change;
        save.mockResolvedValueOnce(stops).mockResolvedValue(saved);
        // Nothing worked when the page looked. For a ticket without an agent, it doesn't even look.
        if (from === assigned)
          api.runs.mockResolvedValueOnce({ ok: true, runs: [] });
        api.runs.mockResolvedValue({ ok: true, runs: now });
        const ask = vi.fn().mockResolvedValue(says);
        const accept = suggested ? save : undefined;
        const result = await changeWithQuestions(
          api,
          from,
          move,
          ask,
          undefined,
          accept,
        );
        return { result, save, ask };
      };
      const no = await attempt(undefined);
      expect(no.ask).toHaveBeenCalledExactlyOnceWith({ stop: "Claude" });
      expect(no.result).toEqual({ ok: false, message: "" });
      expect(no.save).toHaveBeenCalledOnce();
      const yes = await attempt(true);
      expect(yes.result).toEqual(saved);
      expect(yes.save).toHaveBeenCalledTimes(2);
      expect(yes.save.mock.lastCall).toEqual(
        suggested ? [run.id] : ["t", { ...move, stop: run.id }],
      );
      const over = await attempt(true, []); // it ended before the page could ask
      expect(over.result).toEqual(stops);
      expect(over.ask).not.toHaveBeenCalled();
    }
  }
});

test("a lost ticket change can be retried, a refusal with the same words cannot", async () => {
  const api = createTickets(url, "1", "a", vi.fn(), async () => {
    throw new TypeError("No connection");
  });
  const change = { priority: "high" } as const;
  expect(await api.change("t", change)).toMatchObject({
    ok: false,
    unreachable: true,
  });
  const refused = setup(403, { code: "forbidden", message: unreachable });
  expect(await refused.api.change("t", change)).toEqual({
    ok: false,
    message: unreachable,
  });
});

test("another agent for this run is asked about too, before anything is saved", async () => {
  const start = (agentId: string) => ({ agentId }) as never;
  const api = {
    ...pretend(),
    change: vi
      .fn()
      .mockResolvedValueOnce({ ok: false, message: "", needsYes: true })
      .mockResolvedValue({ ok: true, ticket: assigned }),
    preview: vi.fn(async (_: string, agentId?: string) => ({
      ok: true as const,
      preview: { agentName: agentId, start: start(agentId ?? "") } as never,
    })),
  };
  const ask = vi
    .fn()
    .mockResolvedValueOnce({ other: "b" })
    .mockResolvedValue(start("b"));
  await changeWithQuestions(api, ticket, { agentId: "a" }, ask);
  expect(ask.mock.calls.map(([prompt]) => prompt.agentId)).toEqual(["a", "b"]);
  expect(api.preview).toHaveBeenLastCalledWith("t", "b");
  expect(api.change).toHaveBeenCalledTimes(2);
  expect(api.change.mock.calls[1]?.[1]).toMatchObject({
    agentId: "b",
    start: { agentId: "b" },
  });
});

test("an agent that the ticket has already isn't exchanged", async () => {
  const api = pretend();
  api.change.mockResolvedValue({ ok: false, message: "", needsYes: true });
  api.runs.mockResolvedValue({ ok: true, runs: [] });
  api.preview.mockResolvedValue({ ok: true, preview: { start: {} } });
  const ask = vi.fn();
  await changeWithQuestions(api, assigned, { status: "todo" }, ask);
  expect(ask).toHaveBeenCalledOnce();
  expect(ask.mock.calls[0]?.[0]).not.toHaveProperty("agentId");
});

test("the list after a departure asks about just that person", async () => {
  const { api, sent } = setup(200, { tickets: [] });
  expect(await api.mine("bo")).toEqual({ ok: true, tickets: [] });
  expect(await sent()).toBe("GET /my-tickets?left=bo");
});

test("a changed file can say whether preparation changed it, or leave that out", async () => {
  const file = {
    number: 1,
    name: "example",
    kind: "changed",
    added: 1,
    removed: 0,
    hidden: 0,
    executable: false,
  };
  for (const flag of [{}, { prepared: true }, { prepared: false }]) {
    const changes = { state: "here", files: [{ ...file, ...flag }] };
    expect(await setup(200, changes).api.changes.list("run")).toEqual({
      ok: true,
      changes,
    });
  }
  const bad = { state: "here", files: [{ ...file, prepared: "false" }] };
  expect((await setup(200, bad).api.changes.list("run")).ok).toBe(false);
});

test("a stale Backlog ticket cannot move to Todo before the agent is confirmed", async () => {
  const api = pretend();
  const old = { ...assigned, status: "backlog" } as const;
  const removed = { ok: false, message: "The ticket no longer has an agent." };
  api.preview.mockResolvedValue(removed);
  api.change.mockResolvedValue({ ok: true, ticket });
  const ask = vi.fn();
  expect(await changeWithQuestions(api, old, { status: "todo" }, ask)).toEqual(
    removed,
  );
  expect(ask).not.toHaveBeenCalled();
  expect(api.change).not.toHaveBeenCalled();
  api.preview.mockResolvedValue({
    ok: true,
    preview: { start: { agentId: "a" } },
  });
  await changeWithQuestions(api, old, { status: "todo" }, ask);
  expect(ask).toHaveBeenCalledOnce();
  expect(api.change).not.toHaveBeenCalled();
});
