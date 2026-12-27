import { expect, test } from "vitest";
import { type PickedFile, readFolder, readGitHub } from "./skillFolder";

const main = "\ufeff---\r\nname: invoice\r\n---\r\nSee items.csv.\r\n";
const picked = (path: string, text: string): PickedFile => {
  const bytes = new TextEncoder().encode(text);
  return {
    path: `invoice/${path}`,
    size: bytes.length,
    read: async () => bytes.buffer,
  };
};

test("each file of a skill keeps its line ends and its first sign", async () => {
  const files = [
    { path: "items.csv", text: "\ufeffitem,price\r\npen,2\r\n" },
    { path: "note.txt", text: "  one\ntwo  \n\n" },
  ];
  const all = [{ path: "SKILL.md", text: main }, ...files];
  const content = { instructions: "See items.csv.", files };
  const found = { ok: true, found: { name: "invoice", content } };
  expect(
    await readFolder(all.map(({ path, text }) => picked(path, text))),
  ).toMatchObject(found);
  expect(
    await readGitHub({
      folder: "invoice",
      source: "",
      files: all,
      leftOut: [],
    }),
  ).toMatchObject(found);
});

test.each([
  ["Notes.md", "notes.md", "Notes.md and notes.md"],
  ["forms/a.txt", "Forms/b.txt", "forms and Forms"],
])("%s and %s are refused before the review", async (one, other, names) => {
  const files = [
    picked("SKILL.md", main),
    picked(one, "a"),
    picked(other, "b"),
  ];
  expect(await readFolder(files)).toEqual({
    ok: false,
    message: `${names} have the same name on a Mac or on Windows. Rename one, then choose the folder again.`,
  });
});
