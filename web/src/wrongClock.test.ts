import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { costWords } from "./costWords";
import { lookOf, pausedWords } from "./questions";
import { RunQuestion } from "./RunQuestion";
import { createTickets, type Run, type Tickets } from "./tickets";

const at = Date.UTC(2026, 5, 1, 12);
const minute = 60_000;
const stamp = (offset: number) => new Date(at + offset * minute).toISOString();
const owner = { id: "bo", name: "Bo" };
const run: Run = {
  id: "r",
  number: 1,
  createdAt: stamp(-5),
  takenAt: stamp(-5),
  agent: { id: "a", name: "Rex" },
  starter: owner,
  computerOwner: owner,
  state: "paused",
  stopping: false,
  needsFolder: false,
  computerChanged: false,
  textChanged: false,
  model: "",
  level: "",
  reason: "",
  detail: "",
  question: {
    number: 1,
    kind: "command",
    text: "make",
    choices: [],
    askedAt: stamp(0),
    until: stamp(15),
  },
};

afterEach(() => {
  vi.useRealTimers();
});

function card(one: Run) {
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(RunQuestion, {
        accountId: owner.id,
        agents: [],
        run: one,
        api: {} as Tickets,
        address: "/ticket",
        onChange: () => {},
      }),
    ),
  );
}

/** The runs as the page gets them, from a server whose clock is right. */
async function load(...runs: Run[]) {
  const api = createTickets(
    "http://test.local",
    "1",
    owner.id,
    vi.fn(),
    async () =>
      Response.json(
        { runs },
        { headers: { Date: new Date(at).toUTCString() } },
      ),
  );
  const result = await api.runs("t");
  if (!result.ok) throw new Error(result.message);
  return result.runs;
}

test.each([20, -60, 2880, -2880])(
  "a clock that is %i minutes wrong takes no decision away, and leaves none open",
  async (wrong) => {
    vi.useFakeTimers({ now: at + wrong * minute });
    const [one = run] = await load(run);
    expect(lookOf(one, [], owner.id)).toBe("needs-you");
    expect(pausedWords(one, undefined, owner.id)).toContain(
      "waiting for an answer",
    );
    expect(card(one)).toContain("Allow once");
    expect(card(one)).toContain("15 min left");
    vi.advanceTimersByTime(15 * minute);
    expect(lookOf(one, [], owner.id)).toBe("waiting");
    expect(pausedWords(one, undefined, owner.id)).toContain(
      "Nobody decided in time",
    );
    expect(card(one)).not.toContain("Allow once");
  },
);

test("without the server's time, the server decides whether it is too late", () => {
  vi.useFakeTimers({ now: at + 20 * minute });
  expect(lookOf(run, [], owner.id)).toBe("needs-you");
  expect(card(run)).toContain("Allow once");
  expect(card(run)).toMatch(/Until [^<]+. Without an answer/);
});

test("the time that an agent works follows the server, also when the clock is set right meanwhile", async () => {
  vi.useFakeTimers({ now: at + 2880 * minute });
  const [one = run] = await load({
    ...run,
    state: "working",
    workingSince: stamp(-5),
    workedSeconds: 60,
    question: undefined,
  });
  expect(costWords(one, new Date())).toBe("for 6 min");
  vi.setSystemTime(at - 60 * minute);
  vi.advanceTimersByTime(minute);
  expect(costWords(one, new Date())).toBe("for 7 min");
});
