import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { expect, test } from "vitest";
import { AllowForm, PrivateWords } from "./AIPrivate";
import type { KindHere } from "./ai";
import { ChannelAIMark, isOn, markWords } from "./ChannelAIHelp";

const service = { serviceId: "7", service: "OpenAI", model: "small" };
const summaries: KindHere = {
  kind: "summaries",
  serviceId: "7",
  service: "OpenAI",
  on: true,
};
const here = (...kinds: KindHere[]) => ({
  ok: true as const,
  allowed: true,
  kinds,
});

test("a private channel is only on for what its people said yes to", () => {
  expect(isOn(here(summaries), "summaries", service)).toBe(true);
  for (const answer of [
    undefined, // not known yet
    { ok: false as const, message: "x" },
    here(),
    here({ ...summaries, on: false }),
    here({ ...summaries, kind: "drafts" }),
    here({ ...summaries, serviceId: "8" }),
    here({ ...summaries, service: "example.com/v2" }),
  ])
    expect(isOn(answer, "summaries", service)).toBe(false);
  expect(isOn(here(summaries), "summaries", undefined)).toBe(false);
});

test("the mark names every company once, and is gone when nothing is on", () => {
  const drafts: KindHere = { ...summaries, kind: "drafts" };
  expect(markWords([summaries, drafts])).toBe(
    "Messages from this channel go to OpenAI when someone here asks for a summary or a ticket draft.",
  );
  expect(markWords([summaries, { ...drafts, service: "Google" }])).toContain(
    "go to OpenAI or Google when",
  );
  const mark = (answer: ReturnType<typeof here> | undefined) =>
    draw(make(ChannelAIMark, { here: answer }));
  expect(mark(here(summaries))).toContain("AI help is on");
  expect(mark(here({ ...summaries, on: false }))).toBe("");
  expect(mark(undefined)).toBe("");
});

test("an owner reads what allowing private channels means", () => {
  const form = (sent: string[]) =>
    draw(
      make(AllowForm, {
        sent,
        send: async () => ({ ok: true as const }),
        onCancel() {},
        onDone() {},
      }),
    );
  const html = form(["That channel's text goes to OpenAI."]);
  for (const words of [
    "This sends nothing yet.",
    "goes to OpenAI.",
    "Direct messages are never sent.",
    "You don&#x27;t see which private channels use it",
    "A message in #general tells everyone",
  ])
    expect(html).toContain(words);
  expect(form([])).toContain("Summaries and ticket drafts are off now.");
  const words = (allowed: boolean) =>
    draw(make(PrivateWords, { result: { ok: true, allowed } }));
  expect(words(false)).toContain("Private channels are left out");
  expect(words(true)).toContain("off in each of them until");
});
