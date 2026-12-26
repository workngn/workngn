import { createElement } from "react";
import { expect, test } from "vitest";
import { answers, draw, failure, skill, workspace } from "./pageRender";
import { SkillPage } from "./SkillPage";
import type { SkillProps } from "./SkillsPage";
import { createSkillForms } from "./skillForms";

const list = { ok: true, skills: [skill] };
const version = {
  ok: true,
  version: {
    step: { number: 2 },
    content: {
      description: skill.description,
      instructions: "Check spelling.",
      files: [],
    },
  },
};

function show(role = "owner", address = "/s") {
  const api = {} as SkillProps["api"];
  const props = {
    base: "/w",
    workspace: { ...workspace, role },
    api,
    forms: createSkillForms(api, () => {}),
  } as SkillProps;
  return draw(createElement(SkillPage, props), "/:skillId/:number?", address);
}

test("a history failure leaves the instructions readable and explains the missing versions", () => {
  answers(list, version, failure);
  const html = show();
  expect(html).toContain("Check spelling.");
  expect(html).toContain("The skill history can't be shown");
  expect(html).toContain("Server unavailable. This page keeps trying.");
});

test("the way back stays while loading and after a failed list", () => {
  const loading = show();
  expect(loading).toContain("See all skills");
  expect(loading).not.toContain("This skill doesn't exist");
  answers(failure);
  expect(show()).toContain("The skills can't be shown");
});

test("missing skills and missing versions get different headings", () => {
  answers({ ok: true, skills: [] });
  expect(show()).toContain("This skill doesn't exist");
  answers(list);
  expect(show("member", "/s/3")).toContain("This version doesn't exist");
});

test.each(["owner", "member"])("%s can edit and compare versions", (role) => {
  const step = { authorName: "Bo", createdAt: skill.changedAt };
  answers(list, version, {
    ok: true,
    agents: [],
    versions: [
      { ...step, number: 2 },
      { ...step, number: 1 },
    ],
  });
  const html = show(role);
  expect(html).toContain("Edit skill");
  expect(html).toContain("Archive skill");
  expect(html).toContain("Version 1");
  expect(html).toContain("See what changed");
  expect(html).not.toContain("Agents that have it");
});

test("an archived skill can be restored even if its version fails", () => {
  answers({ ok: true, skills: [{ ...skill, archived: true }] }, failure);
  const html = show("member");
  expect(html).toContain("This version can't be shown");
  expect(html).toContain("Archived");
  expect(html).toContain("Restore skill");
  expect(html).not.toContain("Edit skill");
});
