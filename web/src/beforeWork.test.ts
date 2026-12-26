import { expect, test } from "vitest";
import { beforeWork, folderLines } from "./beforeWork";
import type { Computer, Folder, ToolOnComputer } from "./computers";
import type { Project } from "./projects";

const claude = {
  tool: "claude",
  model: "",
  level: "",
  state: "ready",
  version: "2.1.400",
  key: "there",
} as const;
const checkedAt = "2027-01-02T14:02:00";
const tools: NonNullable<Computer["tools"]> = {
  git: "ready",
  tools: [claude],
  checkedAt,
};

/** The same, with something else about Claude Code. */
const but = (change: Partial<ToolOnComputer>) => ({
  tools: { ...tools, tools: [{ ...claude, ...change }] },
});
const computer = {
  id: "c1",
  name: "Bo's Mac",
  status: "online",
  tools,
} as unknown as Computer;
const project = { id: "p1", name: "Checkout", prefix: "PAY" } as Project;
const other = { id: "p2", name: "Web app", prefix: "APP" } as Project;
const folder = { projectId: "p1", removed: false } as Folder;

/** The steps as short lines: done, next or later, and what the next one says. */
function steps(now: Partial<Computer> | undefined, folders = [folder]) {
  const list = beforeWork(now && { ...computer, ...now }, folders, [project]);
  return list.map(({ name, state, lines }) =>
    [state, name, ...lines.map((line) => line.command ?? line.text)].join(": "),
  );
}

test("nothing is missing", () => {
  expect(steps({})).toEqual([]);
});

test("without a computer, that comes first", () => {
  for (const none of [undefined, { status: "disconnected" } as const]) {
    expect(steps(none)).toEqual([
      expect.stringMatching(/^next: Connect a computer: /),
      "later: Bring the computer online",
      "later: Install Git and Claude Code",
      "later: Approve a folder for a project",
    ]);
  }
});

test("a computer that is offline", () => {
  expect(steps({ status: "offline" })).toEqual([
    "done: Connect a computer",
    "next: Bring the computer online: workbench-runner run",
    "done: Install Git and Claude Code",
    "done: Approve a folder for a project",
    "done: Save an API key for Claude Code",
  ]);
});

test("missing programs, or an answer that we don't know", () => {
  expect(steps({ tools: { ...tools, git: "missing" } })[2]).toBe(
    "next: Install Git and Claude Code: Git isn't installed.",
  );
  expect(steps({ tools: undefined })[2]).toMatch(/^next: .*don't know yet/);
  expect(steps(but({ state: "unknown" }))[2]).toMatch(
    /^next: .*couldn't check Claude Code/,
  );
});

test("a version that can't use Claude Code yet asks for nothing about it", () => {
  const found = but({ state: "found", key: "unsupported" });
  expect(steps(found)).toEqual([]);
  expect(steps(found, [])[3]).toMatch(/^next: Approve a folder/);
  const noGit = { tools: { ...found.tools, git: "missing" as const } };
  expect(steps(noGit)[2]).toBe(
    "next: Install Git and Claude Code: Git isn't installed.",
  );
});

test("a folder that was removed doesn't count", () => {
  for (const folders of [[], [{ ...folder, removed: true }]]) {
    expect(steps({}, folders)[3]).toMatch(
      /^next: Approve a folder for a project: .*: workbench-runner allow PAY \.$/,
    );
  }
});

test("the command names a real project, first one without a folder", () => {
  const words = (...all: [Parameters<typeof folderLines>[0], Folder[]]) =>
    folderLines(...all, undefined, false).map(
      (line) => line.command ?? line.text,
    );
  const app = (name: string) =>
    expect.stringMatching(`“This Computer…”.*top folder of ${name}'s main`);
  expect(words([project], [])).toEqual([
    app("Checkout"),
    "workbench-runner allow PAY .",
  ]);
  expect(words([project, other], [folder])).toEqual([
    app("Web app"),
    "workbench-runner allow APP .",
  ]);
  expect(words([project], [folder])).toEqual([]);
  expect(words([project, other], [])).toEqual([
    app("Checkout"),
    "workbench-runner allow PAY .",
    "For another project, use its prefix in the top folder of its main Git copy.",
  ]);
  expect(words([], [])).toEqual(["Create a project first."]);
  expect(words(undefined, []).join()).not.toContain("workbench-runner");
});

test("inside the app, nobody is sent to a terminal", () => {
  const [line, ...more] = folderLines(
    [project, other],
    [],
    { channel: "beta" },
    true,
  );
  expect(line?.text).toContain("In the Workngn Beta app");
  expect(line?.command).toBeUndefined();
  expect(more).toEqual([]);
});

test("the key comes last, and only if the runner can keep one", () => {
  const missing = but({ key: "missing" });
  expect(steps(missing)[4]).toBe(
    "next: Save an API key for Claude Code: workbench-runner key",
  );
  expect(steps(missing, [])[4]).toBe("later: Save an API key for Claude Code");
  expect(steps(but({ key: "unknown" }))[4]).toMatch(/^next/);
  expect(steps(but({ key: "unsupported" }))).toEqual([]);
});

test("the commands name the runner that this computer has", () => {
  for (const [channel, name] of [
    ["beta", "workbench-runner-beta"],
    ["canary", "workbench-runner-canary"],
  ] as const) {
    expect(steps({ channel, status: "offline" })[1]).toContain(`: ${name} run`);
    expect(steps({ channel }, [])[3]).toContain(`: ${name} allow PAY .`);
    expect(steps({ ...but({ key: "missing" }), channel })[4]).toContain(
      `: ${name} key`,
    );
  }
});
