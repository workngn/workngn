import { readdirSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { type Block, type Inline, readMessage } from "./formatting";

const folder = "src/testdata/elsewhere";
const files = readdirSync(folder, { recursive: true, encoding: "utf8" });

const text = (...parts: Inline[]): Block => ({ kind: "text", parts });
const list = (...items: string[]): Block => ({
  kind: "list",
  items: items.map((item) => [text(item)]),
});
const link = (address: string, name = address): Inline => ({
  kind: "link",
  address,
  parts: [name],
  site: undefined,
});

const formatted: Record<string, Block[]> = {
  "github-pr": [
    text({ kind: "bold", parts: ["Why"] }),
    {
      kind: "list",
      items: [
        [text("Fix ", { kind: "code", text: "row_id" })],
        [text("Keep ", { kind: "italics", parts: ["all"] }, " rows")],
      ],
    },
  ],
  "github-review": [
    {
      kind: "numbers",
      items: [
        {
          number: "1.",
          blocks: [
            text("Review"),
            { kind: "quote", blocks: [text("Wait for Mira")] },
          ],
        },
        { number: "2.", blocks: [text("Send")] },
      ],
    },
  ],
  "github-example": [
    { kind: "code", label: "md", text: "```ts\nload_row()\n```" },
  ],
  "github-code": [
    {
      kind: "numbers",
      items: [
        {
          number: "1.",
          blocks: [
            text("Verify"),
            { kind: "code", label: "sh", text: "ls *.ts" },
          ],
        },
      ],
    },
  ],
  "gitlab-quote": [
    {
      kind: "quote",
      blocks: [text("Pipeline failed"), list("Compile", "Publish")],
    },
    text("Retry tomorrow"),
  ],
  "gitlab-task": [list("[x] Run tests", "[ ] Ask Oren")],
  "gitlab-link": [
    text("See ", link("https://example.com/elm/-/jobs/38", "build 38")),
  ],
  "editor-inline": [
    text("Type ", { kind: "code", text: "```" }, " to close the sample."),
  ],
  "mail-brackets": [
    text("See [", link("https://example.com/tags[a,b]"), "]. Then reply."),
  ],
  "mail-comma": [
    text(
      "Open ",
      link("https://example.com/runs(1,2)"),
      ", then choose Retry.",
    ),
  ],
  "mail-reply": [
    text("On Friday Mira wrote:"),
    { kind: "quote", blocks: [text("Can we ship?")] },
    text("Yes, after lunch."),
  ],
  "mail-end": [text("Archive: ", link("https://example.com/a,b."))],
  "terminal-mixed": [
    text({ kind: "bold", parts: ["Run"] }, " cp src/**/*.ts test/*_spec.*"),
  ],
};

test("all forty pastes are present", () => {
  expect(files).toHaveLength(40);
});

for (const file of files) {
  const name = file.replace(".txt", "");
  test(name, () => {
    const typed = readFileSync(`${folder}/${file}`, "utf8").trimEnd();
    expect(readMessage(typed)).toEqual(formatted[name] ?? [text(typed)]);
  });
}

test("stars around a file name before an extension stay in the pattern", () => {
  const command = "cp *test*.ts dist/";
  expect(readMessage(command)).toEqual([text(command)]);
});

test("a bracket within a path does not cut off the rest of the address", () => {
  const url = "https://example.com/export/a]b";
  expect(readMessage(url)).toEqual([text(link(url))]);
});

test("bold and italics next to a slash or a dot still work", () => {
  const bold: Inline = { kind: "bold", parts: ["no"] };
  expect(readMessage("yes/**no**")).toEqual([text("yes/", bold)]);
  expect(readMessage("Say **no**. Then *no*.")).toEqual([
    text("Say ", bold, ". Then ", { kind: "italics", parts: ["no"] }, "."),
  ]);
});

test("an address in brackets leaves all of them outside", () => {
  const url = "https://example.com/a";
  for (const [before, after] of [
    ["[", "]"],
    ["[[", "]]"],
    ["[see ", "], and more"],
  ] as const)
    expect(readMessage(before + url + after)).toEqual([
      text(before, link(url), after),
    ]);
});
