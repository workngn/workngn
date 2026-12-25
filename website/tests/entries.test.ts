import { describe, expect, test } from "vitest";
import { inOrder, readEntry, readRelease } from "../src/entries.ts";

const file = "2027-03-01-search.md";
const entry = (lines: string[], body = "Find any message.") =>
  ["---", ...lines, "---", "", body, ""].join("\n");
const good = [
  "title: Search messages",
  "labels: New, Fixed",
  "summary: Find an old message by its words.",
];

describe("a changelog entry", () => {
  test("gets its date and address from the file's name", () => {
    expect(readEntry(file, entry(good))).toEqual({
      date: "2027-03-01",
      slug: "search",
      title: "Search messages",
      labels: ["New", "Fixed"],
      summary: "Find an old message by its words.",
      order: 0,
      body: "Find any message.",
    });
  });

  test("keeps a colon in the title", () => {
    const lines = ["title: Search: now with dates", ...good.slice(1)];
    expect(readEntry(file, entry(lines)).title).toBe("Search: now with dates");
  });

  test.each([
    ["search.md", entry(good), "name must look like 2027-03-01-short-name.md"],
    ["2027-03-01-Search.md", entry(good), "name must look like"],
    ["2027-02-30-search.md", entry(good), "2027-02-30 isn't a real date"],
    [file, "Find any message.", "must start with a line of three dashes"],
    [file, "---\ntitle: Search\n", "has no second line of three dashes"],
    [file, entry(["Search"]), '"Search" must look like "name: text"'],
    [file, entry(good.slice(1)), '"title" is missing'],
    [file, entry(["title:", ...good.slice(1)]), '"title" is empty'],
    [file, entry([...good, "tilte: Search"]), '"tilte" isn\'t known'],
    [file, entry([...good, "title: Again"]), '"title" is there twice'],
    [
      file,
      entry([good[0] ?? "", "labels: Nwe", good[2] ?? ""]),
      '"Nwe" isn\'t a label. Use New, Improved or Fixed',
    ],
    [file, entry([...good, "order: first"]), '"order" must be a whole number'],
    [file, entry(good, ""), "has no text"],
  ])("%s is refused with a clear message (case %#)", (name, text, message) => {
    expect(() => readEntry(name, text)).toThrow(`${name}: `);
    expect(() => readEntry(name, text)).toThrow(message);
  });
});

describe("the order of entries", () => {
  const make = (name: string, order?: number) =>
    readEntry(name, entry(order ? [...good, `order: ${order}`] : good));

  test("is newest first, and by number within a day", () => {
    const entries = [
      make("2027-03-01-one.md", 1),
      make("2027-03-02-three.md"),
      make("2027-03-01-two.md", 2),
    ];
    expect(inOrder(entries).map((one) => one.slug)).toEqual([
      "three",
      "two",
      "one",
    ]);
  });

  test("must be clear within a day", () => {
    const entries = [make("2027-03-01-one.md"), make("2027-03-01-two.md")];
    expect(() => inOrder(entries)).toThrow(
      '"one" and "two" have the same date. Give each its own "order"',
    );
  });

  test("refuses the same address twice, because one would hide the other", () => {
    const entries = [make("2027-03-01-one.md"), make("2027-03-02-one.md")];
    expect(() => inOrder(entries)).toThrow(
      'Two changelog entries have the address "one"',
    );
  });
});

describe("a release", () => {
  const lines = [
    "date: 2027-06-01",
    "summary: The first version.",
    "download: macOS | https://example.com/app.dmg",
    "download: Windows | https://example.com/app.exe",
  ];

  test("has a version, a date, notes and downloads", () => {
    expect(readRelease("0.1.0.md", entry(lines))).toEqual({
      version: "0.1.0",
      date: "2027-06-01",
      summary: "The first version.",
      downloads: [
        { name: "macOS", address: "https://example.com/app.dmg" },
        { name: "Windows", address: "https://example.com/app.exe" },
      ],
      body: "Find any message.",
    });
  });

  test.each([
    ["first.md", entry(lines), "name must be a version, such as 0.1.0.md"],
    ["0.1.0.md", entry(lines.slice(1)), '"date" is missing'],
    [
      "0.1.0.md",
      entry([...lines, "download: Linux"]),
      '"Linux" must look like "macOS | https://…"',
    ],
    [
      "0.1.0.md",
      entry([...lines, "download: Linux | http://example.com/app"]),
      "must look like",
    ],
  ])("%s is refused with a clear message (case %#)", (name, text, message) => {
    expect(() => readRelease(name, text)).toThrow(`${name}: `);
    expect(() => readRelease(name, text)).toThrow(message);
  });
});
