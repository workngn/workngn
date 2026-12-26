import { createElement as make } from "react";
import { renderToStaticMarkup as draw } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { SendButton } from "./design";
import { NewChannel } from "./NewChannel";
import { AllProjects } from "./ProjectPages";
import type { Projects } from "./projects";
import { unreachable } from "./replies";
import { CreateSkill } from "./SkillForm";
import { SkillImport } from "./SkillImport";
import type { SkillProps } from "./SkillsPage";
import { createSkillForms, newSkill } from "./skillForms";
import type { Skill, SkillResult } from "./skills";

const content = {
  description: "Before a release",
  instructions: "Test.",
  files: [],
};
let importFolder = false;

// Render open, busy forms here. The browser tests hold the requests open.
vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return {
    ...react,
    useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
    useState(initial: unknown) {
      if (importFolder && initial === undefined) {
        importFolder = false;
        initial = {
          id: "1",
          found: { name: "notes", content, leftOut: [], unused: [] },
        };
      }
      return react.useState(initial === false ? true : initial);
    },
  };
});

test("a pending channel keeps its name and visibility together", () => {
  const html = draw(
    make(NewChannel, {
      hint: "",
      startName: "notes",
      create: vi.fn(),
      onDone: vi.fn(),
      onCancel: vi.fn(),
    }),
  );
  expect(html).toMatch(/<input[^>]*readonly/i);
  expect(html).toMatch(/<select[^>]*disabled/);
  expect(html).toContain("Creating…");
  expect(html).toMatch(/<button[^>]*aria-disabled="true"[^>]*>Cancel/);
});

test("the name and prefix wait for the project too", () => {
  const html = draw(
    make(
      MemoryRouter,
      null,
      make(AllProjects, {
        base: "",
        channels: [],
        result: { ok: true, projects: [] },
        api: {} as Projects,
        createChannel: vi.fn(),
        onSaved: vi.fn(),
        onChannelSaved: vi.fn(),
      }),
    ),
  );
  expect(html.match(/<input[^>]*readonly/gi)).toHaveLength(2);
  expect(html).toContain("Creating…");
  expect(html).toMatch(/<button[^>]*aria-disabled="true"[^>]*>Cancel/);
});

test("a shared send button says when it is waiting", () => {
  const html = draw(
    make(
      SendButton as (
        props: Record<string, unknown>,
      ) => ReturnType<typeof SendButton>,
      { send: vi.fn(), onDone: vi.fn() },
      "Join",
    ),
  );
  expect(html).toContain('role="status">Waiting for a reply…');
});

test("a pending import keeps both texts until the reply", () => {
  importFolder = true;
  const html = draw(
    make(
      MemoryRouter,
      null,
      make(SkillImport, {
        workspace: {},
        api: { list: vi.fn() },
      } as unknown as SkillProps),
    ),
  );
  expect(html.match(/<input[^>]*readonly/gi)).toHaveLength(2);
  expect(html).toContain("Saving…");
});

test("only the name of a new skill can't be edited during the save", async () => {
  const forms = createSkillForms(
    { create: async () => ({ ok: false, message: "Taken." }), edit: vi.fn() },
    vi.fn(),
  );
  forms.edit(newSkill, { name: "notes", content });
  const saving = forms.save(newSkill);
  const html = draw(
    make(
      MemoryRouter,
      null,
      make(CreateSkill, { workspace: {}, forms } as SkillProps),
    ),
  );
  await saving;
  expect(html.match(/<input[^>]*readonly/gi)).toHaveLength(1);
  expect(html).toContain("Saving…");
  expect(forms.read(newSkill)).toMatchObject({
    busy: false,
    problem: "Taken.",
    name: "notes",
  });
});

test("retrying a lost creation can't confirm instructions the server never saw", async () => {
  const skill = { id: "1", name: "notes", version: 2 } as Skill;
  const create = vi
    .fn<() => Promise<SkillResult>>()
    .mockResolvedValueOnce({ ok: false, message: unreachable })
    .mockResolvedValueOnce({ ok: true, skill });
  const forms = createSkillForms({ create, edit: vi.fn() }, vi.fn());
  forms.edit(newSkill, { name: "notes", content });
  await forms.save(newSkill);
  forms.edit(newSkill, { content: { instructions: "Test twice." } });
  expect(await forms.save(newSkill)).toEqual({ skill, complete: false });
  expect(forms.read(skill.id)).toMatchObject({
    from: 1,
    busy: false,
    content: { instructions: "Test twice." },
  });
  expect(forms.texts()).toContain("Test twice.");
});

test("a late retry leaves an edit opened after the lost reply alone", async () => {
  const skill = { id: "1", name: "notes", version: 1 } as Skill;
  const create = vi
    .fn<() => Promise<SkillResult>>()
    .mockResolvedValueOnce({ ok: false, message: unreachable })
    .mockResolvedValueOnce({ ok: true, skill });
  const forms = createSkillForms({ create, edit: vi.fn() }, vi.fn());
  forms.edit(newSkill, { name: "notes", content });
  await forms.save(newSkill);
  forms.edit(newSkill, { content: { instructions: "Test twice." } });
  const retry = forms.save(newSkill);
  forms.edit(
    skill.id,
    { content: { instructions: "Test again." } },
    { from: 1, name: "notes", content },
  );
  await retry;
  expect(forms.read(skill.id)?.content.instructions).toBe("Test again.");
  expect(forms.read(newSkill)?.content.instructions).toBe("Test twice.");
  expect(forms.read(newSkill)?.busy).toBe(false);
});

test("typing during a retry can't write over somebody's newer version unseen", async () => {
  const skill = { id: "1", name: "notes", version: 2 } as Skill;
  const create = vi
    .fn<() => Promise<SkillResult>>()
    .mockResolvedValueOnce({ ok: false, message: unreachable })
    .mockResolvedValueOnce({ ok: true, skill });
  const forms = createSkillForms({ create, edit: vi.fn() }, vi.fn());
  forms.edit(newSkill, { name: "notes", content });
  await forms.save(newSkill);
  const retry = forms.save(newSkill);
  forms.edit(newSkill, { content: { instructions: "Test twice." } });
  await retry;
  expect(forms.read(skill.id)).toMatchObject({
    from: 1,
    content: { instructions: "Test twice." },
  });
});

test("the name stays after a lost reply, until the server answers", async () => {
  const create = vi
    .fn<() => Promise<SkillResult>>()
    .mockResolvedValueOnce({ ok: false, message: unreachable })
    .mockResolvedValueOnce({ ok: false, message: "Taken." });
  const forms = createSkillForms({ create, edit: vi.fn() }, vi.fn());
  forms.edit(newSkill, { name: "notes", content });
  await forms.save(newSkill);
  forms.edit(newSkill, { content: { instructions: "Test twice." } });
  expect(forms.read(newSkill)?.nameSent).toBe(true);
  await forms.save(newSkill);
  expect(forms.read(newSkill)?.nameSent).toBe(false);
});
