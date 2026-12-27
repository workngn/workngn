import { createElement } from "react";
import { expect, test, vi } from "vitest";
import { AgentSkills } from "./AgentSkills";
import { agent, agentProps, answers, draw, skill } from "./pageRender";

// Open the review at version 2, even if the live list has moved on.
const reading = { skillId: skill.id, name: skill.name, version: 2 };
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useState(initial: unknown) {
      return react.useState(
        initial === undefined && reviewing ? reading : initial,
      );
    },
  };
});

// The picker returns after an archive closes the review.
vi.mock("./SkillsPage", () => ({ useSkills: () => ({ result: undefined }) }));

let reviewing = false;

function version(number: number, instructions: string) {
  return {
    ok: true,
    version: {
      step: { number },
      content: { description: skill.description, instructions, files: [] },
    },
  };
}

function show(latest = skill, account = "bo", review = true) {
  answers(
    { ok: true, skills: [{ skill: latest, accepted: 1 }] },
    version(2, "Check names."),
    version(1, "Check spelling."),
  );
  reviewing = review;
  return draw(createElement(AgentSkills, { ...agentProps(account), agent }));
}

test("the review shows what the new instruction replaces", () => {
  const html = show();
  expect(html).toContain("Different from version 1: instructions.");
  expect(html).toContain("Check spelling.");
  expect(html).toContain("Check names.");
});

test("a later edit leaves the decision on the version being read", () => {
  const html = show({ ...skill, version: 3 });
  expect(html).toContain("Version 3 is newer. Your yes only covers version 2.");
  expect(html).toContain(">Use version 2<");
  expect(html).toContain(">Keep version 1<");
  expect(html).not.toContain(">Use version 3<");
});

test("archiving during review explains what stays and ends the offer", () => {
  const html = show({ ...skill, archived: true });
  expect(html).toContain("Finch keeps version 1. You can still take it away.");
  expect(html).toContain("Take away");
  expect(html).not.toContain("Use version 2");
});

test("even with no update waiting, a visitor knows who decides", () => {
  const html = show({ ...skill, version: 1 }, "ana", false);
  expect(html).toContain("Only Bo can decide which skills Finch uses.");
  expect(html).not.toContain("Take away");
});
