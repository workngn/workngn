import { expect, test } from "vitest";
import { readEntry, readRelease } from "../src/entries.ts";
import { releaseNotes } from "../src/releaseNotes.ts";

const entry = (file: string, title: string, labels: string, order = 0) =>
  readEntry(
    file,
    `---\ntitle: ${title}\nlabels: ${labels}\nsummary: About ${title}.\norder: ${order}\n---\n\nMore.\n`,
  );
const all = [
  entry("2027-03-02-files.md", "Files", "New"),
  entry("2027-03-01-chat.md", "Chat", "New, Improved", 1),
  entry("2027-03-01-calm.md", "Calm", "Improved", 2),
];

test("the first version has every entry, under its first label", () => {
  const notes = releaseNotes(all, new Set(), "2027-03-05");
  expect(notes).toBe(`---
date: 2027-03-05
summary: The first version.
---

## New

- **Chat.** About Chat.
- **Files.** About Files.

## Improved

- **Calm.** About Calm.
`);
  // The website can show it as it is.
  expect(readRelease("0.1.0.md", notes).date).toBe("2027-03-05");
});

test("a later version has only what is new", () => {
  const before = new Set(["2027-03-01-chat.md", "2027-03-01-calm.md"]);
  const notes = releaseNotes(all, before, "2027-03-05");
  expect(notes).toContain("the version before: 1 change.");
  expect(notes).toContain("**Files.**");
  expect(notes).not.toContain("Chat");
  expect(notes).not.toContain("Improved");
});

test("a version without anything new is refused", () => {
  const before = new Set(all.map((one) => `${one.date}-${one.slug}.md`));
  expect(() => releaseNotes(all, before, "2027-03-05")).toThrow("nothing new");
});
