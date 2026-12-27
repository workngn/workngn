import { expect, test } from "vitest";
import {
  decidersWords,
  mayContinue,
  mergeWords,
  newestOf,
  nextOf,
  resultOf,
  turnWords,
  waitsForDecision,
  whereWords,
} from "./accept";
import type { Agent } from "./agents";
import examples from "./mergeExamples.json";
import type { Run } from "./tickets";

const run = {
  state: "finished",
  computerName: "Sams-MacBook",
  computerOwner: { id: "sam", name: "Sam" },
  work: { saved: true, files: 2, branch: "agent/APP-12-1" },
} as Run;
const accepted = {
  person: { id: "ana", name: "Ana" },
  commit: "3f2a91c0aa".repeat(4),
  acceptedAt: "2026-12-25T10:00:00Z",
};

test("only a finished and saved run of a ticket in review waits for a decision", () => {
  expect(waitsForDecision(run, "in_review")).toBe(true);
  expect(waitsForDecision(run, "todo")).toBe(false);
  expect(waitsForDecision({ ...run, state: "failed" }, "in_review")).toBe(
    false,
  );
  expect(waitsForDecision({ ...run, work: undefined }, "in_review")).toBe(
    false,
  );
  expect(waitsForDecision({ ...run, accepted }, "in_review")).toBe(false);
});

test("someone who can't decide learns who can", () => {
  const agent = { ownerName: "Sam", users: [], archived: false } as unknown;
  const words = (more: object) =>
    decidersWords({ ...(agent as Agent), ...more });
  expect(words({})).toBe("Sam can accept this result or send it back.");
  expect(words({ users: [{ id: "a", name: "Ana" }] })).toBe(
    "Sam and Ana can accept this result or send it back.",
  );
  expect(words({ archived: true })).toContain("Only people who may use");
});

test("the ticket says whose turn it is while a result waits", () => {
  const agent = { id: "c", ownerId: "sam", ownerName: "Sam", users: [] };
  const agents = [agent as unknown as Agent];
  const waits = { ...run, agent: { id: "c", name: "Claude" } } as Run;
  const words = (one: Run, me: string) =>
    turnWords(one, "in_review", agents, me);
  expect(words(waits, "sam")).toContain("It's your turn");
  expect(words(waits, "ana")).toBe(
    " Sam can accept this result or send it back.",
  );
  expect(words({ ...waits, accepted }, "sam")).toBe("");
  // Without changes, the buttons are on the ticket itself.
  const work = { saved: true, files: 0 } as Run["work"];
  expect(words({ ...waits, work }, "sam")).toBe("");
  expect(turnWords(waits, "done", agents, "sam")).toBe("");
});

test("only the computer's owner is told to do the last step", () => {
  const done = { ...run, accepted };
  expect(whereWords(done, "ana")).toBe(
    "The work is on Sams-MacBook, on the branch agent/APP-12-1, commit 3f2a91c. Only Sam can merge it, in the project's folder there:",
  );
  expect(whereWords(done, "sam")).toContain("To merge it, do this");
});

test("a run that didn't finish can go on, if its work is there", () => {
  const agent = { id: "claude", ownerId: "sam", users: [], archived: false };
  const agents = [agent as unknown as Agent];
  const failed = { ...run, agent, state: "failed" } as unknown as Run;
  const may = (one: Run, status: "in_progress" | "todo" = "in_progress") =>
    mayContinue(one, true, status, agents, "sam");
  expect(may(failed)).toBe(true);
  expect(may(failed, "todo")).toBe(false);
  expect(may({ ...failed, state: "finished" })).toBe(false);
  expect(may({ ...failed, work: undefined })).toBe(false);
  // It never got to work, so it still goes on from the run before it.
  expect(may({ ...failed, work: undefined, continues: 1 })).toBe(true);
  expect(mayContinue(failed, false, "in_progress", agents, "sam")).toBe(false);
  expect(mayContinue(failed, true, "in_progress", agents, "bo")).toBe(false);
});

test("a run that no computer took leaves the one before it as it was", () => {
  const at = "2026-12-25T10:00:00Z";
  const run = (number: number, more: Partial<Run>) =>
    ({ number, createdAt: at, ...more }) as Run;
  const first = run(1, { takenAt: at, endedAt: at });
  const never = run(2, { endedAt: at, continues: 1 });
  expect(newestOf([never, first])).toBe(first);
  expect(nextOf(first, [never, first])).toBeUndefined();
  const waiting = run(2, { continues: 1 });
  expect(newestOf([waiting, first])).toBe(waiting);
  expect(nextOf(first, [waiting, first])).toBe(waiting);
  const again = run(3, { takenAt: at, continues: 1 });
  expect(nextOf(first, [again, never, first])).toBe(again);
  expect(newestOf([never])).toBe(never);
});

test("an earlier result counts again when the runs after it ended without one", () => {
  const endedAt = "2026-12-25T10:00:00Z";
  const run = (number: number, state: Run["state"], more: Partial<Run> = {}) =>
    ({ number, state, takenAt: endedAt, endedAt, ...more }) as Run;
  const first = run(1, "finished");
  const failed = run(2, "failed", { continues: 1 });
  expect(resultOf([first])).toBe(first);
  expect(resultOf([run(3, "stopped"), failed, first])).toBe(first);
  const works = run(3, "working", { endedAt: undefined });
  expect(resultOf([works, failed, first])).toBeUndefined();
  const second = run(3, "finished");
  expect(resultOf([second, failed, first])).toBe(second);
  expect(resultOf([failed])).toBeUndefined();
});

test("both commands use the accepted commit even if the branch has moved", () => {
  const commit = "a".repeat(64);
  const done = {
    ...run,
    work: { ...run.work, commit: "b".repeat(64) },
    accepted: { ...accepted, commit },
  } as Run;
  expect(mergeWords(done, false)).toEqual({
    merge: `git merge ${commit}`,
    push: `git push origin ${commit}:refs/heads/agent/APP-12-1`,
  });
  expect(mergeWords(done, true)).toEqual({
    merge: `git merge ${commit}`,
    push: `git push origin ${commit}:refs/heads/agent/APP-12-1-accepted`,
  });
});

test.each(["", "3f2a91c", "HEAD", "g".repeat(40), "a".repeat(41)])(
  "no commands without a full accepted commit (%s)",
  (commit) => {
    const done = {
      ...run,
      work: { ...run.work, commit: accepted.commit },
      accepted: { ...accepted, commit },
    } as Run;
    expect(mergeWords(done, false)).toBeUndefined();
    expect(mergeWords(done, true)).toBeUndefined();
  },
);

test.each(Object.values(examples))(
  "terminal commands for $branch, went on: $wentOn",
  (example) => {
    const done = {
      ...run,
      work: { ...run.work, branch: example.branch },
      accepted,
    } as Run;
    expect(mergeWords(done, example.wentOn)).toEqual({
      merge: example.merge.replaceAll("COMMIT", accepted.commit),
      push: example.push.replaceAll("COMMIT", accepted.commit),
    });
  },
);
