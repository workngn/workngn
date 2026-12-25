import { readdirSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { readEntry, readRelease } from "../src/entries.ts";
import { releaseNotes } from "../src/releaseNotes.ts";

const entry = (file: string, title: string, labels: string, order = 0) =>
  readEntry(
    file,
    `---\ntitle: ${title}\nlabels: ${labels}\nsummary: About ${title}.\norder: ${order}\n---\n\nMore.\n`,
  );
const about = "Get VERSION.\n";
const all = [
  entry("2027-03-02-files.md", "Files", "New"),
  entry("2027-03-01-chat.md", "Chat", "New, Improved", 1),
  entry("2027-03-01-calm.md", "Calm", "Improved", 2),
];

test("the first version has every entry, under its first label", () => {
  const notes = releaseNotes("0.1.0", about, all, new Set(), "2027-03-05");
  expect(notes).toBe(`---
date: 2027-03-05
summary: The first version.
---

Get 0.1.0.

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
  const notes = releaseNotes("0.2.0", about, all, before, "2027-03-05");
  expect(notes).toContain("the version before: 1 change.");
  expect(notes).toContain("**Files.**");
  expect(notes).not.toContain("Chat");
  expect(notes).not.toContain("Improved");
});

test("a version without anything new is refused", () => {
  const before = new Set(all.map((one) => `${one.date}-${one.slug}.md`));
  expect(() => releaseNotes("0.2.0", about, all, before, "2027-03-05")).toThrow(
    "nothing new",
  );
});

const written = (summary: string, notes = "") =>
  releaseNotes(
    "0.1.0",
    about,
    [
      ...all,
      readEntry(
        "2027-03-03-app.md",
        `---\ntitle: The app\nlabels: Fixed\nsummary: ${summary}\n${notes}\n---\n\nMore.\n`,
      ),
    ],
    new Set(),
    "2027-03-05",
  );

test("what was true only on its day needs other words, or stays out", () => {
  for (const summary of [
    "There is no download yet.",
    "Agents can't use it yet.",
    "It will come.",
  ])
    expect(() => written(summary)).toThrow("2027-03-03-app.md");
  expect(written("It will come.", "notes: **The app.** It's here.")).toContain(
    "## Fixed\n\n- **The app.** It's here.\n",
  );
  expect(written("It will come.", "notes: none")).not.toContain("Fixed");
  expect(() => written("Fine.", "notes: It will come.")).toThrow('"will"');
});

// So that an entry is corrected when it's written, and not on the day of a release.
test("the real changelog makes notes", () => {
  const folder = `${import.meta.dirname}/../content/changelog`;
  const entries = readdirSync(folder).map((name) =>
    readEntry(name, readFileSync(`${folder}/${name}`, "utf8")),
  );
  const notes = releaseNotes("0.1.0", about, entries, new Set(), "2027-03-05");
  expect(notes).not.toContain("download yet");
});
