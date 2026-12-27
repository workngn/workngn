import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test } from "vitest";
import { mayAccept, mayContinue, turnWords } from "./accept";
import type { Agent } from "./agents";
import { lookOf } from "./questions";
import { RunQuestion } from "./RunQuestion";
import { dateRuns } from "./runTime";
import type { Run, Tickets, Work } from "./tickets";

const owner = { id: "bo", name: "Bo" };
const starter = { id: "ana", name: "Ana" };
const agent: Agent = {
  id: "a",
  name: "Rex",
  ownerId: owner.id,
  ownerName: owner.name,
  users: [starter],
  computerName: "Desk",
  computerId: "desk",
  status: "online",
  lastSeenAt: "2025-01-01T10:00:00Z",
  archived: false,
  instructions: "",
  tool: "claude",
  model: "",
  level: "",
};
const work: Work = {
  saved: true,
  files: 2,
  branch: "topic",
  folder: "copy",
  commit: "abc",
  hidden: 0,
  leftOut: [],
  hooks: [],
  unclear: [],
};
const command = {
  kind: "command",
  number: 1,
  text: "npm test",
  reason: "Check the fix",
  choices: [] as string[],
  askedAt: "2025-01-01T10:00:00Z",
  forRunAllowed: true,
} as const;
const run: Run = {
  id: "r",
  state: "paused",
  number: 3,
  agent,
  starter,
  computerOwner: owner,
  computerName: "Desk",
  question: command,
  work,
  createdAt: command.askedAt,
  stopping: false,
  needsFolder: false,
  computerChanged: false,
  textChanged: false,
  model: "",
  level: "",
  reason: "",
  detail: "",
};

function show(one: Run, accountId = owner.id) {
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(RunQuestion, {
        accountId,
        agents: [agent],
        run: one,
        api: {} as Tickets,
        address: "/ticket",
        onChange: () => {},
      }),
    ),
  );
}

test("an expired command needs no decision even before the server reports it", () => {
  const expired = {
    ...run,
    question: { ...command, until: "2025-01-01T10:30:00Z" },
  };
  dateRuns(
    [expired],
    new Response("", { headers: { Date: "Wed, 01 Jan 2025 10:30:00 GMT" } }),
  );
  expect(lookOf(expired, [agent], owner.id)).toBe("waiting");
  const html = show(expired);
  expect(html).toContain("the command is refused");
  expect(html).not.toContain("Allow once");
});

test("the starter sees the command and who gave the reason without getting a vote", () => {
  const html = show(run, starter.id);
  expect(html).toContain(command.text);
  expect(html).toContain("Why, says Rex");
  expect(html).toContain(command.reason);
  expect(html).not.toMatch(/Allow once|Allow for this run|Refuse/);
});

test("before approval the owner can inspect files that the command might start", () => {
  const html = show({ ...run, question: { ...command, filesChanged: 2 } });
  expect(html).toContain("2 files");
  expect(html).toContain('href="/ticket/changes/3"');
  expect(html).toContain("Allow once");
});

test("unsaved changes still get a warning without a broken review link", () => {
  const html = show({
    ...run,
    work: { ...work, saved: false },
    question: { ...command, filesChanged: 1 },
  });
  expect(html).toContain("1 file");
  expect(html).not.toContain("See the changes");
});

test("an ordinary answer warns about passwords and grants no approval", () => {
  const html = show({
    ...run,
    question: { ...command, kind: "question", text: "Which tests?" },
  });
  expect(html).toContain("passwords");
  expect(html).toContain("permit any command");
  expect(html).not.toContain("Allow once");
});

test("a move leaves the saved result on the old computer available for acceptance", () => {
  const moved = [{ ...agent, computerName: "Laptop" }];
  const result = { ...run, state: "finished" as const };
  expect(mayAccept(result, true, "in_review", moved, starter.id)).toBe(true);
  expect(turnWords(result, "in_review", moved, starter.id)).toContain(
    "The work is on Desk",
  );
});

test("an unfinished save prevents acceptance even when the run finished", () => {
  const result = {
    ...run,
    state: "finished" as const,
    work: { ...work, saved: false },
  };
  expect(mayAccept(result, true, "in_review", [agent], owner.id)).toBe(false);
});

test("a follow-up with unsaved work cannot fall back to the earlier copy", () => {
  const stopped = { ...run, state: "stopped" as const, continues: 2 };
  const canResume = (one: Run) =>
    mayContinue(one, true, "in_progress", [agent], starter.id);
  expect(canResume({ ...stopped, work: undefined })).toBe(true);
  const unsaved = { ...stopped, work: { ...work, saved: false } };
  expect(canResume(unsaved)).toBe(false);
});
