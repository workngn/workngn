import { describe, expect, test } from "vitest";
import { readRelease } from "../src/content.ts";

const file = "0.1.0.md";
const entry = (lines: string[], body = "Find any message.") =>
  ["---", ...lines, "---", "", body, ""].join("\n");

describe("a release", () => {
  const change = "change: Search | Find any message.";
  const lines = [
    "date: 2027-06-01",
    "summary: The first version: small.",
    "change: Chat | Talk in channels.",
    change,
    "picture: channel | The channel #app",
    "download: macOS | https://example.com/app.dmg",
    "download: Windows | https://example.com/app.exe",
  ];

  test("has a version, a date, key changes, a picture, downloads and a longer text", () => {
    expect(readRelease(file, entry(lines))).toEqual({
      version: "0.1.0",
      date: "2027-06-01",
      summary: "The first version: small.",
      changes: [
        { title: "Chat", text: "Talk in channels." },
        { title: "Search", text: "Find any message." },
      ],
      picture: { name: "channel", alt: "The channel #app" },
      downloads: [
        { name: "macOS", address: "https://example.com/app.dmg" },
        { name: "Windows", address: "https://example.com/app.exe" },
      ],
      body: "Find any message.",
    });
  });

  test.each([
    ["first.md", entry(lines), "name must be a version, such as 0.1.0.md"],
    [file, "Find any message.", "must start with a line of three dashes"],
    [file, "---\ndate: 2027-06-01\n", "has no second line of three dashes"],
    [file, entry(["Search"]), '"Search" must look like "name: text"'],
    [file, entry(lines.slice(1)), '"date" is missing'],
    [file, entry(["date: 2027-02-30"]), "2027-02-30 isn't a real date"],
    [file, entry([...lines, "sumary: S"]), '"sumary" isn\'t known'],
    [file, entry([...lines, "summary: Again"]), '"summary" is there twice'],
    [file, entry(lines, ""), "has no text"],
    [file, entry(lines.slice(0, 2)), "1 to 7 key changes"],
    [file, entry([...lines, ...Array(6).fill(change)]), "and has 8"],
    [
      file,
      entry([...lines, "change: Files"]),
      '"Files" must look like "Title | One sentence."',
    ],
    [
      file,
      entry([...lines, "download: Linux"]),
      '"Linux" must look like "macOS | https://…"',
    ],
    [
      file,
      entry([...lines, "download: Linux | http://example.com/app"]),
      "must look like",
    ],
  ])("%s is refused with a clear message (case %#)", (name, text, message) => {
    expect(() => readRelease(name, text)).toThrow(`${name}: `);
    expect(() => readRelease(name, text)).toThrow(message);
  });
});
