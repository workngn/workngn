import { expect, test } from "vitest";
import { pretendDesktop } from "./pretendDesktop";

const project = "A long project name ".repeat(8).trim();
const entry = {
  project,
  prefix: "APP",
  allowed: true,
  folder: ["work", "app"],
  problem: "",
};
const folders = (state: string, data = {}) => ({
  page: "folders",
  folders: { state, list: [], text: "", ...data },
});
const list = folders("list", { list: [entry] });
const question = (
  number: number,
  instead: string[] = [],
  people: string[] = [],
) =>
  folders("question", {
    number,
    question: {
      ...entry,
      name: "app",
      workspace: "Team",
      server: "example.com",
      instead,
      people,
    },
  });
const typed = {
  from: "main",
  prepare: "",
  commands: "go test *",
  read: "",
  websites: "",
  approve: false,
  show: true,
  codex: false,
  kimi: false,
  openCode: true,
};
const form = {
  project,
  prefix: "APP",
  typed,
  offers: ["codex", "openCode"],
  changed: [],
  left: [],
  news: "",
  problem: "",
};
const rules = (number: number, data = {}) =>
  folders("rules", { number, form: { ...form, ...data } });
const warnings = [
  "Everyone who can use an agent on this computer works with these rules.",
  "Keep the whole warning. ".repeat(15),
];
const lines = [
  "Starts from",
  "Prepare with",
  "Commands",
  "May also read",
  "Websites",
  "Show changes",
  "Approve on the page",
  "Limits",
  "Answers in chat",
  "OpenCode",
  "Codex",
  "Kimi",
].map((name) => ({
  name,
  value: name + " value",
  risk: name + " warning",
}));
const risks = folders("risks", {
  number: 3,
  form: { ...form, lines, risks: warnings },
});
const amounts = { minutes: "60", cost: "10", day: "50" };
const limits = (number: number, data = {}) =>
  folders("limits", {
    number,
    limits: {
      typed: amounts,
      most: { minutes: "240", cost: "50", day: "200" },
      risks: warnings,
      news: "",
      problem: "",
      ...data,
    },
  });
const setup = { page: "setup" };

test("loading, retry, no projects and distinct actions even for the same long name", () => {
  const { show, one, press, calls } = pretendDesktop();
  show(folders("working"));
  expect(one("f-text").textContent).toBe("One moment…");
  expect(one("f-back").visible).toBe(false);
  show(folders("failed", { text: "No answer" }));
  expect(one("f-text").textContent).toBe("No answer");
  press("f-again");
  expect(calls.at(-1)?.request).toBe("own_folders");
  show(folders("list"));
  expect(one("f-text").textContent).toContain("Create one");
  press("f-limits");
  expect(calls.at(-1)?.request).toBe("own_limits");
  show(
    folders("list", {
      list: [
        entry,
        { ...entry, prefix: "B", allowed: false, folder: [] },
        { ...entry, prefix: "C", problem: "Folder moved" },
      ],
    }),
  );
  const rows = one("f-list").children;
  expect(rows[1]?.textContent).toContain("No folder yet");
  expect(rows[2]?.textContent).toContain("Not used now. Folder moved");
  const buttons = rows.flatMap((row) => row.children.at(-1)?.children ?? []);
  const labels = (prefix: string) =>
    ["Choose another folder", "Rules", "Remove folder"].map(
      (label) => `${label} for ${project} (${prefix})`,
    );
  expect(buttons.map((b) => b.getAttribute("aria-label"))).toEqual([
    ...labels("APP"),
    `Choose folder for ${project} (B)`,
    ...labels("C"),
  ]);
  buttons[3]?.fire("click");
  expect(calls.at(-1)).toMatchObject({
    request: "own_choose",
    content: { prefix: "B" },
  });
  buttons[5]?.fire("click");
  expect(calls.at(-1)).toMatchObject({
    request: "own_rules",
    content: { prefix: "C" },
  });
});

test("allow shows the replacement warning, everyone affected and only answers the current question", () => {
  const { show, one, press, calls, wait } = pretendDesktop();
  show(question(1));
  expect(one("a-people").textContent).toContain("Nobody else");
  expect(one("a-replace").visible).toBe(false);
  press("a-no");
  expect(calls.at(-1)?.content).toEqual({ number: 1, yes: false });
  show(question(2, ["old", "app"], ["Bo", "Bo", project]));
  expect(one("a-folder").textContent).toBe("/work/app");
  expect(one("a-instead").textContent).toBe("/old/app");
  expect(one("a-people").textContent).toContain(
    "“Bo”, “Bo” and “" + project + "”",
  );
  expect(one("a-replace").visible).toBe(true);
  expect(one("a-replace").textContent).toBe(
    "The old folder's rules won't carry over.",
  );
  press("a-yes");
  expect(calls).toHaveLength(2);
  wait();
  press("a-yes");
  expect(calls.at(-1)).toMatchObject({
    request: "own_allow",
    content: { number: 2, yes: true },
  });
  show(
    folders("list", {
      text: "The folder changed in the meantime.",
      list: [entry],
    }),
  );
  expect(one("f-text").textContent).toContain("changed");
  expect(one("f-list").textContent).toContain("/work/app");
});

test("keeping a folder sends nothing and a refreshed list replaces the removal question", () => {
  const { show, one, press, calls, wait } = pretendDesktop();
  const remove = () =>
    one("f-list").children[0]?.children.at(-1)?.children.at(-1)?.fire("click");
  show(list);
  remove();
  expect(one("r-project").textContent).toBe(project + " (APP)");
  expect(one("r-folder").textContent).toBe("/work/app");
  press("r-no");
  expect(calls).toHaveLength(1);
  remove();
  show(folders("list", { list: [{ ...entry, folder: ["new"] }] }));
  expect(one("forbid").visible).toBe(false);
  wait();
  remove();
  expect(one("r-folder").textContent).toBe("/new");
  press("r-yes");
  expect(calls).toHaveLength(1);
  expect(one("r-yes").getAttribute("aria-disabled")).toBe("true");
  wait();
  expect(one("r-yes").getAttribute("aria-disabled")).not.toBe("true");
  press("r-yes");
  expect(calls.at(-1)).toMatchObject({
    request: "own_forbid",
    content: { prefix: "APP" },
  });
});

test("suggestions, edits, all warnings, Back and a concurrent change", () => {
  const { show, one, press, calls, wait } = pretendDesktop();
  show(rules(1, { suggested: true, left: ["/gone"] }));
  expect(one("u-about").textContent).toContain("doesn't count yet");
  expect(one("u-left").textContent).toContain("/gone");
  expect(one("u-kimi-tick").visible).toBe(false);
  expect(one("u-openCode-tick").visible).toBe(true);
  one("u-from").value = "mine";
  press("u-codex");
  show(rules(1, { suggested: true }));
  press("Continue");
  const edit = { ...typed, from: "mine", codex: true };
  expect(calls.at(-1)?.content).toEqual({ number: 1, rules: edit });
  show(risks);
  expect(one("k-list").children.map((p) => p.textContent)).toEqual(
    lines.map((l) => l.name + l.value + l.risk),
  );
  expect(one("k-all").children.map((p) => p.textContent)).toEqual(warnings);
  press("k-yes");
  press("k-no");
  expect(calls).toHaveLength(3);
  expect(calls.at(-1)?.content).toEqual({ number: 3, yes: false });
  show(rules(5, { typed: edit }));
  expect(one("u-about").textContent).not.toContain("count now");
  expect(one("u-from").value).toBe("mine");
  press("Continue");
  show({ ...risks, folders: { ...risks.folders, number: 7 } });
  wait();
  press("k-yes");
  expect(calls.at(-1)).toMatchObject({
    request: "own_save",
    content: { number: 7, yes: true },
  });
  show(
    rules(9, {
      typed: { ...edit, show: false },
      news: "Changed elsewhere",
      changed: [{ name: "Starts from", value: "theirs" }],
    }),
  );
  expect(one("u-changed").textContent).toContain("theirs");
  expect(one("u-show").checked).toBe(false);
  expect(one("u-from").value).toBe("mine");
  press("u-back");
  expect(calls.at(-1)?.content).toEqual({ number: 9, rules: null });
});

const tooMany = Array(51).fill("a").join(",");
for (const [name, value, problem] of [
  [
    "from",
    "bad branch",
    'Starts from: the project has no branch named "bad branch".',
  ],
  [
    "from",
    "agent/x",
    "Starts from: this branch belongs to an agent, so its scripts could run with all your rights. Choose one of your own. You can merge the agent's work into it first.",
  ],
  [
    "prepare",
    "a".repeat(501),
    "Prepare with: the prepare command is too long or has characters that can't be shown here. Put it into a script of the project.",
  ],
  [
    "commands",
    "*",
    'Commands: "*" would allow too much. Begin with the whole name of a program.',
  ],
  [
    "commands",
    "a | b",
    'Commands: "a | b" has a character that isn\'t possible here. Allow each command by itself, or put them into a script.',
  ],
  [
    "commands",
    "a".repeat(300),
    `Commands: "${"a".repeat(29)}…" is too long or has characters that can't be shown here.`,
  ],
  [
    "read",
    "relative",
    'May also read: an agent can\'t read "relative": write the full path, or begin it with ~/.',
  ],
  [
    "websites",
    "localhost",
    'Websites: "localhost" isn\'t the name of a website, such as example.com or *.example.com.',
  ],
  ["commands", tooMany, "Commands: these are too many. 50 are possible."],
  ["read", tooMany, "May also read: these are too many. 50 are possible."],
  ["websites", tooMany, "Websites: these are too many. 50 are possible."],
] as const) {
  test("runner refusal at " + name + " " + problem.slice(0, 40), () => {
    const { show, one, press, calls, active } = pretendDesktop();
    show(rules(1));
    const field = one("u-" + name);
    field.value = value;
    const edited = { ...typed, [name]: value };
    press("Continue");
    expect(calls.at(-1)?.content).toEqual({ number: 1, rules: edited });
    show(rules(3, { typed: edited, problem }));
    expect(field.value).toBe(value);
    const now = {
      from: "main",
      prepare: "nothing",
      commands: "go test *",
      read: "nothing",
      websites: "none",
    }[name];
    expect(one("u-problem").textContent).toBe(
      `${problem} Nothing was saved. What counts now: ${now}`,
    );
    expect(field.getAttribute("aria-invalid")).toBe("true");
    expect(active() === field).toBe(true);
    expect(one("u-problem").parent === field.parent).toBe(true);
    show(rules(5, { typed: edited }));
    expect(field.getAttribute("aria-invalid")).not.toBe("true");
    const above = one("rules").children;
    expect(above.indexOf(one("u-problem"))).toBe(above.length - 2);
  });
}

for (const [name, what, most] of [
  ["minutes", "minutes for a run", 240],
  ["cost", "US$ for a run", 50],
  ["day", "US$ a day", 200],
] as const) {
  test("the runner decides every " + name + " refusal", () => {
    const { show, one, press, calls, active } = pretendDesktop();
    show(limits(1));
    expect(one("l-risks").children.map((p) => p.textContent)).toEqual(warnings);
    expect(one("l-" + name + "-hint").textContent).toContain("At most " + most);
    let number = 1;
    const invalid = ["", "0", "-1", "1.5", "ten", String(most + 1)];
    if (name === "day") invalid.push("9");
    for (const value of invalid) {
      const field = one("l-" + name);
      field.value = value;
      press("l-save");
      const edited = { ...amounts, [name]: value };
      expect(calls.at(-1)?.content).toEqual({ number, limits: edited });
      const problem =
        value === "9"
          ? "A day can't have less than one run. Otherwise, no agent could ever start."
          : `The ${what} must be a whole number from 1 to ${most}.`;
      number += 2;
      show(limits(number, { typed: edited, problem }));
      expect(field.value).toBe(value);
      expect(one("l-problem").textContent).toBe(problem);
      expect(field.getAttribute("aria-invalid")).toBe("true");
      expect(active() === field).toBe(true);
      expect(one("l-problem").parent === field.parent).toBe(true);
      expect(one("l-" + name + "-hint").textContent).toContain(
        "Now " + amounts[name] + ".",
      );
    }
  });
}

test("new limits keep the edit and require a fresh yes", () => {
  const { show, one, press, calls, wait } = pretendDesktop();
  show(limits(1));
  one("l-cost").value = "12";
  show(limits(1));
  press("l-save");
  expect(calls.at(-1)?.content).toEqual({
    number: 1,
    limits: { ...amounts, cost: "12" },
  });
  show(
    limits(3, {
      typed: { ...amounts, minutes: "30", cost: "12" },
      news: "Now they are 30 minutes and US$15 for a run, US$50 a day for all runs on this computer.",
    }),
  );
  expect(one("l-news").textContent).toContain("US$15");
  expect(one("l-minutes").value).toBe("30");
  expect(one("l-cost").value).toBe("12");
  press("l-save");
  expect(calls).toHaveLength(2);
  wait();
  press("l-back");
  expect(calls.at(-1)?.content).toEqual({ number: 3, limits: null });
});

test("check programs on arrival, after failure and after a change", () => {
  const { show, one, press, calls } = pretendDesktop();
  show(setup);
  press("s-again");
  expect(calls).toHaveLength(1);
  show({ ...setup, setup: { state: "failed", text: "No answer", lines: [] } });
  expect(one("s-text").textContent).toBe("No answer");
  press("s-again");
  expect(calls.at(-1)?.request).toBe("own_setup");
  const line = { name: project, text: "missing", help: "git", can: [] };
  show({ ...setup, setup: { state: "done", lines: [line], tools: true } });
  expect(one("s-lines").textContent).toContain(project + "Not ready");
  one("s-lines").children[0]?.children[1]?.fire("click");
  expect(calls.at(-1)?.content).toEqual({ what: "git" });
  show({
    ...setup,
    setup: {
      state: "done",
      good: true,
      lines: [
        { ...line, text: "found", good: true, help: "" },
        { ...line, word: "Optional" },
      ],
    },
  });
  expect(one("s-lines").children.map((p) => p.textContent)).toEqual([
    project + "Readyfound",
    project + "OptionalmissingOpen instructions",
  ]);
  press("s-back");
  expect(calls.at(-1)?.content).toEqual({ open: false });
});

for (const [view, id, area] of [
  [rules(1), "Continue", "u-problem"],
  [limits(1), "l-save", "l-problem"],
  [question(1), "a-yes", "allow"],
  [risks, "k-yes", "risks"],
  [list, "f-limits", "f-text"],
  [{ ...setup, setup: { state: "failed", lines: [] } }, "s-again", "s-text"],
  [list, "r-yes", "forbid"],
] as const) {
  test("a lost answer for " + id + " stays on this visit only", async () => {
    const { show, one, press, calls, wait } = pretendDesktop();
    show(view);
    if (id === "r-yes")
      one("f-list")
        .children[0]?.children.at(-1)
        ?.children.at(-1)
        ?.fire("click");
    wait();
    press(id);
    press(id);
    expect(calls).toHaveLength(2);
    calls.at(-1)?.fail("Lost answer");
    await Promise.resolve();
    expect(one(area).textContent).toContain("Lost answer");
    press(id);
    show(list);
    calls.at(-1)?.fail("Old answer");
    await Promise.resolve();
    expect(one("f-text").textContent).not.toContain("Old answer");
  });
}

test("Back can leave a draft even when the save never answers", () => {
  const { show, one, press, calls } = pretendDesktop();
  show(limits(1));
  one("l-day").value = "28";
  press("l-save");
  press("l-back");
  expect(calls.at(-1)?.content).toEqual({ number: 1, limits: null });
  show(list);
  show(limits(3));
  expect(one("l-day").value).toBe("50");
  show(rules(4));
  one("u-from").value = "mine";
  press("Continue");
  press("u-back");
  expect(calls.at(-1)?.content).toEqual({ number: 4, rules: null });
});

test("a refusal after another edit shows the latest confirmed branch", () => {
  const { show, one, press } = pretendDesktop();
  show(rules(1));
  expect(one("u-about").textContent).toContain("These rules count now.");
  one("u-from").value = "mine";
  press("Continue");
  show(risks);
  const newer = {
    news: "The rules were changed in the meantime, so nothing was saved.",
    changed: [{ name: "Starts from", value: "theirs" }],
    typed: { ...typed, from: "mine" },
  };
  show(rules(5, newer));
  press("Continue");
  show(
    rules(7, {
      ...newer,
      problem: 'Starts from: the project has no branch named "mine".',
    }),
  );
  expect(one("u-problem").textContent).toContain("counts now: theirs");
  expect(one("u-problem").textContent).not.toContain("main");
  expect(one("u-from").value).toBe("mine");
});

test("a press that didn't work says so once, beside what was pressed", async () => {
  const { show, press, calls, one, parts } = pretendDesktop();
  show({
    page: "setup",
    setup: {
      state: "done",
      good: false,
      lines: [{ name: "Git", text: "missing", help: "git", can: [] }],
    },
  });
  const help = parts.find((p) => p.id === "s-lines")?.find("button")[0];
  for (const click of [
    () => press("s-again"),
    () => press("s-back"),
    () => help?.fire("click"),
  ]) {
    const before = calls.length;
    click();
    expect(calls).toHaveLength(before + 1);
    calls.at(-1)?.fail("not possible now");
    await Promise.resolve();
    await Promise.resolve();
    expect(one("s-text").textContent).toBe("One moment. Then try it again.");
    expect(one("menu-problem").hidden).toBe(true);
    one("s-text").textContent = "";
  }
});
