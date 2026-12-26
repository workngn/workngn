import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import { removeWords } from "./AIHelpPage";
import { isSame, KindForm, Sent, whatTurnsOff } from "./AIKinds";
import type { AIKind, AIModel, AIService } from "./ai";
import { firstChoice } from "./aiModels";

const service: AIService = {
  id: "7",
  company: "openai",
  name: "OpenAI",
  keyAddedBy: "Ana",
  keyAddedAt: "2026-12-24T10:00:00Z",
  keyReadable: true,
};
const small = { name: "small", price: { input: 1e9, output: 2e9 } } as AIModel;
const unpriced = { name: "unpriced" } as AIModel;
const form = (
  models: AIModel[],
  kind: AIKind = "summaries",
  more: Partial<AIService> = {},
  from?: string,
) =>
  draw(
    make(KindForm, {
      kind,
      from,
      service: { ...service, ...more },
      models,
      send: async () => ({ ok: true as const }),
      onCancel() {},
      onDone() {},
    }),
  );

test("the form says what turning summaries on means", () => {
  const html = form([unpriced, small]);
  for (const words of [
    "Everyone in this workspace",
    "from a public channel to OpenAI",
    "Direct messages are never sent",
    "Private channels are left out, unless an owner allows them",
    "costs money at OpenAI and counts toward the monthly limit",
    "A message in #general tells everyone",
    "Turn on summaries</button>",
  ])
    expect(html).toContain(words);
  expect(html).toContain(
    'selected="">small: $1000000.00, $2000000.00</option>',
  );
  expect(html).not.toContain("unpriced");
});

test("the form names the monthly limit once it's known", () => {
  const html = draw(
    make(KindForm, {
      kind: "summaries",
      limit: 50e9,
      service,
      models: [small],
      send: async () => ({ ok: true as const }),
      onCancel() {},
      onDone() {},
    }),
  );
  expect(html).toContain("AI help stops at an estimated $50.00 a month");
});

test("removing a service says what ends with it", () => {
  expect(removeWords(service, ["summaries", "ticket drafts"])).toContain(
    "also turns off summaries and ticket drafts for everyone",
  );
  expect(removeWords(service, [])).not.toContain("turns off");
});

test("without a price, summaries can't be turned on", () => {
  const html = form([unpriced]);
  expect(html).toContain("enter a price first");
  expect(html).not.toContain("Turn on summaries</button>");
});

test("a changed service is not the one the owner agreed to", () => {
  expect(isSame(service, { ...service })).toBe(true);
  expect(isSame(service, { ...service, name: "example.com/v2" })).toBe(false);
  const later = "2026-12-24T11:00:00Z";
  expect(isSame(service, { ...service, keyAddedAt: later })).toBe(false);
});

test("what turns summaries off", () => {
  expect(whatTurnsOff("summaries", service)).not.toContain("address");
  expect(
    whatTurnsOff("summaries", { ...service, company: "compatible" }),
  ).toContain("removed or gets a new address");
});

test("the form for drafts says that a person creates the ticket", () => {
  const html = form([small], "drafts");
  for (const words of [
    "the names of the project&#x27;s labels",
    "a person changes it and creates it",
    "until someone asks for a draft",
    "Each draft costs money",
    "Turn on ticket drafts</button>",
  ])
    expect(html).toContain(words);
  expect(html).not.toContain("summar");
});

test("each kind names its own service", () => {
  const use = { serviceId: "7", service: "OpenAI", model: "small" };
  const html = draw(make(Sent, { kind: "drafts", result: { ok: true, use } }));
  expect(html).toContain("AI ticket drafts are on.");
  expect(html).toContain("labels go to OpenAI (model small).");
});

test("the cheapest model is chosen first, but never one that just failed", () => {
  const cheap = { name: "z-cheap", price: { input: 100, output: 500 } };
  const dear = { name: "a-dear", price: { input: 10_000, output: 50_000 } };
  const models = [dear, unpriced, cheap] as AIModel[];
  expect(form(models)).toContain('selected="">z-cheap: $0.10, $0.50</option>');
  const tested = (model: string, works: boolean) => ({
    at: "2026-12-24T10:00:00Z",
    works,
    model,
  });
  const sorted = [cheap, dear] as AIModel[];
  expect(firstChoice(sorted, tested("a-dear", true))).toBe("a-dear");
  expect(firstChoice(sorted, tested("z-cheap", false))).toBe("a-dear");
  expect(firstChoice([cheap] as AIModel[], tested("z-cheap", false))).toBe(
    "z-cheap",
  );
});

test("a model that failed is not turned on without a warning", () => {
  const lastTest = { at: "2026-12-24T10:00:00Z", works: false, model: "small" };
  const html = form([small], "summaries", { lastTest });
  expect(html).toContain("small failed the last time.");
});

test("changing the model asks for nothing else", () => {
  const html = form([small], "summaries", {}, "small");
  expect(html).toContain("Change the model for summaries");
  expect(html).toContain("Save model</button>");
  expect(html).toContain("Keep old model</button>");
  expect(html).not.toContain("#general");
});
