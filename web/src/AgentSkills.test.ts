import { createElement } from "react";
import { expect, test } from "vitest";
import { AgentSkills } from "./AgentSkills";
import { agent, agentProps, answers, draw, failure, skill } from "./pageRender";

function show(accountId = "bo", archived = false) {
  const props = agentProps(accountId);
  return draw(
    createElement(AgentSkills, { ...props, agent: { ...agent, archived } }),
  );
}

const given = { skill, accepted: 1 };
const list = { ok: true, skills: [given] };

test("pending and failed assignments never say the agent has none", () => {
  const html = show();
  expect(html).toContain(">Skills<");
  expect(html).not.toContain("Finch has no skills.");
  answers(failure);
  const problem = show();
  expect(problem).toContain("Server unavailable.");
  expect(problem).not.toContain("Give a skill");
});

test("only the owner gets a way to write the first skill", () => {
  const empty = { ok: true, skills: [] };
  answers(empty, empty);
  const html = show();
  expect(html).toContain("Finch has no skills.");
  expect(html).toContain("Write one");
  answers(empty);
  expect(show("cy")).not.toContain("Write one");
});

test("a member sees the accepted version and who can approve the next", () => {
  answers(list);
  const html = show("cy");
  expect(html).toContain("proofread");
  expect(html).toContain("Version 1");
  expect(html).toContain("Version 2 is waiting for a yes from Bo.");
  expect(html).not.toContain("Take away");
  expect(html).not.toContain("Read version 2");
});

test("only a current skill offers the owner an update", () => {
  const old = { ...skill, id: "b", name: "layout", archived: true };
  answers(
    { ok: true, skills: [given, { skill: old, accepted: 1 }] },
    { ok: true, skills: [skill, old] },
  );
  const html = show();
  expect(html).toContain("layout");
  expect(html).toContain("This skill is archived");
  expect(html).toContain("Take away");
  expect(html.match(/Read version 2/g)).toHaveLength(1);
  expect(html).toContain("There is no other skill to give.");
});

test("an archived agent keeps its skills without offering updates", () => {
  answers(list);
  const html = show("bo", true);
  expect(html).toContain("proofread");
  expect(html).not.toContain("Read version 2");
  expect(html).not.toContain("Give a skill");
});
