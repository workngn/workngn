import { expect, test } from "vitest";
import {
  isScript,
  type PickedFile,
  readFolder,
  readGitHub,
  readHeader,
} from "./skillFolder";

const file = (path: string, text: string | Uint8Array): PickedFile => {
  const bytes =
    typeof text === "string" ? new TextEncoder().encode(text) : text;
  return {
    path,
    size: bytes.length,
    read: async () => bytes.slice().buffer as ArrayBuffer,
  };
};

test("a folder becomes a skill, and what is left out is named", async () => {
  const header =
    "---\nname: tests\ndescription: When you test.\nallowed-tools: Bash\n---\n";
  const result = await readFolder([
    file("my-folder/scripts/run.sh", "echo hi\r\n"),
    file("my-folder/SKILL.md", `${header}\r\n# How\n\nTest it.\n`),
    file("my-folder/.git/config", "x"),
    file("my-folder/.git/objects/ab", "x"),
    file("my-folder/.env", "KEY=1"),
    file("my-folder/picture.png", new Uint8Array([0x89, 0x50, 0xff, 0])),
    file("my-folder/Übersicht.md", "x"),
    file("my-folder/large.txt", "a".repeat(200_001)),
    file("my-folder/Notes.md", ""),
  ]);
  expect(result).toEqual({
    ok: true,
    found: {
      folder: "my-folder",
      name: "tests",
      content: {
        description: "When you test.",
        instructions: "# How\n\nTest it.",
        files: [
          { path: "Notes.md", text: "" },
          { path: "scripts/run.sh", text: "echo hi\r\n" },
        ],
      },
      leftOut: [
        { path: ".git/", why: "hidden" },
        { path: ".env", why: "hidden" },
        {
          path: "Übersicht.md",
          why: "its name doesn't work on every computer",
        },
        { path: "large.txt", why: "larger than 200 kB" },
        { path: "picture.png", why: "not text" },
      ],
      unused: ["allowed-tools"],
    },
  });
});

test("a folder from GitHub is read in the same way", async () => {
  const files = [
    { path: "SKILL.md", text: "---\nname: tests\n---\nTest it. Ü" },
    { path: "run.sh", text: "" },
  ];
  const leftOut = [{ path: "a.md", why: "not_plain" as const }];
  const from = { folder: "my-folder", source: "", files, leftOut };
  expect(await readGitHub(from)).toMatchObject({
    ok: true,
    found: {
      name: "tests",
      content: { instructions: "Test it. Ü", files: [files[1]] },
      leftOut: [{ path: "a.md", why: expect.stringContaining("a link") }],
    },
  });
  expect(await readGitHub({ ...from, files: [] })).toMatchObject({ ok: false });
});

test("a folder that isn't a skill says why", async () => {
  const deeper = [file("a/b/SKILL.md", "x")];
  expect(await readFolder(deeper)).toMatchObject({ ok: false });
  expect(await readFolder([])).toMatchObject({ ok: false });
  const many = Array.from({ length: 51 }, (_, i) => file(`a/${i}.md`, "x"));
  expect(await readFolder([file("a/SKILL.md", "x"), ...many])).toEqual({
    ok: false,
    message: "This folder has 51 files besides SKILL.md. A skill can have 50.",
  });
  const gone = { ...file("a/SKILL.md", "x"), read: () => Promise.reject() };
  expect(await readFolder([gone])).toMatchObject({
    message: "SKILL.md can't be read. Choose the folder again.",
  });
});

test.each([
  ["name: a\ndescription: One two", "One two"],
  ["description: One: two # a note", "One: two"],
  ['description: "One \\"two\\" # three"', 'One "two" # three'],
  ["description: 'It''s one'", "It's one"],
  ["description: >-\n  One\n  two\n\n  three\nname: a", "One two three"],
  ["description: |\n  One\n  two", "One two"],
  ["description: One\n  two", "One two"],
  ["# description: no\nname: a", ""],
])("the sentence in %j", (header, want) => {
  const read = readHeader(`---\n${header}\n---\nText`);
  expect(read.description).toBe(want);
  expect(read.rest).toBe("Text");
});

test("a file without a header is only instructions", () => {
  expect(readHeader("Text\n---\nname: a\n---\n")).toEqual({
    name: "",
    description: "",
    unused: [],
    rest: "Text\n---\nname: a\n---",
  });
});

test("everything besides .md and .txt counts as a script", () => {
  const scripts = ["run.sh", "Makefile", "a.md.py", "md"];
  for (const path of scripts) expect(isScript({ path, text: "" })).toBe(true);
  for (const path of ["a.md", "docs/B.TXT"])
    expect(isScript({ path, text: "" })).toBe(false);
});

test("an oversized SKILL.md says how large it may be", async () => {
  expect(
    await readFolder([file("notes/SKILL.md", "a".repeat(200_001))]),
  ).toEqual({
    ok: false,
    message: "SKILL.md is larger than 200 kB.",
  });
});
