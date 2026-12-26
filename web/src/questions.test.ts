import { expect, test, vi } from "vitest";
import type { Agent } from "./agents";
import type { RunQuestion } from "./asking";
import type { Message } from "./messages";
import {
  answerFrom,
  decidedWords,
  isAbout,
  lookOf,
  openQuestion,
  pausedWords,
  timeLeft,
  whoDecides,
} from "./questions";
import type { Run } from "./tickets";

const question: RunQuestion = {
  number: 1,
  kind: "question",
  text: "Which one?",
  choices: [],
  askedAt: "2026-12-25T10:00:00Z",
};
const ana = { id: "ana", name: "Ana" };
const answer = {
  author: "Ana",
  text: "Yes",
  answeredAt: "2026-12-25T10:05:00Z",
};
const run = (more: Partial<RunQuestion> = {}, rest: Partial<Run> = {}) =>
  ({
    state: "paused",
    computerName: "Sams-MacBook",
    computerOwner: { id: "sam", name: "Sam" },
    question: { ...question, ...more },
    ...rest,
  }) as Run;

test("a run needs somebody until its question has an answer", () => {
  expect(openQuestion(run())?.number).toBe(1);
  const claude = {
    id: "claude",
    ownerId: "ana",
    users: [{ id: "bo" }],
  } as Agent;
  const look = (one: Run, me = "ana") =>
    lookOf({ ...one, agent: { id: "claude", name: "Claude" } }, [claude], me);
  expect(look(run())).toBe("needs-you");
  expect(look(run(), "bo")).toBe("needs-you");
  expect(look(run(), "sam")).toBe("waiting"); // Sam can't use this agent
  expect(look(run({ kind: "command" }))).toBe("waiting"); // it's Sam's computer
  expect(look(run({ kind: "command" }), "sam")).toBe("needs-you");
  expect(look(run({ kind: "action" }))).toBe("waiting");
  expect(look(run({ kind: "action" }), "sam")).toBe("needs-you");
  expect(openQuestion(run({ answer }))).toBeUndefined();
  expect(look(run({ answer }))).toBe("waiting");
  expect(openQuestion(run({}, { state: "stopped" }))).toBeUndefined();
});

test("a run that goes on by itself waits for nobody", () => {
  const goesOn = run({}, { question: undefined });
  expect(lookOf(goesOn, [], "ana")).toBe("waiting");
  expect(pausedWords(goesOn, undefined, "me")).toBe("It goes on in a moment.");
});

test("an answered run says what it waits for", () => {
  const offline = { status: "offline" } as Agent;
  expect(pausedWords(run({ answer }), offline, "me")).toBe(
    "It goes on when Sams-MacBook is online.",
  );
  const held = { holdReason: "copy-changed" };
  expect(pausedWords(run({ answer }, held), undefined, "me")).toBe(
    "It can't go on yet, because its copy has changes that aren't in a commit, or another branch is open there. The program on its computer says what to do. It tries again every few minutes.",
  );
  const later = { pausedUntil: "2027-06-01T12:00:00Z" };
  expect(pausedWords(run({ answer }, later), undefined, "me")).toMatch(
    /^The maximum cost of this run would put Sams-MacBook over its cost limit for today, so it goes on after ./,
  );
});

test("after a decision, one line says who decided what", () => {
  const words = (more: Partial<RunQuestion>, mine = false) => {
    const line = decidedWords({ ...question, ...more }, mine);
    return line && `${line.who}: ${line.what}`;
  };
  const chosen = { ...answer, author: "Bo", chosenBy: "Ana" };
  expect(words({})).toBeUndefined();
  expect(words({ answer })).toBe("Ana answered: Yes");
  expect(words({ answer }, true)).toBe("You answered: Yes");
  expect(words({ answer: chosen })).toBe(
    "Ana answered with a reply by Bo: Yes",
  );
  expect(words({ answer: { ...chosen, text: "", gone: "deleted" } })).toBe(
    "Ana answered with a reply by Bo: That reply was deleted later.",
  );
  const command = (more: object, mine = false) =>
    words(
      { kind: "command", text: "make", answer: { ...answer, ...more } },
      mine,
    );
  expect(command({ decision: "once" }, true)).toBe("You allowed: make");
  expect(command({ decision: "run" })).toBe("Ana allowed for this run: make");
  expect(command({ decision: "refused" })).toBe("Ana refused: make");
  expect(command({ decision: "refused", author: "" })).toBe(
    "Nobody decided in time, so this was refused: make",
  );
});

test("the question stands below the newest line about it, not below older ones", () => {
  const line = (time: string, number = 1) =>
    ({ sentAt: `2026-12-25T${time}Z`, run: { number } }) as Message;
  const asking = run({}, { number: 1 });
  expect(isAbout(line("10:00:01"), asking)).toBe(true);
  expect(isAbout(line("09:00:00"), asking)).toBe(false);
  expect(isAbout(line("10:00:01", 2), asking)).toBe(false);
});

test("the time left never says 0 minutes", () => {
  const now = Date.parse("2026-12-25T10:00:00Z");
  const at = (time: string) => timeLeft(`2026-12-25T${time}Z`, now);
  expect(at("10:28:00")).toBe("28 min left");
  expect(at("10:00:20")).toBe("Less than 1 min left");
  expect(at("10:00:00")).toBe("Time is over");
});

test("only the computer's owner decides about a command, and users of the agent answer", () => {
  const agent = { ownerName: "Sam", users: [ana], archived: false } as unknown;
  expect(whoDecides(run(), agent as Agent)).toBe("Sam and Ana can answer.");
  expect(whoDecides(run({ kind: "command" }), agent as Agent)).toBe(
    "Only Sam can decide this.",
  );
});

test("an answer is the choice, the text, or both", () => {
  expect(answerFrom("The older one", " ")).toBe("The older one");
  expect(answerFrom("", " None ")).toBe("None");
  expect(answerFrom("The older one", "But ask Bo")).toBe(
    "The older one\nBut ask Bo",
  );
});

test("a question from another year shows the year", () => {
  vi.useFakeTimers({ now: new Date(2026, 5, 1) });
  try {
    const askedAt = "2001-06-01T12:00:00Z";
    const year = new Intl.DateTimeFormat(undefined, { year: "numeric" });
    expect(pausedWords(run({ askedAt }), undefined, "me")).toContain(
      year.format(new Date(askedAt)),
    );
  } finally {
    vi.useRealTimers();
  }
});
