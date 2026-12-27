import { createElement as h } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import { checkAfter } from "./asking";
import { BoardCard } from "./design";
import { keepRunTexts } from "./keptRunTexts";
import type { Live } from "./live";
import type { Message } from "./messages";
import { RunQuestion } from "./RunQuestion";
import { RunTextsContext } from "./RunTalk";
import {
  SendToAgent,
  ThreadAnswersContext,
  UseAsAnswer,
} from "./ThreadAnswers";
import { TicketChoices } from "./TicketFields";
import { decisionNews, TicketRuns } from "./TicketRuns";
import {
  createTickets,
  type Run,
  type Ticket,
  type TicketChanges,
  type Tickets,
} from "./tickets";

const load = vi.hoisted(() => vi.fn());
vi.mock("./useAnswer", () => ({ useAnswer: load }));
afterEach(() => {
  vi.restoreAllMocks();
  vi.useRealTimers();
});

const ana = { id: "a", name: "Ana" };
const agent = {
  id: "f",
  name: "Finch",
  ownerId: "a",
  users: [],
  status: "online",
} as unknown as Agent;
const at = "2026-12-26T10:00:00Z";
const waiting: Run = {
  id: "r",
  number: 1,
  agent,
  starter: ana,
  computerOwner: ana,
  createdAt: at,
  state: "waiting",
  model: "",
  level: "",
  stopping: false,
  needsFolder: false,
  computerChanged: false,
  textChanged: false,
  reason: "",
  detail: "",
};
const working: Run = { ...waiting, state: "working", takenAt: at };
const stopped: Run = {
  ...waiting,
  state: "stopped",
  endedAt: at,
  reason: "person",
};
const failed: Run = { ...working, state: "failed", endedAt: at };
const finished: Run = {
  ...working,
  state: "finished",
  endedAt: at,
  work: {
    saved: true,
    files: 0,
    folder: "",
    branch: "",
    commit: "",
    hidden: 0,
    hooks: [],
    unclear: [],
    leftOut: [],
  },
};
const accepted = (name: string) => ({
  ...finished,
  accepted: { person: { id: name, name }, commit: "", acceptedAt: at },
});
const started: Run = { ...waiting, id: "s", number: 2 };
const back = { ...started, continues: 1 };
const question = {
  number: 1,
  kind: "question" as const,
  text: "Which?",
  choices: [] as string[],
  askedAt: at,
};
const asks: Run = { ...working, state: "paused", question };
const wants: Run = { ...asks, question: { ...question, kind: "command" } };
const answered = (author: string, decision?: "once" | "refused"): Run => ({
  ...asks,
  question: {
    ...question,
    kind: decision ? "command" : "question",
    answer: { author, decision, text: decision ? "" : "Blue", answeredAt: at },
  },
});
const sent: Run = {
  ...working,
  messages: [
    {
      number: 1,
      messageId: "m",
      author: "Ana",
      text: "Blue",
      state: "waiting",
      sentAt: at,
    },
  ],
};
const message = { id: "m", text: "Blue", threadId: "t" } as Message;
const start = {
  agentId: "f",
  ticketRun: 0,
} as NonNullable<TicketChanges["start"]>;

function page(run: Run | undefined, api: Tickets) {
  const live = {} as Live;
  const agents = [agent];
  if (!run) {
    load.mockReturnValueOnce([{ ok: true, members: [] }]);
    return renderToStaticMarkup(
      h(TicketChoices, {
        ticket: { status: "todo", priority: "none" } as Ticket,
        agents,
        defaultId: undefined,
        hasOtherAgents: false,
        question: null,
        accountId: "a",
        live,
        assignees: vi.fn(),
        send: vi.fn(),
        latest: { get: vi.fn(), show: vi.fn() },
      }),
    );
  }
  const runs = [run];
  const comments = [{ id: "c", text: "Blue", author: ana, createdAt: at }];
  load
    .mockReturnValueOnce([{ ok: true, runs }])
    .mockReturnValue([{ ok: true, comments }]);
  const props = {
    api,
    agents,
    accountId: "a",
    address: "/",
    status: "in_review" as const,
  };
  return renderToStaticMarkup(
    h(
      MemoryRouter,
      null,
      h(TicketRuns, {
        ...props,
        ticketId: "t",
        assignee: agent.id,
        projectId: "p",
        channelId: "c",
        name: "PAY-1",
        base: "/",
        home: "c",
        computers: [],
        live,
        retry: run.state === "failed" ? vi.fn() : undefined,
      }),
      h(
        ThreadAnswersContext.Provider,
        { value: { ...props, runs, onChange: vi.fn() } },
        h(UseAsAnswer, { message, onOpen: vi.fn() }),
        h(SendToAgent, { message, onOpen: vi.fn() }),
      ),
    ),
  );
}

// Each cell gives the run, what the page says and which action it offers or removes.
type Cell = [Run | undefined, string, string];
type Row = [
  name: string,
  send: (api: Tickets) => Promise<{ ok: boolean }>,
  neverArrived: Cell,
  lostReply: Cell,
  after40Seconds: Cell,
  someoneElse: Cell,
  reloaded: Cell,
];
const doubt = "may not have arrived";
const done: Cell = [accepted("Ana"), "Accepted by Ana", "-Accept result"];
const waits: Cell = [waiting, "Waiting", "Stop"];
const ends: Cell = [stopped, "Stopped", "-Stop"];
const runs: Cell = [started, "Waiting", "Stop"];
const yes: Cell = [answered("Ana", "once"), "Ana allowed", "-Allow once"];
const no: Cell = [answered("Ana", "refused"), "Ana refused", "-Refuse"];
const reply: Cell = [answered("Ana"), "Ana answered", "-Use as answer"];
const other: Cell = [answered("Bo"), "Bo answered", "-Answer Finch"];
const queued: Cell = [sent, "Blue", "-Send to Finch"];
const continued: Cell = [back, "Waiting", "-Send back to Finch"];
const review: Cell = [accepted("Bo"), "Accepted by Bo", "-Send back to Finch"];
const rows: Row[] = [
  [
    "start",
    (a) => a.change("t", { status: "todo", start }),
    [undefined, doubt, "Finch"],
    waits,
    waits,
    ends,
    waits,
  ],
  [
    "answer",
    (a) => a.answer("r", { question: 1, text: "Blue" }),
    [asks, doubt, "Answer Finch"],
    reply,
    reply,
    other,
    reply,
  ],
  [
    "Use as answer",
    (a) => a.answer("r", { question: 1, text: "Blue", messageId: "m" }),
    [asks, doubt, "Use as answer"],
    reply,
    reply,
    other,
    reply,
  ],
  [
    "allow once",
    (a) => a.decide("r", 1, "once"),
    [wants, doubt, "Allow once"],
    yes,
    yes,
    no,
    yes,
  ],
  [
    "refuse",
    (a) => a.decide("r", 1, "refuse"),
    [wants, doubt, "Refuse"],
    no,
    no,
    yes,
    no,
  ],
  [
    "send a message",
    (a) => a.sendToAgent("r", "m", "Blue"),
    [working, doubt, "Send to Finch"],
    queued,
    queued,
    ends,
    queued,
  ],
  [
    "stop",
    (a) => a.stop("r"),
    [working, doubt, "Stop"],
    ends,
    ends,
    done,
    ends,
  ],
  [
    "accept",
    (a) => a.accept("r", ""),
    [finished, doubt, "Accept result"],
    done,
    done,
    continued,
    done,
  ],
  [
    "send back with comments",
    (a) =>
      a.change("t", {
        status: "todo",
        start: { ...start, continues: "r", comments: ["c"] },
      }),
    [finished, doubt, "Send back to Finch"],
    continued,
    continued,
    review,
    continued,
  ],
  [
    "start again",
    (a) =>
      a.change("t", {
        status: "todo",
        start: { ...start, ticketRun: 1 },
      }),
    [failed, doubt, "Retry"],
    runs,
    runs,
    ends,
    runs,
  ],
  [
    "take a waiting ticket back",
    (a) => a.change("t", { status: "backlog", stop: "r" }),
    [waiting, doubt, "Stop"],
    ends,
    ends,
    done,
    ends,
  ],
];
test.each(rows)("%s after a lost reply", async (...row: Row) => {
  const [, send, ...cells] = row;
  vi.useFakeTimers();
  vi.spyOn(AbortSignal, "timeout").mockImplementation((ms) => {
    const controller = new AbortController();
    setTimeout(() => controller.abort(), ms);
    return controller.signal;
  });
  for (const [i, [run, words, action]] of cells.entries()) {
    const fetcher = vi.fn<typeof fetch>(async (request) => {
      if (!(request instanceof Request)) throw new Error("Expected a request");
      if (request.method === "GET")
        return Response.json({ runs: run ? [run] : [] });
      if (i === 2)
        return new Promise<Response>((resolve, reject) => {
          request.signal.addEventListener("abort", () =>
            reject(request.signal.reason),
          );
          setTimeout(
            () => resolve(new Response(null, { status: 204 })),
            40_000,
          );
        });
      throw new TypeError("Disconnected");
    });
    const connect = () =>
      createTickets("https://example.com", "w", "a", vi.fn(), fetcher);
    const api = connect();
    const result = send(api);
    await vi.advanceTimersByTimeAsync(15_000);
    expect(await result).toMatchObject({
      ok: false,
      unreachable: true,
      message: expect.stringContaining(i ? doubt : words),
    });
    await vi.advanceTimersByTimeAsync(25_000);
    expect(fetcher).toHaveBeenCalledTimes(1);

    // News and a reload both replace the run. The first start is an assignee choice.
    const current = i === 4 ? connect() : api;
    const fresh = await current.runs("t");
    if (!fresh.ok) throw new Error(fresh.message);
    const html = page(fresh.runs[0], current);
    if (i) {
      expect(html).toContain(words);
      expect(html).not.toContain(doubt);
    }
    const offers =
      html.match(/<(button|option)\b[^>]*>.*?<\/\1>/gs)?.join(" ") ?? "";
    if (action.startsWith("-")) expect(offers).not.toContain(action.slice(1));
    else expect(offers).toContain(action);
  }
});

test.each([
  [sent, "Blue"],
  [accepted("Ana"), "Accepted by Ana"],
  [answered("Ana", "once"), "Ana allowed"],
  [{ ...working, stopping: true }, "stop"],
] as const)("the spoken update includes the outcome of %s", (run, words) => {
  expect(decisionNews(run)).toContain(words);
});

test("a lost decision checks the run without sending again", async () => {
  const reload = vi.fn();
  const api = createTickets(
    "https://example.com",
    "w",
    "a",
    vi.fn(),
    async () => {
      throw new TypeError("Disconnected");
    },
  );
  await checkAfter(api.stop("r"), reload);
  expect(reload).toHaveBeenCalledOnce();
});

test("a lost decision leaves the move uncertain on the board", () => {
  const html = renderToStaticMarkup(
    h(BoardCard, { number: "PAY-1", title: "Pay", href: "/", problem: doubt }),
  );
  expect(html).toContain(doubt);
  expect(html).not.toContain("Not moved");
});

test("a newer question cannot say that an earlier answer didn't arrive", () => {
  const answers = keepRunTexts(
    { accountId: "a", workspaceId: "w" },
    () => false,
  ).of("r", "answers");
  answers.set("1", "Blue");
  const html = renderToStaticMarkup(
    h(
      RunTextsContext.Provider,
      { value: () => answers },
      h(RunQuestion, {
        agents: [agent],
        accountId: "a",
        address: "/",
        api: {} as Tickets,
        run: { ...asks, question: { ...question, number: 2 } },
        onChange: vi.fn(),
      }),
    ),
  );
  expect(html).toContain("“Blue”");
  expect(html).toContain("Your text for question 1");
});
