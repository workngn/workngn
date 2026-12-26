import { type ComponentProps, createElement } from "react";
import { expect, test } from "vitest";
import { answers, draw, failure, skill, workspace } from "./pageRender";
import { SkillsPage } from "./SkillsPage";

function show(result?: unknown, role = "owner") {
  answers(result);
  const props = {
    base: "/w",
    accountId: role,
    workspace: { ...workspace, role },
    api: {},
  } as ComponentProps<typeof SkillsPage>;
  return draw(createElement(SkillsPage, props));
}

test("the list waits for an answer before offering the first skill", () => {
  const html = show();
  expect(html).toContain(">Skills<");
  expect(html).toContain('role="status"');
  expect(html).not.toContain("No skills yet");
});

test("a failed list explains that it keeps trying", () => {
  const html = show(failure);
  expect(html).toContain("The skills can't be shown");
  expect(html).toContain("Server unavailable. This page keeps trying.");
});

test.each(["owner", "member"])("%s can start an empty library", (role) => {
  const html = show({ ok: true, skills: [] }, role);
  expect(html).toContain("No skills yet");
  expect(html).toContain("Write a skill");
  expect(html).toContain("Import a skill");
});

test("a single skill says when to use it and who wrote this version", () => {
  const html = show({ ok: true, skills: [skill] });
  expect(html).toContain("proofread");
  expect(html).toContain("Before publishing");
  expect(html).toContain("Version 2, by Bo");
  expect(html).not.toContain("Find a skill");
});

test("many skills offer search and sorting", () => {
  const skills = Array.from({ length: 10 }, (_, i) => ({
    ...skill,
    id: String(i),
    name: `guide-${i}`,
  }));
  const html = show({ ok: true, skills });
  expect(html).toContain("Find a skill");
  expect(html).toContain("Last changed");
  expect(html).toContain("guide-9");
});

test("an archive alone is different from a new workspace", () => {
  const html = show({ ok: true, skills: [{ ...skill, archived: true }] });
  expect(html).toContain("No skills in use");
  expect(html).toContain("Show archived skills (1)");
  expect(html).not.toContain("proofread");
});
