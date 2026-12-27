import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import type { Computer } from "./computers";
import {
  canWake,
  codexCommand,
  endReason,
  getsWords,
  leavesWords,
  leftBehind,
  releaseWords,
  runWords,
  sentWords,
  startWords,
  toolWords,
  waitsBecause,
  workspaceWords,
} from "./runWords";
import { nextNews } from "./TicketRuns";
import type { Preview, Run } from "./tickets";

const run: Run = {
  id: "r",
  number: 1,
  agent: { id: "a", name: "Claude" },
  starter: { id: "p", name: "Ana" },
  state: "waiting",
  stopping: false,
  needsFolder: false,
  computerChanged: false,
  textChanged: false,
  model: "",
  level: "",
  reason: "",
  detail: "",
  createdAt: "2026-12-24T10:00:00Z",
};
const agent = {
  computerName: "Laptop",
  ownerId: "bo",
  ownerName: "Bo",
  users: [{ id: "p", name: "Ana" }],
} as unknown as Agent;

test("a message to an agent says how far it got", () => {
  const sent = {
    number: 5,
    messageId: "m",
    author: "Bo",
    sentAt: "2026-12-24T10:00:00Z",
    text: "Use blue",
    state: "waiting",
  } as const;
  expect(sentWords(sent, "Claude")).toBe("“Use blue” by Bo: Waiting.");
  expect(
    sentWords({ ...sent, state: "heard", chosenBy: "Ana" }, "Claude"),
  ).toBe("“Use blue” by Bo, sent by Ana: Claude has it.");
  expect(sentWords({ ...sent, text: "x".repeat(999) }, "Claude")).toContain(
    `${"x".repeat(200)}…” by Bo`,
  );
  expect(sentWords({ ...sent, state: "late" }, "Claude")).toContain(
    "Claude had already ended",
  );
  expect(sentWords({ ...sent, text: "", gone: "deleted" }, "Claude")).toBe(
    "A message by Bo that was deleted later: Claude doesn't get it.",
  );
});

test("a waiting run says what it waits for", () => {
  const words = (status: Agent["status"]) =>
    runWords(run, { ...agent, status }, "PAY-1", "me", []);
  expect(words("offline")).toContain("Bo's computer Laptop is offline");
  expect(words("offline")).not.toContain("app there, or run this");
  const mine = { ...agent, ownerId: "me", status: "offline" } as Agent;
  expect(runWords(run, mine, "PAY-1", "me", [])).toContain(
    "app there, or run this",
  );
  expect(canWake(run, mine, "me", [])).toBe(true);
  expect(canWake(run, mine, "bo", [])).toBe(false);
  expect(canWake({ ...run, textChanged: true }, mine, "me", [])).toBe(false);
  expect(words("needs_computer")).toContain("until Bo chooses");
  expect(words("online")).toContain("turn on Laptop");
  const blockedBy = { tickets: ["PAY-2", "OPS-7"], unseen: true };
  expect(runWords({ ...run, blockedBy }, mine, "PAY-1", "me", [])).toBe(
    "It waits, because this ticket is blocked by PAY-2, OPS-7 and a ticket that you can't see. It starts by itself when nothing blocks the ticket any more.",
  );
  expect(canWake({ ...run, blockedBy }, mine, "me", [])).toBe(false);
  expect(runWords(run, undefined, "PAY-1", "me", [])).toBe(
    "It waits for its turn.",
  );
  expect(
    runWords({ ...run, needsFolder: true }, agent, "PAY-1", "me", []),
  ).toBe(
    "No folder is approved for PAY on Laptop yet, so it waits. To approve one, Bo opens “This Computer…” in the Workngn app there, or runs this: workngn-runner allow PAY <folder>",
  );
  const beta = [{ id: agent.computerId, channel: "beta" }] as Computer[];
  expect(
    runWords({ ...run, needsFolder: true }, agent, "PAY-1", "me", beta),
  ).toContain(
    "in the Workngn Beta app there, or runs this: workngn-runner-beta allow PAY <folder>",
  );
});

test("people who hear the page get each reason for waiting in a few words", () => {
  const computers = [{ id: "l" }] as Computer[];
  const says = (more: Partial<Run>, status: Agent["status"] = "online") =>
    waitsBecause(
      { ...run, ...more },
      { ...agent, computerId: "l", status } as Agent,
      computers,
    );
  const blockedBy = { tickets: ["PAY-2"], unseen: false };
  expect(says({ blockedBy }, "offline")).toBe(
    "because this ticket is blocked by PAY-2",
  );
  expect(says({}, "offline")).toBe("because Laptop is offline");
  expect(says({}, "needs_computer")).toBe("because it has no computer");
  expect(says({})).toBe("for its turn on Laptop");
  expect(says({ needsFolder: true })).toContain("no folder");
  expect(says({ pausedUntil: "2026-12-25T00:00:00Z" })).toContain("cost limit");
  expect(says({ textChanged: true, blockedBy })).toContain("ticket changed");
  // Not loaded yet, so nobody knows the reason.
  expect(waitsBecause(run, undefined, computers)).toBeUndefined();
  expect(
    waitsBecause(run, { ...agent, status: "offline" } as Agent, []),
  ).toBeUndefined();
});

test("a new reason for waiting is said once, and one that was only loaded never", () => {
  let known: Parameters<typeof nextNews>[0];
  const hear = (state: string, reason?: string) => {
    const next = nextNews(known, state, reason);
    known = next.known;
    return next.say;
  };
  expect(hear("it waits")).toBeUndefined();
  expect(hear("it waits", "because of PAY-2")).toBeUndefined();
  expect(hear("it waits", "because Laptop is offline")).toBe(
    "it waits because Laptop is offline",
  );
  expect(hear("it waits", "because Laptop is offline")).toBeUndefined();
  expect(hear("it waits")).toBeUndefined();
  expect(hear("it waits", "because Laptop is offline")).toBeUndefined();
  expect(hear("it works now")).toBe("it works now");
  expect(hear("it works now")).toBeUndefined();
  expect(hear("it waits", "for its turn")).toBe("it waits for its turn");
});

test("a decision about a run is said once, also after a lost connection", () => {
  let known: Parameters<typeof nextNews>[0];
  const hear = (state: string, decision?: string) => {
    const next = nextNews(known, state, undefined, decision);
    known = next.known;
    return next.say;
  };
  expect(hear("it asks", "")).toBeUndefined();
  expect(hear("nobody knows")).toBe("nobody knows");
  expect(hear("it asks", "Ana answered.")).toBe("it asks. Ana answered.");
  expect(hear("it works", "Ana answered.")).toBe("it works");
  expect(hear("it asks", "")).toBe("it asks");
});

test("a run over the day's cost limit says when it goes on", () => {
  const until = new Date(2026, 11, 25);
  const paused = { ...run, pausedUntil: until.toISOString() };
  const online = { ...agent, status: "online" } as Agent;
  vi.useFakeTimers({ now: new Date(2026, 11, 24, 15) });
  try {
    const tomorrow = new Intl.DateTimeFormat(undefined, {
      day: "numeric",
      month: "short",
      hour: "numeric",
      minute: "2-digit",
    });
    expect(runWords(paused, online, "PAY-1", "me", [])).toContain(
      `cost limit for today. It goes on after ${tomorrow.format(until)},`,
    );
    vi.setSystemTime(until); // the day itself is left out
    const time = new Intl.DateTimeFormat(undefined, { timeStyle: "short" });
    expect(runWords(paused, online, "PAY-1", "me", [])).toContain(
      `It goes on after ${time.format(until)},`,
    );
  } finally {
    vi.useRealTimers();
  }
});

test("a run says so when agents can't work on the computer yet", () => {
  const mine = {
    ...agent,
    ownerId: "me",
    computerId: "c",
    tool: "claude",
  } as Agent;
  const words = (
    state: "found" | "unsupported" | "ready",
    status: Agent["status"],
    more: Partial<Run> = {},
  ) => {
    const tools = {
      git: "ready",
      checkedAt: "2026-12-25T10:00:00Z",
      tools: [{ tool: "claude", state, version: "", key: "unsupported" }],
    };
    const computers = [{ id: "c", tools }] as Computer[];
    const now = { ...mine, status };
    const said = runWords({ ...run, ...more }, now, "PAY-1", "me", computers);
    return [said, canWake({ ...run, ...more }, now, "me", computers)];
  };
  const wait =
    "It waits because agents can't work on Laptop yet. It starts by itself when they can.";
  expect(words("found", "online")).toEqual([wait, false]);
  expect(words("unsupported", "online")).toEqual([wait, false]);
  // Bringing it online wouldn't help.
  expect(words("found", "offline")).toEqual([wait, false]);
  expect(words("ready", "online")[0]).toBe(
    "It waits for its turn on Laptop. Agents there work one after another, and what was started first comes first.",
  );
  const pausedUntil = "2026-12-27T00:00:00Z";
  expect(words("ready", "online", { pausedUntil })[0]).toContain(
    ", or once you raise the limits there.",
  );
  expect(words("ready", "offline")[1]).toBe(true);
  // What somebody has to do comes first.
  expect(words("found", "online", { textChanged: true })[0]).toContain(
    "Stop this run. The ticket goes back to Backlog. Move it to Todo to start again.",
  );
  expect(words("found", "needs_computer")[0]).toContain("until Bo chooses");
});

test("the question names the agent, the computer and the limits", () => {
  const start = {
    agentId: "a",
    computerId: "c",
    text: "t",
    minutes: 60,
    cost: 10,
    model: "",
    level: "" as const,
    ticketStatus: "backlog" as const,
    ticketAgentId: "",
    ticketRun: 0,
  };
  const names = {
    agentName: "Claude",
    ownerName: "Bo",
    needsFolder: false,
    text: { parts: [], leftOut: 0 },
  };
  expect(startWords({ ...names, computerName: "Laptop", start }, "PAY-1")).toBe(
    "It works on Bo's computer Laptop, for up to 60 minutes or about US$10.",
  );
  expect(startWords({ ...names, computerName: "", start }, "PAY-1")).toContain(
    "It waits until Bo chooses a computer for it.",
  );
  const blockedBy = { tickets: ["PAY-2"], unseen: false };
  expect(
    startWords({ ...names, computerName: "Laptop", blockedBy, start }, "PAY-1"),
  ).toContain(
    "US$10. PAY-1 is blocked by PAY-2, so it waits. It starts by itself",
  );
  const without = { ...names, computerName: "Laptop", needsFolder: true };
  expect(startWords({ ...without, start }, "PAY-1")).toContain(
    "US$10. No folder is approved for PAY on Laptop yet",
  );
});

test("the question says which work the agent begins without", () => {
  const leaves = { agentName: "Rex", branch: "agent/PAY-1-1", run: 1 };
  const words = (agentName: string) =>
    leavesWords({ agentName, leaves } as Preview);
  expect(words("Max")).toBe(
    "Max starts from the beginning, without the changes of Rex from run 1 and without what people added to them. All of it stays on the branch agent/PAY-1-1, but once Max has finished, only the new result can be accepted.",
  );
  expect(words("Rex")).toContain("without its own changes from run 1 and");
  expect(leavesWords({ agentName: "Max" } as Preview)).toBe("");
});

test("a run that ended badly says why", () => {
  const failed: Run = { ...run, state: "failed", reason: "no-start" };
  expect(
    runWords({ ...failed, reason: "time-limit" }, agent, "PAY-1", "me", []),
  ).toContain("time limit");
  expect(
    runWords(
      { ...failed, detail: "The disk is full" },
      agent,
      "PAY-1",
      "me",
      [],
    ),
  ).toBe("The disk is full");
  expect(runWords(failed, agent, "PAY-1", "me", [])).toContain(
    "The program on its computer says why",
  );
  expect(
    runWords({ ...failed, reason: "no-key" }, agent, "PAY-1", "me", []),
  ).toContain("no key for Claude Code");
  expect(
    runWords({ ...failed, reason: "own-workngn" }, agent, "PAY-1", "me", []),
  ).toContain("its computer has a Workngn of its own");
});

test("the question says whose messages the agent gets", () => {
  const by = (...authors: string[]) =>
    getsWords({
      leftOut: 0,
      parts: authors.map((author) => ({
        kind: "message",
        author,
        text: "x",
      })),
    });
  expect(by()).toBe("It gets the ticket.");
  expect(by("Ana")).toBe("It gets the ticket and 1 message by Ana.");
  expect(by("Ana", "Bo", "Ana")).toBe(
    "It gets the ticket and 3 messages by Ana and Bo.",
  );
  const parts = [{ kind: "linked" as const, text: "Paying" }];
  expect(getsWords({ leftOut: 0, parts })).toBe(
    "It gets the ticket. It also gets a linked ticket.",
  );
  const skill = (name: string, version: number) => ({
    skillId: name,
    name,
    description: "x",
    version,
    takenAway: false,
  });
  expect(
    getsWords({ leftOut: 0, parts: [], skills: [skill("tests", 3)] }),
  ).toBe("It gets the ticket. It can use the skill tests (version 3).");
  const secret = (name: string, website: string) => ({
    name,
    website,
    takenAway: false,
  });
  expect(
    getsWords({
      leftOut: 0,
      parts: [],
      secrets: [
        secret("CRATES_TOKEN", "crates.io"),
        secret("NPM_TOKEN", "registry.npmjs.org"),
      ],
    }),
  ).toBe(
    "It gets the ticket. It can use CRATES_TOKEN at crates.io and NPM_TOKEN at registry.npmjs.org.",
  );
  expect(
    getsWords({
      leftOut: 0,
      parts: [],
      skills: [skill("tests", 3), skill("words", 1)],
    }),
  ).toBe(
    "It gets the ticket. It can use the skills tests (version 3) and words (version 1).",
  );
});

test("the question says what else the agent can read", () => {
  const start = {
    agentId: "a",
    computerId: "c",
    text: "t",
    minutes: 1,
    cost: 1,
    model: "",
    level: "" as const,
    ticketStatus: "backlog" as const,
    ticketAgentId: "",
    ticketRun: 0,
  };
  const preview = {
    agentName: "Claude",
    ownerName: "Ana",
    computerName: "laptop",
    needsFolder: false,
    text: { leftOut: 0, parts: [] },
  };
  expect(workspaceWords({ ...preview, start })).toBe("");
  const may = { ...preview, start: { ...start, workspace: true } };
  expect(workspaceWords(may)).toBe(
    "Claude can also read all public channels and their tickets, comment on this ticket, create up to 10 tickets and suggest up to 10 changes to other tickets.",
  );
  expect(workspaceWords({ ...may, workspaceChannel: "payments" })).toBe(
    "Claude can also read #payments, all public channels and their tickets, comment on this ticket, create up to 10 tickets and suggest up to 10 changes to other tickets.",
  );
});

test("a run waits when someone changed the text", () => {
  expect(
    runWords({ ...run, textChanged: true }, agent, "PAY-1", "me", []),
  ).toContain("The ticket changed since Ana said yes. Stop this run");
  expect(
    runWords({ ...run, computerChanged: true }, agent, "PAY-1", "me", []),
  ).toBe(
    "Claude moved to another computer since Ana said yes. Stop this run. The ticket goes back to Backlog. Move it to Todo to start again.",
  );
});

test("changed comments explain how to restart a waiting run", () => {
  expect(
    runWords({ ...run, commentsGone: true }, agent, "PAY-1", "me", []),
  ).toContain(
    "Stop this run. The ticket goes back to Backlog. Move it to Todo to start again.",
  );
});

test("a paused run says whose turn it is", () => {
  const question = {
    kind: "question" as const,
    number: 1,
    text: "Which one?",
    choices: [],
    askedAt: "2026-12-25T10:00:00Z",
  };
  const answer = {
    text: "Old",
    author: "Bo",
    answeredAt: "2026-12-25T11:00:00Z",
  };
  const words = (more: Partial<Run>, status: Agent["status"] = "online") =>
    runWords(
      { ...run, state: "paused", question, ...more },
      { ...agent, status },
      "PAY-1",
      "me",
      [],
    );
  expect(words({})).toContain("waiting for an answer");
  const answered = { question: { ...question, answer } };
  expect(words(answered)).toBe("It goes on in a moment.");
  expect(words(answered, "offline")).toContain("when Laptop is online");
  expect(words({ ...answered, holdReason: "copy-changed" })).toContain(
    "changes that aren't in a commit",
  );
});

test("a program on the computer isn't called a connected tool", () => {
  const tool = (name: string, program?: boolean) => ({
    toolId: name,
    name,
    takenAway: false,
    program,
  });
  const words = (...tools: ReturnType<typeof tool>[]) =>
    toolWords({ parts: [], leftOut: 0, tools });
  expect(words()).toBe("");
  expect(words(tool("Sentry"))).toBe(
    "It can use the connected tool Sentry, as far as their owners allow it.",
  );
  expect(words(tool("Notes", true))).toBe(
    "It can use the program Notes on your computer, with all your rights.",
  );
  expect(words(tool("Sentry"), tool("Notes", true))).toContain(
    "allow it. It can use the program Notes",
  );
  const ended = { ...tool("Sentry"), needsOwner: true };
  expect(words(ended)).toBe(
    "Sentry doesn't work until an owner of the workspace puts it right under Connected tools. The agent works without it.",
  );
});

test("a stopped run names the person, and nobody if only the computer stopped it", () => {
  const stopped = { ...run, state: "stopped", reason: "person" } as Run;
  const words = (one: Run) => runWords(one, agent, "APP-12", "me", []);
  expect(words({ ...stopped, stoppedBy: "Bo" })).toBe("Bo stopped it.");
  expect(words(stopped)).toMatch(/^Its computer stopped it\./);
});

test("a run that waits until another year shows the year", () => {
  const paused = { ...run, pausedUntil: "2099-06-01T12:00:00Z" };
  vi.useFakeTimers({ now: new Date(2026, 5, 1) });
  try {
    const year = new Intl.DateTimeFormat(undefined, { year: "numeric" });
    expect(runWords(paused, agent, "PAY-1", "me", [])).toContain(
      year.format(new Date(paused.pausedUntil)),
    );
  } finally {
    vi.useRealTimers();
  }
});

test("a run on a computer that is away says so, and when it ends", () => {
  const works = { ...run, state: "working", computerName: "Laptop" } as Run;
  const words = (one: Run, status: Agent["status"], on = "Laptop") =>
    runWords(one, { ...agent, status, computerName: on }, "APP-12", "me", []);
  expect(words(works, "online")).toBe("It works on this ticket now.");
  expect(words(works, "offline")).toMatch(
    /^Laptop can't be reached.*6 minutes/,
  );
  expect(words(works, "needs_computer")).toMatch(/^Laptop can't be reached/);
  expect(words({ ...works, stopping: true }, "offline")).toMatch(
    /^It was asked to stop, but Laptop/,
  );
  // The agent has moved. This says nothing about the computer where it still works.
  expect(words(works, "offline", "Desk")).toBe("It works on this ticket now.");
});

test("a run whose computer is gone says where the work is", () => {
  const works = { ...run, state: "working", computerName: "Laptop" } as Run;
  const words = (one: Run, status: Agent["status"]) =>
    runWords(one, { ...agent, status }, "APP-12", "me", []);
  const out = { ...works, reason: "computer-gone" };
  expect(words({ ...out, stopping: true }, "needs_computer")).toMatch(
    /because Laptop was disconnected\. This run ends after about 6 minutes/,
  );
  expect(words({ ...out, state: "interrupted" }, "needs_computer")).toMatch(
    /because Laptop was disconnected\. .* still there.*workngn-runner copies$/,
  );

  const lost = { ...works, state: "interrupted", reason: "connection-lost" };
  expect(words(lost as Run, "offline")).toMatch(
    /still there\. It shows here when Laptop is back/,
  );
  // Back again, or with its work on the page, nothing has to be found any more.
  const short = "The connection to its computer was gone for too long.";
  expect(words(lost as Run, "online")).toBe(short);
  const work = { branch: "agent/APP-12-1" } as Run["work"];
  expect(words({ ...lost, work } as Run, "offline")).toBe(short);
});

test("after its agent was archived, a run says how another one can take over", () => {
  const over = { ...run, state: "interrupted" } as Run;
  const gone = { ...agent, archived: true };
  expect(leftBehind(over, gone, "in_progress", "me")).toBe(
    " Claude is archived. To go on with another agent, choose it as the assignee and move the ticket to Todo.",
  );
  expect(
    leftBehind(
      { ...over, reason: "agent-archived" },
      gone,
      "in_progress",
      "me",
    ),
  ).toMatch(/^ To go on with/); // the reason has just said it
  expect(leftBehind(over, agent, "in_progress", agent.ownerId)).toBe("");
  expect(leftBehind(over, gone, "done", "me")).toBe("");
  expect(
    leftBehind({ ...over, state: "finished" }, gone, "in_progress", "me"),
  ).toBe("");
});

test("after somebody lost an agent, the run says why it stopped and who can go on", () => {
  const lost = { ...agent, users: [] } as Agent;
  const over = { ...run, state: "stopped", reason: "no-right" } as Run;
  const words = (one: Agent, me: string) =>
    runWords(over, one, "APP-12", me, []);
  expect(words(lost, "p")).toBe(
    "It was stopped, because you may no longer use Claude.",
  );
  expect(words(lost, "cem")).toBe(
    "It was stopped, because Ana may no longer use Claude.",
  );
  expect(words(agent, "p")).toContain("or its owner can't see the ticket");
  expect(leftBehind(over, lost, "in_progress", "p")).toBe(
    " Bo can let it continue or start again. To go on without it, choose somebody else as the assignee.",
  );
  expect(leftBehind(over, lost, "in_progress", "bo")).toBe("");
});

test("a changed ticket says how to tell the agent until the run ends", () => {
  const words = (state: Run["state"], textChanged: boolean) =>
    runWords({ ...run, state, textChanged }, agent, "PAY-1", "me", []);
  const notice =
    "The ticket changed since Claude started, and Claude doesn't know that. To tell it, write in the thread and choose “Send to Claude” there.";
  for (const state of ["working", "paused"] as const) {
    expect(words(state, true)).toBe(`${words(state, false)} ${notice}`);
  }
  expect(words("finished", true)).toBe("It says that it has finished.");
});

test("a stopped run that never began needs a new yes in Todo", () => {
  const lost = { ...agent, users: [] } as Agent;
  const over = { ...run, state: "stopped", reason: "no-right" } as Run;
  expect(leftBehind(over, lost, "todo", "p")).toContain(
    "Bo can move the ticket to Backlog and then to Todo",
  );
  expect(leftBehind(over, lost, "todo", "bo")).toContain(
    "Move the ticket to Backlog and then to Todo",
  );
});

test("only the last blocker warns about a run that can start by itself", () => {
  const waiting = { ...run, blockedBy: { tickets: ["PAY-1"], unseen: false } };
  expect(releaseWords(waiting, "PAY-1", "PAY-2")).toContain(
    "Claude can start by itself on PAY-2",
  );
  expect(releaseWords(waiting, "PAY-3", "PAY-2")).toBe("");
  const words = (changes: Partial<Run>) =>
    releaseWords({ ...waiting, ...changes }, "PAY-1", "PAY-2");
  expect(words({ textChanged: true })).toBe("");
  expect(words({ state: "working" })).toBe("");
  expect(words({ state: "stopped", reason: "no-right" })).toBe("");
  expect(words({ blockedBy: { tickets: ["PAY-1"], unseen: true } })).toBe("");
  expect(
    words({ blockedBy: { tickets: ["PAY-1", "PAY-3"], unseen: false } }),
  ).toBe("");
});

test("a missing folder tells the starter who can approve it again", () => {
  expect(
    runWords(
      { ...run, state: "failed", reason: "no-folder" },
      agent,
      "APP-1",
      "p",
      [],
    ),
  ).toContain(
    "The computer's owner can check the project's folder and approve it again. Then retry.",
  );
});

test("a missing run tool tells the owner what to do and others whose computer it is", () => {
  const online = { ...agent, computerId: "c", status: "online" } as Agent;
  const computers = [
    {
      id: "c",
      tools: {
        git: "ready",
        checkedAt: run.createdAt,
        tools: [
          { tool: "claude", state: "missing", version: "" },
          { tool: "codex", state: "ready", version: "1" },
        ],
      },
    },
  ] as Computer[];
  expect(runWords(run, online, "PAY-1", "bo", computers)).toBe(
    "We didn't find Claude Code on your computer Laptop. It starts by itself when Claude Code is ready.",
  );
  expect(runWords(run, online, "PAY-1", "p", computers)).toBe(
    "We didn't find Claude Code on Bo's computer Laptop. It starts by itself when Claude Code is ready.",
  );
  expect(waitsBecause(run, online, computers)).toBe(
    "because Claude Code is missing on Laptop",
  );
  const queued = { ...run, tool: "codex" } as Run;
  expect(waitsBecause(queued, online, computers)).toBe(
    "for its turn on Laptop",
  );
  expect(runWords(queued, online, "PAY-1", "bo", computers)).toBe(
    "It waits for its turn on Laptop. Agents there work one after another, and what was started first comes first.",
  );
});

test("only a ticket number can become a Codex sign-in command", () => {
  expect(codexCommand("PAY-1", undefined)).toBe(
    "workngn-runner codex-sign-in PAY-1",
  );
  expect(codexCommand("X2-123", { channel: "beta" })).toBe(
    "workngn-runner-beta codex-sign-in X2-123",
  );
  for (const name of ["this ticket", "PAY-1 --cancel", "PAY-1\n", "PAY-0"]) {
    expect(codexCommand(name, undefined)).toBe("");
  }
});

test("a new Codex sign-in requires a fresh start without displaying provider details", () => {
  const words = endReason("signed-out", "private", "Codex");
  expect(words).toContain("Retry");
  expect(words).not.toContain("private");
  expect(endReason("signed-out", "private", "Claude Code")).toBe(
    "Claude Code isn't signed in on that computer.",
  );
});
