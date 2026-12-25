import { expect, test, vi } from "vitest";
import { changedAgent, createAgentForms, newAgent } from "./agentForms";
import type { Agent, AgentResult } from "./agents";
import { createUnsaved, onLateSave } from "./unsaved";

const claude: Agent = {
  id: "7",
  name: "Claude",
  instructions: "Run the tests.",
  tool: "claude",
  model: "",
  level: "",
  ownerId: "ana-1",
  ownerName: "Ana",
  computerId: "c",
  computerName: "Anas-MacBook",
  status: "online",
  lastSeenAt: "2027-01-02T14:02:00Z",
  archived: false,
  users: [],
};
const no: AgentResult = { ok: false, message: "No." };

/** Pretends to be the server, whose answers come when the test says so. */
function setup() {
  const answers: ((result: AgentResult) => void)[] = [];
  const reply = () =>
    new Promise<AgentResult>((resolve) => {
      answers.push(resolve);
    });
  const api = { create: vi.fn(reply), change: vi.fn(reply) };
  const onSaved = vi.fn();
  const forms = createAgentForms(api, onSaved);
  const answer = (result: AgentResult) => answers.shift()?.(result);
  return { api, forms, answer, onSaved };
}

test("a new agent is sent once, and again with the same ID", async () => {
  const { api, forms, answer, onSaved } = setup();
  forms.edit(newAgent, "name", "Claude ", ""); // the server cuts off the space
  const first = forms.create("c");
  expect(await forms.create("c")).toBeUndefined(); // a second click
  expect(forms.read(newAgent).busy).toBe(true);
  answer(no);
  expect(await first).toBeUndefined();
  expect(forms.read(newAgent).problems.other).toBe("No.");
  expect(forms.texts()).toEqual(["Claude "]); // the refusal waits beside it
  const second = forms.create("c");
  answer({ ok: true, agent: { ...claude, instructions: "" } });
  expect(await second).toMatchObject({ complete: true, agent: { id: "7" } });
  const [one, two] = api.create.mock.calls as unknown as [{ id: string }][];
  expect(one?.[0]).toEqual({
    id: expect.stringMatching(/^[0-9a-f-]{36}$/),
    name: "Claude ",
    instructions: "",
    computerId: "c",
  });
  expect(two).toEqual(one);
  expect(onSaved).toHaveBeenCalledTimes(1);
  expect(forms.texts()).toEqual([]);
  expect(forms.read(newAgent).id).not.toBe(one?.[0].id); // the next one is another agent
});

test("what the new agent doesn't have yet waits as a change to it", async () => {
  const { api, forms, answer } = setup();
  forms.edit(newAgent, "name", "Claude", "");
  forms.edit(newAgent, "instructions", "Run the tests.\n", "");
  const creating = forms.create("c");
  forms.edit(newAgent, "instructions", "Be brief.", "");
  answer({ ok: true, agent: claude });
  expect(await creating).toMatchObject({ complete: false });
  expect(forms.texts()).toEqual(["Be brief."]);
  expect(forms.read(newAgent).typed).toEqual({});
  expect(forms.read("7").problems.other).toContain("aren't saved yet");
  const changing = forms.change("7");
  answer({ ok: true, agent: { ...claude, instructions: "Be brief." } });
  expect(await changing).toMatchObject({ complete: true });
  expect(api.change).toHaveBeenCalledWith("7", {
    instructions: { from: "Run the tests.", to: "Be brief." },
  });
});

test("only the fields that someone changed are sent, with what they saw before", async () => {
  const { api, forms, answer } = setup();
  forms.edit("7", "instructions", "Be", "");
  forms.edit("7", "instructions", "Be kind.", "Saved by another tab"); // it still began from ""
  forms.edit("7", "name", "Zoe", "Claude");
  forms.edit("7", "name", "Claude", "Claude"); // changed back
  const changing = forms.change("7");
  expect(api.change).toHaveBeenCalledWith("7", {
    instructions: { from: "", to: "Be kind." },
  });
  answer(no);
  expect(await changing).toBeUndefined();
  forms.keepMine("7", "instructions", "Saved by another tab");
  expect(forms.read("7").problems.other).toBeUndefined();
  forms.change("7");
  expect(api.change).toHaveBeenLastCalledWith("7", {
    instructions: { from: "Saved by another tab", to: "Be kind." },
  });
  forms.takeSaved("7", "instructions");
  expect(forms.texts()).toEqual([]);
});

test("what someone typed during a save isn't lost", async () => {
  const { forms, answer } = setup();
  forms.edit("7", "name", "Zoe", "Claude");
  const changing = forms.change("7");
  forms.edit("7", "name", "Zoe 2", "Claude");
  answer({ ok: true, agent: { ...claude, name: "Zoe" } });
  expect(await changing).toMatchObject({ complete: false });
  expect(forms.read("7").typed).toEqual({ name: { from: "Zoe", to: "Zoe 2" } });
  expect(forms.read("7").busy).toBe(false);
});

test("a text that is changed back during a save isn't lost", async () => {
  const { forms, answer } = setup();
  forms.edit("7", "name", "Zoe", "Claude");
  const changing = forms.change("7");
  forms.edit("7", "name", "Claude", "Claude");
  answer({ ok: true, agent: { ...claude, name: "Zoe" } });
  expect(await changing).toMatchObject({ complete: false });
  expect(forms.read("7").typed).toEqual({
    name: { from: "Zoe", to: "Claude" },
  });
  expect(forms.read("7").problems.other).toContain("aren't saved yet");
});

test("a form that was thrown away stays empty, whatever the answer is", async () => {
  for (const result of [no, { ok: true, agent: claude } as const]) {
    const { forms, answer } = setup();
    forms.edit("7", "name", "Zoe", "Claude");
    const changing = forms.change("7");
    forms.discard("7");
    answer(result);
    await changing;
    const { id: _, ...form } = forms.read("7");
    expect(form).toEqual({ typed: {}, busy: false, problems: {} });
    forms.edit(newAgent, "name", "One", "");
    const creating = forms.create("c");
    forms.discard(newAgent);
    forms.edit(newAgent, "name", "Two", "");
    answer(result);
    await creating;
    expect(forms.texts()).toEqual(["Two"]);
    expect(forms.read(newAgent).problems).toEqual({});
  }
});

test("too long is said before sending, counted like the server does", async () => {
  const { api, forms } = setup();
  forms.edit(newAgent, "name", ` ${"😀".repeat(81)} `, "");
  forms.edit(newAgent, "instructions", "a".repeat(10_001), "");
  await forms.create("c");
  expect(api.create).not.toHaveBeenCalled();
  expect(forms.read(newAgent).problems).toEqual({
    name: "That's 81 characters. A name can have 80.",
    instructions: "That's 10,001 characters. Instructions can have 10,000.",
  });
  forms.edit(newAgent, "name", "😀".repeat(80), "");
  expect(forms.read(newAgent).problems.name).toBeUndefined();
  forms.edit(newAgent, "instructions", ` ${"😀".repeat(10_000)}\n`, "");
  forms.create("c");
  expect(api.create).toHaveBeenCalledTimes(1);
});

test("without a computer it says what to do", async () => {
  const { api, forms } = setup();
  forms.edit(newAgent, "name", "Claude", "");
  await forms.create("");
  expect(api.create).not.toHaveBeenCalled();
  expect(forms.read(newAgent).problems.other).toContain("Connect a computer");
  expect(forms.texts()).toEqual(["Claude"]);
});

test("drafts belong to one person and one workspace, and a late save is told", async () => {
  const { api, answer } = setup();
  const unsaved = createUnsaved();
  const ana = unsaved.of("ana");
  const forms = ana.agentForms("1", api);
  expect(ana.agentForms("1", api)).toBe(forms);
  forms.edit(newAgent, "name", "Claude", "");
  expect(ana.isEmpty()).toBe(false);
  expect(unsaved.of("bo").isEmpty()).toBe(true);
  expect(unsaved.of("bo").agentForms("1", api).texts()).toEqual([]);
  expect(ana.agentForms("2", api).texts()).toEqual([]);
  ana.leave([{ label: "Name", text: "Claude" }]);
  expect(ana.typed()).toEqual([]); // the form itself brings it back
  const told = vi.fn();
  const stop = onLateSave(told);
  const creating = forms.create("c");
  answer({ ok: true, agent: { ...claude, instructions: "" } });
  await creating;
  expect(told).toHaveBeenCalled();
  expect(ana.isEmpty()).toBe(true);
  stop();
});

test("the coding tool is sent like the other fields", async () => {
  const { api, forms, answer } = setup();
  forms.edit(newAgent, "tool", "codex", "claude");
  const creating = forms.create("c");
  answer(no); // agents can't use it yet
  await creating;
  expect(api.create).toHaveBeenCalledWith(
    expect.objectContaining({ tool: "codex" }),
  );
  forms.edit("7", "tool", "codex", "claude");
  const changing = forms.change("7");
  answer({ ok: true, agent: claude });
  expect(await changing).toMatchObject({ complete: false });
  expect(api.change).toHaveBeenCalledWith("7", {
    tool: { from: "claude", to: "codex" },
  });
});

test("what someone begins during a save is compared with what they saw, not with the reply", async () => {
  const { api, forms, answer } = setup();
  forms.edit("7", "name", "Claudia", "Claude");
  const first = forms.change("7");
  // Another tab has changed the instructions. This page still shows the old ones.
  forms.edit("7", "instructions", "Mine.", "Run the tests.");
  forms.edit("7", "model", "x", "");
  forms.edit("7", "model", "", ""); // begun and undone, so there is nothing to save
  const agent = {
    ...claude,
    name: "Claudia",
    instructions: "From the other tab.",
    model: "other",
  };
  answer({ ok: true, agent });
  await first;
  void forms.change("7");
  expect(api.change).toHaveBeenLastCalledWith("7", {
    instructions: { from: "Run the tests.", to: "Mine." },
  });
});

test("cancelling asks only while an agent field differs from its saved value", () => {
  const { forms } = setup();
  const changed = () => changedAgent(forms.read(newAgent).typed, claude);
  expect(changed()).toBe(false);
  forms.edit(newAgent, "level", "high", "");
  expect(changed()).toBe(true);
  forms.edit(newAgent, "level", "", "");
  expect(changed()).toBe(false);
  forms.edit(newAgent, "instructions", "", claude.instructions);
  expect(changed()).toBe(true);
});
