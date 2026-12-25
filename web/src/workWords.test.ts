import { expect, test } from "vitest";
import type { Work } from "./tickets";
import { workWords } from "./workWords";

const work: Work = {
  folder: "APP-1-1",
  branch: "agent/APP-1-1",
  commit: "abc",
  saved: true,
  files: 1,
  hidden: 0,
  leftOut: [],
  hooks: [],
  unclear: [],
};
const words = (change: Partial<Work>) => workWords({ ...work, ...change });

test("the first line is short, and the warning to read the changes stays", () => {
  expect(words({}).line).toBe("Changed 1 file. Nothing is merged yet.");
  expect(words({}).careful).toEqual([]);
  expect(words({}).notes.join()).toContain("Read the changes before you run");
  expect(words({ files: 0 }).line).toBe("It changed no files.");
  expect(words({ files: 0 }).notes.join()).not.toContain("Read the changes");
});

test("what Git would start, and what isn't on the branch, is named", () => {
  const { careful, notes } = words({
    hooks: [".husky/pre-commit"],
    unclear: ["diff.external"],
    hidden: 2,
    leftOut: ["shared.txt"],
  });
  expect(careful.join()).toContain(".husky/pre-commit");
  expect(careful.join()).toContain("diff.external");
  expect(notes.join()).toContain("2 new files");
  expect(notes.join()).toContain("shared.txt");
});

test("a file with a key is named, with where it is", () => {
  const { line, notes } = words({ files: 0, secret: ["config.txt"] });
  expect(line).toBe("Nothing new is on the branch.");
  expect(notes.join()).toMatch(/hold a key .*: config\.txt\. They are only in/);
  expect(words({ secret: ["config.txt"] }).line).toContain("Changed 1 file");
});

test("work that isn't saved is never called a branch", () => {
  const unsaved = words({ saved: false, branch: "", files: 0 });
  expect(unsaved.line).toBe("Its work isn't saved on a branch yet.");
  expect(unsaved.notes.join()).toContain("still in the folder");
  const lost = words({
    saved: false,
    branch: "",
    files: 0,
    onlyInFolder: "secrets_lost",
  });
  expect(lost.line).toContain("only in the folder");
  expect(lost.notes.join()).toContain("doesn't know the secrets any more");
  expect(lost.notes.join()).not.toContain("tries again");
});
