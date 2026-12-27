import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import type { Live } from "./live";
import { RunDecision } from "./RunDecision";
import { runTime } from "./runTime";
import { TicketRuns } from "./TicketRuns";
import type { Run, Ticket, Tickets } from "./tickets";

const answer = vi.hoisted(() => vi.fn((): unknown[] => []));
vi.mock("./useAnswer", () => ({ useAnswer: answer }));

const at = "2026-10-01T10:00:00Z";
const owner = { id: "owner", name: "Bo" };
const starter = { id: "starter", name: "Ana" };
const agent: Agent = {
  id: "a",
  name: "Rex",
  ownerId: owner.id,
  ownerName: owner.name,
  users: [starter, { id: "user", name: "Sam" }],
  computerName: "Desk",
  computerId: "desk",
  status: "online",
  lastSeenAt: at,
  archived: false,
  instructions: "",
  model: "",
  level: "",
  tool: "claude",
};
const work = {
  saved: true,
  files: 1,
  folder: "copy",
  branch: "topic",
  commit: "abc",
  hidden: 0,
  hooks: [],
  unclear: [],
  leftOut: [],
};
const question = {
  number: 1,
  askedAt: at,
  choices: [],
  text: "Which one?",
  kind: "question" as const,
};
const paused = `It has been waiting for an answer since ${runTime(at)}. Meanwhile, nothing runs.`;
const names = "Bo, Ana and Sam";
const stop = "Stop Rex";
const retry = "Retry with Rex";
const again = "Continue with Rex";
const accept = "Accept result";
const back = "Send back to Rex";
const finish = "It says that it has finished.";
const fail = "It reached the time limit.";
const reader = `${names} can let it continue or start again.`;

// Features 7 and 8. Each cell gives the turn (empty when nobody needs a hint)
// and all run actions, including those below the changes with an unsent comment.
type Cell = [turn: string, ...buttons: string[]];
type Roles = [starter: Cell, owner: Cell, user: Cell, reader: Cell];
const byAccess = (mine: Cell, theirs: Cell): Roles => [
  mine,
  mine,
  mine,
  theirs,
];
const active = byAccess(["", stop], [`${names} can stop this run.`]);
const recovery = byAccess(["", retry, again], [reader]);
const command: Cell = ["Only Bo can decide this.", stop];
const closed = byAccess([""], [""]);
const rows: {
  state: Run["state"];
  label: string;
  sentence: string;
  people: Roles;
  question?: Run["question"];
  reason?: string;
  status?: Ticket["status"];
  when?: "earlier" | "archived agent" | "moved" | "away" | "archived channel";
}[] = [
  {
    state: "waiting",
    label: "Waiting",
    sentence: "It waits for its turn on Desk.",
    people: active,
  },
  {
    state: "waiting",
    label: "Waiting",
    when: "moved",
    sentence: "Rex moved to another computer since Ana said yes.",
    people: byAccess(
      ["Stop this run.", stop],
      [`${names} can stop this run and start again.`],
    ),
  },
  {
    state: "working",
    label: "Working",
    sentence: "It works on this ticket now.",
    people: active,
  },
  {
    state: "paused",
    label: "Needs you",
    question,
    sentence: paused,
    people: byAccess(["", stop, "Answer Rex"], [`${names} can answer.`]),
  },
  {
    state: "paused",
    label: "Needs you",
    question: {
      ...question,
      kind: "command",
      text: "make test",
      forRunAllowed: true,
    },
    sentence: paused,
    people: [
      command,
      ["", stop, "Allow once", "Allow for this run", "Refuse"],
      command,
      ["Only Bo can decide this."],
    ],
  },
  {
    state: "finished",
    label: "Finished",
    sentence: finish,
    people: byAccess(
      [
        "It's your turn: read the changes, then accept this result or send it back.",
        accept,
        back,
      ],
      [`${names} can accept this result or send it back.`],
    ),
  },
  {
    state: "failed",
    label: "Failed",
    reason: "time-limit",
    sentence: fail,
    people: recovery,
  },
  {
    state: "failed",
    label: "Failed",
    when: "archived agent",
    reason: "time-limit",
    sentence: fail,
    people: byAccess(["Rex is archived."], ["Rex is archived."]),
  },
  {
    state: "failed",
    label: "Failed",
    reason: "branch-gone",
    sentence:
      "It can't continue, because the branch with the earlier work is gone from its computer. Retry starts from the beginning.",
    people: byAccess(["", retry], [`${names} can start again.`]),
  },
  {
    state: "stopped",
    label: "Stopped",
    reason: "person",
    sentence: "Ana stopped it.",
    people: recovery,
  },
  {
    state: "interrupted",
    label: "Interrupted",
    reason: "connection-lost",
    sentence: "The connection to its computer was gone for too long.",
    people: recovery,
  },
  {
    state: "interrupted",
    label: "Interrupted",
    reason: "computer-gone",
    when: "moved",
    sentence: "It was interrupted, because its computer was disconnected.",
    people: byAccess(
      ["The work is on Desk.", retry],
      [`${names} can start again.`],
    ),
  },
  {
    state: "finished",
    label: "Finished",
    when: "earlier",
    sentence: finish,
    people: byAccess(["Only the newest result"], ["Only the newest result"]),
  },
  {
    state: "finished",
    label: "Finished",
    when: "archived agent",
    sentence: finish,
    people: byAccess(["Rex is archived."], ["Rex is archived."]),
  },
  {
    state: "failed",
    label: "Failed",
    reason: "time-limit",
    when: "moved",
    sentence: fail,
    people: byAccess(
      ["The work is on Desk.", retry],
      [`${names} can start again.`],
    ),
  },
  {
    state: "finished",
    label: "Finished",
    when: "moved",
    sentence: finish,
    people: byAccess(
      ["The work is on Desk.", accept],
      [`${names} can accept this result.`],
    ),
  },
  {
    state: "working",
    label: "Working",
    when: "away",
    sentence:
      "Desk can't be reached, so nobody knows whether Rex still works. If that lasts for about 6 minutes, this run ends. What it has done for APP-1 until then stays on Desk.",
    people: active,
  },
  {
    state: "finished",
    label: "Finished",
    status: "done",
    sentence: finish,
    people: closed,
  },
  {
    state: "failed",
    label: "Failed",
    reason: "time-limit",
    status: "done",
    sentence: fail,
    people: closed,
  },
  {
    state: "failed",
    label: "Failed",
    reason: "time-limit",
    when: "archived channel",
    sentence: fail,
    people: closed,
  },
  {
    state: "finished",
    label: "Finished",
    when: "archived channel",
    sentence: finish,
    people: closed,
  },
  {
    state: "paused",
    label: "Waiting",
    question,
    when: "archived channel",
    sentence: paused,
    people: byAccess(
      ["Nobody can answer while", stop],
      ["Nobody can answer while"],
    ),
  },
];

const plain = (html: string) =>
  html
    .split(/<[^>]*>/)
    .join("")
    .replaceAll("&#x27;", "'")
    .replace(/\s+/g, " ")
    .trim();

for (const row of rows) {
  const { state, when, question, sentence } = row;
  const ended = !["working", "waiting", "paused"].includes(state);
  const status =
    row.status ??
    (state === "waiting"
      ? "todo"
      : state === "finished"
        ? "in_review"
        : "in_progress");
  const run: Run = {
    id: "r",
    agent,
    starter,
    number: 1,
    state,
    question,
    createdAt: at,
    model: "",
    level: "",
    reason: row.reason ?? "",
    detail: "",
    stopping: false,
    textChanged: false,
    computerChanged: state === "waiting" && when === "moved",
    needsFolder: false,
    ...(state === "waiting"
      ? {}
      : { takenAt: at, computerName: "Desk", computerOwner: owner }),
    ...(ended ? { endedAt: at, work } : {}),
    stoppedBy: state === "stopped" ? "Ana" : undefined,
  };
  const earlier = when === "earlier";
  const runs = earlier ? [{ ...run, id: "new", number: 2 }, run] : [run];
  const agents: Agent[] = [
    {
      ...agent,
      archived: when === "archived agent",
      computerName: when === "moved" ? "Laptop" : "Desk",
      status: when === "away" ? "offline" : "online",
    },
  ];
  const roles = ["starter", "owner", "user", "reader"];
  for (const [index, [turn, ...buttons]] of row.people.entries()) {
    const accountId = roles[index] ?? "";
    const situation =
      when ?? question?.kind ?? row.status ?? row.reason ?? status;
    test(`${state} ${situation} for ${accountId}`, () => {
      answer.mockReturnValueOnce([{ ok: true, runs }]);
      const props = {
        status,
        assignee: agents[0]?.id,
        agents,
        accountId,
        readOnly: when === "archived channel",
        ticketId: "t",
        address: "/t",
        name: "APP-1",
        api: {} as Tickets,
      };
      const html = renderToStaticMarkup(
        createElement(
          MemoryRouter,
          { initialEntries: ["/t#run-1"] },
          createElement(TicketRuns, {
            ...props,
            base: "/",
            projectId: "p",
            channelId: "c",
            home: "c",
            live: {} as Live,
            computers: [],
            retry:
              ended && status === "in_progress" && !props.readOnly
                ? async () => {
                    throw new Error("Rendering must not start a run.");
                  }
                : undefined,
          }),
        ),
      );
      // The link opens run 1 even when a newer result stands above it.
      const ticket = html.slice(html.lastIndexOf('class="w-run-head"'));
      const changes =
        state === "finished"
          ? renderToStaticMarkup(
              createElement(
                MemoryRouter,
                null,
                createElement(RunDecision, {
                  ...props,
                  run,
                  newest: !earlier,
                  latest: !earlier,
                  hasComments: true,
                  computers: [],
                  next: undefined,
                  know: [],
                  onChange: vi.fn(),
                }),
              ),
            )
          : "";
      const label =
        question &&
        !buttons.includes("Answer Rex") &&
        !buttons.includes("Allow once")
          ? "Waiting"
          : row.label;
      expect(plain(ticket)).toContain(`Run 1${label}`);
      expect(plain(ticket)).toContain(plain(sentence));
      const all: string = ticket + changes;
      if (turn) expect.soft(plain(all)).toContain(turn);
      else
        expect(plain(all)).not.toMatch(
          /It's your turn|can accept|can let it continue/,
        );
      const actions = Array.from(
        all.matchAll(/<button\b[^>]*>(.*?)<\/button>/gs),
        ([, body]) => plain(body ?? ""),
      ).filter((word) => word !== "Copy the branch");
      expect(actions).toEqual(buttons);
    });
  }
}
