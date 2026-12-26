import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { AgentUseSection } from "./AgentUse";
import { UseSection } from "./AIUse";
import type { AgentUse, AI, AIUse } from "./ai";
import type { Live } from "./live";

let answer: AIUse | AgentUse;
vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: true, ...answer }],
}));

function show(use: AIUse | AgentUse, owner = true) {
  answer = use;
  const section = "agents" in use ? AgentUseSection : UseSection;
  return renderToStaticMarkup(
    createElement(section, { owner, api: {} as AI, live: {} as Live }),
  );
}

/** As it stands in the page's HTML. */
const plain = (words: string) => words.replaceAll("'", "&#x27;");

const month = { month: "2026-11", months: ["2026-11"] };
const cutOff = {
  name: "Small",
  requests: 1,
  unsettled: 1,
  overcounted: 0,
  input: 0,
  output: 0,
  cost: 14_000_000,
};
const known = { ...cutOff, name: "Large", unsettled: 0, input: 12 };
const both = {
  ...known,
  name: "Service",
  requests: 2,
  unsettled: 1,
  cost: 28_000_000,
};
const help = {
  ...month,
  total: both,
  services: [both],
  models: [cutOff, known],
};

const run = {
  name: "Helper",
  runs: 1,
  seconds: 95,
  cost: 14_000_000,
  unknownCost: 0,
  input: 1200,
  cached: 800,
  output: 60,
  unknownTokens: 0,
};
function byAgent(total: typeof run) {
  return {
    ...month,
    total,
    agents: [{ ...total, owner: "Bo" }],
    models: [{ ...total, name: "Small" }],
    tools: [{ ...total, name: "claude" }],
  };
}
const agents = byAgent(run);

test("cut-off and impossible counts never look like zero or complete token counts", () => {
  const page = show(help);
  expect(page).not.toContain("0 tokens");
  expect(page).toContain("tokens not known");
  expect(page).toContain("at least 12 tokens");
  expect(page).toContain(plain("The tokens of 1 request aren't known."));
  expect(page).toContain("highest possible cost");
  const impossible = { ...cutOff, unsettled: 0, overcounted: 1 };
  expect(
    show({
      ...month,
      total: impossible,
      models: [impossible],
      services: [impossible],
    }),
  ).toContain("tokens not known");
  expect(show(help, false)).toContain(
    plain("The tokens of 1 request aren't known."),
  );
});

test("even the first month explains which work belongs to it", () => {
  for (const page of [show(help), show(agents)]) {
    expect(page).toContain("midnight in UTC");
  }
  expect(show(help)).toContain("in which it was sent");
  expect(show(agents)).toContain("in which it began");
  expect(show(agents)).toContain(plain("that's a new run"));
  expect(show(agents, false)).toContain("runs that you started");
});

test("each report explains the bill, limits and why rounded lines can differ", () => {
  for (const owner of [true, false]) {
    const ai = show(help, owner);
    const work = show(agents, owner);
    for (const page of [ai, work]) {
      expect(page).toContain("US dollars");
      expect(page).toContain("only that bill counts");
      expect(page).toContain("Amounts are rounded");
    }
    expect(ai).toContain("owner of the key");
    expect(work).toContain("computer");
    expect(work).toContain("Limits for a run and for a day");
  }
  expect(show(help)).toContain("about $0.03");
  expect(show(help).match(/about \$0\.01/g)).toHaveLength(2);
});

test("every breakdown pairs numbers with row and column headers", () => {
  for (const page of [show(help), show(agents)]) {
    expect(page).toContain("<table");
    expect(page).toContain('scope="col"');
    expect(page).toContain('scope="row"');
  }
});
