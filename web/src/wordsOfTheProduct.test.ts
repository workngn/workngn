import { deepStrictEqual } from "node:assert";
import { readdirSync, readFileSync } from "node:fs";
import { test } from "vitest";

test("run labels use the state names in section 7 of Features", () => {
  const features = readFileSync("../docs/features.md", "utf8");
  const section = features.split("**States of a run**")[1];
  const table = section?.trim().split("\n\n")[0];
  const names = table
    ?.split("\n")
    .slice(2)
    .map((row) => row.split("|")[1]?.trim());
  const parts = readFileSync("src/design/parts.tsx", "utf8");
  const declaration = parts.split("export const runStates =")[1];
  const states = declaration?.split("} as const")[0];
  // Unknown means the server could not tell us the state.
  const labels = Array.from(
    states?.matchAll(/word: "([^"]+)"/g) ?? [],
    (m) => m[1],
  );
  deepStrictEqual(labels, [...new Set(names), "Unknown"]);
});

// From docs/brand.md, Voice and Words. Only words that are never right in a text for people. Others, such as "task"
// or "session", have good uses too, so a person has to judge them.
const rules: [RegExp, string][] = [
  [/\b(chat ?rooms?|reply chains?)\b/i, "channel or thread"],
  [/\b(bots?|copilots?|AI employees?|digital workers?)\b/i, "agent"],
  [/\blog[ -]?in\b/i, "sign in"],
  [/\bonboarding\b/i, "invite link"],
  [
    /\b(magic|supercharge|seamless|effortless|revolutionary|10x)\b/i,
    "say what it does",
  ],
  [/\b(e\.g|i\.e|etc|vs|approx|incl|esp|excl)\./i, "spell it out"],
  [/[a-z]!(\s|$)/i, "no exclamation marks"],
  [/\b(oops|I['’]m excited)\b/i, "say what happened"],
  [/\byou (forgot|failed|made a mistake)\b|your fault/i, "never blame"],
];

// Read quoted copy (including templates) and plain JSX children. Ignore comments.
function check(file: string, source = readFileSync(file, "utf8")) {
  const problems: string[] = [];
  // The negative lookbehinds exclude (?!`) in Markdown patterns and arrows.
  const tokens =
    /\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\\n])*"|(?<![\w])'(?:\\.|[^'\\\n])*'|(?<!!)`[^`]*`|(?<!=)>\s*[\p{L}\p{Extended_Pictographic}!][^<>{}"`();=]*?(?=[<{])/gu;
  for (const match of source.matchAll(tokens)) {
    const token = match[0];
    if (token.startsWith("/")) continue;
    const jsx = token.startsWith(">");
    const words = token
      .slice(1, jsx ? undefined : -1)
      .replace(/\$\{[^}]*(?:\}|$)/g, "…")
      .replace(/\s+/g, " ")
      .trim();
    // Addresses, module paths and regular expressions.
    if (/^\S*[/:]\S*$|^\(\?/.test(words)) continue;
    if (!words || words.includes("(?!") || words.includes("(?<!")) continue;
    const before = source.slice(0, match.index);
    // The Codex CLI requires this subcommand. It is never shown as page copy.
    if (
      file.endsWith("/codex/enroll.go") &&
      words === "login" &&
      before.endsWith("exec.CommandContext(ctx, path, ")
    )
      continue;
    const button = jsx
      ? /<(button|\w*Button)\b[^<]*$/.test(before)
      : /\bbutton=$|<\w*[Bb]utton\b[^<]*aria-label=$/.test(before);
    function report(why: string) {
      const start = before + (token.match(/^>\s*/)?.[0] ?? "");
      problems.push(`${file}:${start.split("\n").length} ${words} → ${why}`);
    }
    for (const [pattern, advice] of rules) {
      if (pattern.test(words)) report(advice);
    }
    // Names keep their capitals. A new one belongs here.
    const label = words.replace(
      /\b(AI|ID|Workngn|GitHub|Mac|Windows|Linux|Claude|Codex|OpenCode)\b/g,
      "",
    );
    if (button && (/^[a-z]/.test(label) || / [A-Z]/.test(label)))
      report("sentence case");
  }
  return problems;
}

test("the scanner checks page text, button case and runner messages", () => {
  deepStrictEqual(check("page.tsx", "<Button>Log In</Button>"), [
    "page.tsx:1 Log In → sign in",
    "page.tsx:1 Log In → sentence case",
  ]);
  deepStrictEqual(check("terminal.go", '// Ignore!\nreturn "You forgot!"'), [
    "terminal.go:2 You forgot! → no exclamation marks",
    "terminal.go:2 You forgot! → never blame",
  ]);
});

test("texts of the page and the runner follow docs/brand.md", () => {
  const problems: string[] = [];
  for (const dir of ["src", "../internal/runner", "../cmd/runner"]) {
    const files = readdirSync(dir, { recursive: true, encoding: "utf8" });
    for (const file of files) {
      if (dir === "src" ? !/\.tsx?$/.test(file) : !file.endsWith(".go"))
        continue;
      if (/\.(test|spec|gen)\.|_test\.go$|testdata\/|test\//.test(file))
        continue;
      // Sample conversations, design gallery and runner trials.
      if (/(^|\/)(look|firstruns|tryreal)\//.test(file)) continue;
      problems.push(...check(`${dir}/${file}`));
    }
  }
  deepStrictEqual(problems, []);
});

test("the Codex subcommand is exempt only as a program argument", () => {
  const file = "../internal/runner/codex/enroll.go";
  deepStrictEqual(check(file, 'exec.CommandContext(ctx, path, "login")'), []);
  deepStrictEqual(check(file, 'return "login"'), [
    "../internal/runner/codex/enroll.go:1 login → sign in",
  ]);
});
