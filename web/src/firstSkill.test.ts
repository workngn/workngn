import { createElement as make } from "react";
import { afterEach, expect, test, vi } from "vitest";
import { AgentSkills } from "./AgentSkills";
import { AgentTextView } from "./AgentText";
import { openLeftOutboxes } from "./openOutbox";
import {
  agent,
  agentProps,
  answers,
  draw,
  skill,
  workspace,
} from "./pageRender";
import { memory } from "./pretendStorage";
import { createRemembered } from "./remembered";
import { CreateSkill } from "./SkillForm";
import { SkillPage } from "./SkillPage";
import type { SkillProps } from "./SkillsPage";
import { createSkillForms, newSkill } from "./skillForms";
import { createUnsaved } from "./unsaved";

vi.mock("react", async (load) => ({
  ...(await load<typeof import("react")>()),
  useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
}));

afterEach(() => vi.unstubAllGlobals());

const api = { create: vi.fn(), edit: vi.fn() };
const props = {
  base: "/w",
  workspace,
  api,
  forms: createSkillForms(api, vi.fn()),
} as unknown as SkillProps;
const content = {
  description: "Our rules",
  instructions: "Add a new table.",
  files: [],
};

test("the examples separate when from what to do, and a vague description can still be saved", () => {
  props.forms.edit(newSkill, { name: "tables", content });
  const form = () => draw(make(CreateSkill, props));
  const html = form();
  expect(html).toContain("64");
  expect(html).toContain("database-changes");
  expect(html).toContain("When a ticket changes the database schema");
  expect(html).toContain("Leave existing tables alone");
  expect(html).toContain("Try naming the task");
  expect(html).not.toContain('aria-disabled="true"');
  props.forms.edit(newSkill, {
    content: { description: "Changing the database." },
  });
  expect(form()).not.toContain("Try naming the task");
  props.forms.edit(newSkill, {
    content: { description: "データベースを変更するとき" },
  });
  expect(form()).not.toContain("Try naming the task");
});

test("a skill with no agents leads to the owner's next step", () => {
  answers(
    { ok: true, skills: [skill] },
    { ok: true, version: { step: { number: 2 }, content } },
    { ok: true, agents: [], versions: [] },
  );
  const html = draw(make(SkillPage, props), "/:skillId", "/s");
  expect(html).toContain("No active agent has this skill yet");
  expect(html).toContain('href="/w/agents"');
  expect(html).toContain("Give a skill");
});

test("only the writer gets a refused skill back after a reload, until saved", async () => {
  vi.stubGlobal("window", { localStorage: memory(), sessionStorage: memory() });
  const reload = (account = "ana", id = "w") => {
    const own = createUnsaved().of(account);
    own.arrive();
    return own.skillForms(id, api);
  };
  const forms = reload();
  forms.edit(newSkill, { name: "Bad name", content });
  api.create.mockResolvedValueOnce({
    ok: false,
    message: "Choose another name.",
  });
  await forms.save(newSkill);
  expect(reload("bo").read(newSkill)).toBeUndefined();
  expect(reload("ana", "other").read(newSkill)).toBeUndefined();
  const back = reload();
  expect(back.read(newSkill)).toMatchObject({
    name: "Bad name",
    content,
    busy: false,
  });
  back.edit(newSkill, { name: "tables" });
  api.create.mockResolvedValueOnce({ ok: true, skill });
  await back.save(newSkill);
  expect(reload().read(newSkill)).toBeUndefined();
});

test.each(["codex", "opencode", "kimi"] as const)(
  "%s warns before giving a skill",
  (tool) => {
    answers({ ok: true, skills: [] }, { ok: true, skills: [skill] });
    const html = draw(
      make(AgentSkills, { ...agentProps("bo"), agent: { ...agent, tool } }),
    );
    expect(html).toContain("can't use workspace skills");
    expect(html).not.toContain("New runs use");
  },
);

test("the list of skills on a run is no proof that the agent opened them", () => {
  const text = {
    leftOut: 0,
    parts: [{ kind: "title" as const, text: "Add tables" }],
    skills: [
      {
        skillId: "s",
        name: "tables",
        version: 1,
        description: "Changing tables",
        takenAway: false,
      },
    ],
  };
  const html = draw(make(AgentTextView, { text }));
  expect(html).toContain("Skill tables, version 1");
  expect(html).toContain("We don't know which skills the agent opened");
  expect(
    draw(make(AgentTextView, { text, tool: "codex", asked: true })),
  ).toContain("Codex can't use workspace skills");
});

test("a reload keeps edits and files, and signing out clears them", () => {
  vi.stubGlobal("window", { localStorage: memory(), sessionStorage: memory() });
  const tab = createUnsaved();
  const own = tab.of("ana");
  own.arrive();
  const forms = own.skillForms("w", api);
  const files = [{ path: "tables.sql", text: "CREATE TABLE orders (id int);" }];
  forms.edit(
    skill.id,
    { content: { files } },
    { from: 2, name: skill.name, content },
  );
  const restored = () =>
    createUnsaved().of("ana").skillForms("w", api).read(skill.id);
  expect(restored()).toMatchObject({ from: 2, content: { files } });
  tab.forget("ana");
  forms.edit(skill.id, { content: { description: "Old page" } });
  expect(restored()).toBeUndefined();
});

test("visitors see both who decides and why the tool cannot use skills", () => {
  answers({ ok: true, skills: [] });
  const html = draw(
    make(AgentSkills, {
      ...agentProps("ana"),
      agent: { ...agent, tool: "codex" },
    }),
  );
  expect(html).toContain("Only Bo can decide which skills Finch uses.");
  expect(html).toContain("Codex can't use workspace skills");
});

test("a late save cannot put a skill draft back after sign-out", () => {
  vi.stubGlobal("window", { localStorage: memory(), sessionStorage: memory() });
  const store = createRemembered();
  const owner = { accountId: "ana", workspaceId: "w" };
  store.saveUnsent(owner, content, "skills");
  expect(store.unsent(owner, "skills")).toEqual(content);
  store.signedOut(owner.accountId);
  store.saveUnsent(owner, content, "skills");
  expect(store.unsent(owner, "skills")).toBeNull();
});

test("a reload during the first save keeps the ID and later edits for review", async () => {
  vi.stubGlobal("window", { localStorage: memory(), sessionStorage: memory() });
  const before = createUnsaved().of("ana");
  before.arrive();
  const first = before.skillForms("w", api);
  first.edit(newSkill, { name: skill.name, content });
  const id = first.read(newSkill)?.id;
  if (!id) throw new Error("Missing draft ID");
  api.create.mockReturnValueOnce(new Promise(() => {}));
  void first.save(newSkill);
  first.edit(newSkill, { content: { instructions: "Add a second table." } });
  const after = createUnsaved().of("ana");
  after.arrive();
  const restored = after.skillForms("w", api);
  expect(restored.read(newSkill)).toMatchObject({
    id,
    busy: false,
    nameSent: true,
    content: { instructions: "Add a second table." },
  });
  api.create.mockResolvedValueOnce({ ok: true, skill: { ...skill, id } });
  expect(await restored.save(newSkill)).toMatchObject({ complete: false });
  expect(api.create).toHaveBeenLastCalledWith(expect.objectContaining({ id }));
  expect(restored.read(id)).toMatchObject({
    from: 1,
    content: { instructions: "Add a second table." },
  });
});

test("signing out after a reload checks drafts in other workspaces", () => {
  vi.stubGlobal("window", {
    localStorage: memory(),
    sessionStorage: memory(),
    location: { origin: "https://example.com" },
  });
  const before = createUnsaved().of("ana");
  before.arrive();
  before.skillForms("shop", api).edit(newSkill, { name: "tables", content });

  const workspaces = [workspace, { ...workspace, id: "shop" }];
  const after = createUnsaved();
  const own = after.of("ana");
  own.arrive();
  own.skillForms(workspace.id, api);
  openLeftOutboxes(own, workspaces, "ana", vi.fn());
  expect(own.isEmpty()).toBe(false);
  expect(after.isEmpty()).toBe(false);
  const bo = after.of("bo");
  openLeftOutboxes(bo, workspaces, "bo", vi.fn());
  expect(bo.isEmpty()).toBe(true);
  const forms = own.skillForms("shop", api);
  expect(forms.read(newSkill)?.content).toEqual(content);
  forms.discard(newSkill);
  expect(own.isEmpty()).toBe(true);
});

test("signing out asks about removed files and cleared text", () => {
  const own = createUnsaved().of("ana");
  const forms = own.skillForms("shop", api);
  const saved = {
    from: 1,
    name: skill.name,
    content: {
      ...content,
      files: [{ path: "rules.txt", text: "Use short names." }],
    },
  };
  forms.edit(skill.id, { content: { files: [] } }, saved);
  expect(own.isEmpty()).toBe(false);
  forms.edit(skill.id, { content: saved.content }, saved);
  expect(own.isEmpty()).toBe(true);
  forms.edit(skill.id, { content: { instructions: "" } }, saved);
  expect(own.isEmpty()).toBe(false);
  forms.discard(skill.id);
  expect(own.isEmpty()).toBe(true);
});
