import { expect, test, vi } from "vitest";
import {
  changedFile,
  changedSkill,
  createSkillForms,
  newSkill,
} from "./skillForms";
import type { Skill, SkillResult } from "./skills";
import { createUnsaved } from "./unsaved";

const skill: Skill = {
  id: "7",
  name: "tests",
  archived: false,
  description: "One",
  version: 1,
  authorId: "bo",
  authorName: "Bo",
  changedAt: "2027-01-02T14:02:00Z",
};
const content = { description: "One", instructions: "Two", files: [] };
const now = { from: 1, name: "tests", content };

/** Pretends to be the server, whose answers come when the test says so. */
function setup() {
  const answers: ((result: SkillResult) => void)[] = [];
  const reply = () =>
    new Promise<SkillResult>((resolve) => {
      answers.push(resolve);
    });
  const api = { create: vi.fn(reply), edit: vi.fn(reply) };
  const forms = createSkillForms(api, () => {});
  const answer = (result: SkillResult) => answers.shift()?.(result);
  return { api, forms, answer };
}

test("a new skill is sent once, and again with the same ID", async () => {
  const { api, forms, answer } = setup();
  forms.edit(newSkill, { name: "tests" });
  forms.edit(newSkill, { content: { description: "One" } });
  const first = forms.save(newSkill);
  expect(await forms.save(newSkill)).toBeUndefined(); // a second click
  answer({ ok: false, message: "No." });
  expect(await first).toBeUndefined();
  expect(forms.read(newSkill)).toMatchObject({ busy: false, problem: "No." });
  expect(forms.texts()).toEqual(["tests", "One"]);
  const second = forms.save(newSkill);
  answer({ ok: true, skill });
  expect(await second).toEqual({ skill, complete: true });
  expect(api.create.mock.calls[1]).toEqual(api.create.mock.calls[0]);
  expect(api.create).toHaveBeenCalledTimes(2);
  expect(forms.read(newSkill)).toBeUndefined();
});

test("an edit names the version that the person saw", async () => {
  const { api, forms, answer } = setup();
  forms.edit("7", { content: { instructions: "Mine" } }, now);
  // Somebody saved version 2 meanwhile. The form still goes out from version 1.
  const newer = {
    ...now,
    from: 2,
    content: { ...content, instructions: "Ana's" },
  };
  forms.edit("7", { content: { description: "New" } }, newer);
  const first = forms.save("7");
  const mine = { ...content, description: "New", instructions: "Mine" };
  expect(api.edit).toHaveBeenLastCalledWith("7", { from: 1, content: mine });
  answer({ ok: false, message: "Newer." });
  await first;
  forms.keepMine("7", 2, newer.content);
  const second = forms.save("7");
  expect(api.edit).toHaveBeenLastCalledWith("7", { from: 2, content: mine });
  answer({ ok: true, skill: { ...skill, version: 3 } });
  expect(await second).toMatchObject({ complete: true });
  expect(forms.texts()).toEqual([]);
});

test("what is typed during a save stays, as an edit of the new version", async () => {
  const { forms, answer } = setup();
  forms.edit(newSkill, { name: "tests", content });
  const save = forms.save(newSkill);
  forms.edit(newSkill, { content: { instructions: "Two and a half" } });
  answer({ ok: true, skill });
  expect(await save).toMatchObject({ complete: false });
  expect(forms.read(newSkill)).toBeUndefined();
  expect(forms.read("7")).toMatchObject({
    from: 1,
    content: { instructions: "Two and a half" },
    busy: false,
  });
  expect(forms.texts()).toEqual(["Two and a half"]);
});

test("typing something and taking it back leaves nothing to save", () => {
  const { forms } = setup();
  const files = [{ path: "a.md", text: "" }];
  forms.edit("7", { content: { files } }, now);
  expect(forms.texts()).toEqual(["a.md"]);
  forms.edit("7", { content: { files: [] } }, now);
  expect(forms.read("7")).toBeUndefined();
});

test("closing the tab asks first while a skill isn't saved, and only its writer gets it", () => {
  const { api } = setup();
  const unsaved = createUnsaved();
  const forms = unsaved.of("ana").skillForms("1", api);
  expect(unsaved.isEmpty()).toBe(true);
  forms.edit(newSkill, { name: "tests" });
  expect(unsaved.isEmpty()).toBe(false);
  expect(unsaved.of("ana").skillForms("1", api)).toBe(forms);
  expect(unsaved.of("bo").skillForms("1", api).texts()).toEqual([]);
});

test("only unsaved changes need a question, including a file's name or text", () => {
  const { forms } = setup();
  forms.edit(newSkill, { name: "tests" });
  expect(changedSkill(forms.read(newSkill))).toBe(true);
  forms.edit(newSkill, { name: "" });
  expect(changedSkill(forms.read(newSkill))).toBe(false);
  const file = { path: "test.sh", text: "make test" };
  const saved = { ...content, files: [file] };
  expect(changedFile(file, saved)).toBe(false);
  expect(changedFile({ path: "", text: "" }, saved)).toBe(false);
  expect(changedFile({ ...file, path: "check.sh" }, saved)).toBe(true);
  expect(changedFile({ ...file, text: "" }, saved)).toBe(true);
  forms.edit(skill.id, { content }, { ...now, content: saved });
  expect(changedSkill(forms.read(skill.id))).toBe(true);
});

test("a long skill name stays whole until it fits", async () => {
  const { api, forms, answer } = setup();
  const name = "a".repeat(64);
  forms.edit(newSkill, { name: `${name}b`, content });
  const blocked = forms.save(newSkill);
  expect(api.create).not.toHaveBeenCalled();
  expect(await blocked).toBeUndefined();
  expect(forms.read(newSkill)?.name).toBe(`${name}b`);

  forms.edit(newSkill, { name });
  const saved = forms.save(newSkill);
  expect(api.create).toHaveBeenCalledWith(expect.objectContaining({ name }));
  answer({ ok: true, skill: { ...skill, name } });
  expect(await saved).toMatchObject({ complete: true });
});

test("skill limits include file names and count normalized UTF-8 bytes", () => {
  const { forms, api } = setup();
  const text = "é".repeat(100_000);
  const files = Array.from({ length: 4 }, (_, i) => ({
    path: String(i),
    text,
  }));
  const edit = (instructions: string) => {
    forms.edit(newSkill, {
      name: "tests",
      content: { description: "One", instructions, files },
    });
    forms.save(newSkill);
  };
  edit(text.slice(3)); // 1,000,001 bytes
  expect(api.create).not.toHaveBeenCalled();
  edit(` ${text.slice(4)}\r\nx `); // still one too many
  expect(api.create).not.toHaveBeenCalled();
  edit(` ${text.slice(5)}\r\nxy `);
  expect(api.create).toHaveBeenCalledOnce();
});

test("a skill can have 50 files and 200,000 bytes per text", () => {
  const { forms, api } = setup();
  const files = Array.from({ length: 50 }, (_, i) => ({
    path: String(i),
    text: "",
  }));
  const full = "🙂".repeat(50_000);
  for (const content of [
    { files: [...files, { path: "extra", text: "" }], instructions: "ok" },
    { files, instructions: `${full}x` },
    { files: [{ path: "a", text: `${full} ` }], instructions: "ok" },
  ]) {
    forms.edit(newSkill, { name: "tests", content });
    forms.save(newSkill);
    expect(api.create).not.toHaveBeenCalled();
  }
  forms.edit(newSkill, { content: { files, instructions: full } });
  forms.save(newSkill);
  expect(api.create).toHaveBeenCalledOnce();
});
