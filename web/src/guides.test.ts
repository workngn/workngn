import { readdirSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { shortcuts } from "./shortcuts";

const read = (file: string) => readFileSync(file, "utf8");
const files = (dir: string) =>
  readdirSync(dir, { recursive: true, encoding: "utf8" });
const guides = files("../docs/guides")
  .filter((file) => file.endsWith(".md"))
  .flatMap((file) => {
    let code = false;
    return read(`../docs/guides/${file}`)
      .split("\n")
      .map((line, index) => {
        if (line.trimStart().startsWith("```")) code = !code;
        return { file, line, code, where: `${file}:${index + 1}` };
      });
  });

// User examples, other programs' messages and references to the guides themselves.
const examples = [
  "Acme",
  "App",
  "Checkout",
  "how we write database changes",
  "Ana added Bo.",
  "ubersicht",
  "plan",
  "Fahrplan",
  "Übersicht",
  "you may not see this",
  "About This Mac",
  "No such xattr",
  "OK",
  "No services to build",
  "No such image",
  "Both copies are complete",
  "On the same computer",
  "If the upgrade fails",
  "Restore",
  "To a new Postgres",
  "If it doesn't start",
  "Offer https",
  "What is missing in this version",
  "Choose folders for agents",
];

function productLabels() {
  const labels = new Set<string>();
  // Only expand expressions we know. A wildcard for every expression would
  // let a button containing just {children} match every name in the guides.
  const values = (file: string, pattern: RegExp) =>
    Array.from(read(file).matchAll(pattern), (match) => match[1] ?? "");
  const companies = values("src/ai.ts", /name: "([^"]+)"/g);
  const substitutions: Record<string, string[]> = {
    "company.name": companies,
    name: [...companies, "general"],
    "channel.name": ["shop"],
    "found.workspaceName": ["Acme"],
    help: values("src/AIKinds.tsx", /help: "([^"]+)"/g),
    "words.offer": values("src/ThreadSummary.tsx", /offer: "([^"]+)"/g),
    side: ["above", "below"],
    other: ["owner", "member"],
  };
  const roots = [
    "src",
    "../desktop/pages",
    "../desktop/src",
    "../cmd",
    "../internal/runner",
    "../internal/local",
    "../internal/database",
    "../internal/accounts",
  ];
  for (const file of roots.flatMap((dir) =>
    files(dir).map((name) => `${dir}/${name}`),
  )) {
    if (
      !/\.(tsx?|go|js|rs|html)$/.test(file) ||
      /\.test\.|_test\.go|\/look\/|\.gen\./.test(file)
    )
      continue;
    const source = read(file)
      .replace(/^\s*\/\/.*$/gm, "")
      // A beta has another name. The guides are about the stable app.
      .replace(/"([^"\n]*)\{\}", channel::NAME/g, '"$1Workngn"')
      .replace(/\/\*[\s\S]*?\*\//g, "")
      // These only keep the direction of a name.
      .replace(/<\/?bdi>/g, "")
      .replace(/nameInList\(([\w.]+)\)/g, "$1");
    const patterns = [/"([^"\n]+)"/g, /`([^`\n]+)`/g];
    if (/\.(tsx|html)$/.test(file)) patterns.push(/>([^<>]+)</g);
    for (const pattern of patterns) {
      for (const [, value] of source.matchAll(pattern)) {
        if (!value) continue;
        const label = value
          .replace(/\s+/g, " ")
          .trim()
          .replace(/ \(\$?\{[^}]+\}( lines)?\)$/, "")
          .replace(/^\{counts\[side\]\} /, "")
          .replace(/ \{props\.unsent &&$/, "")
          .replace("{other} {name}", "{other}");
        labels.add(label);
        // Messages are often quoted up to the first sentence or the changing part.
        if (/\.(go|rs|js)$/.test(file)) {
          const sentence = file.endsWith("local.go")
            ? label.charAt(0).toUpperCase() + label.slice(1)
            : label;
          for (const part of sentence.split(/(?<=\.) /)) {
            labels.add(part);
            labels.add(part.replace(/[.:]$/, ""));
            labels.add(part.replace(/, .*/, ""));
          }
        }
        if (label.startsWith("(") && label.endsWith(")"))
          labels.add(label.slice(1, -1));
        for (const [slot, expression] of label.matchAll(/\$?\{([^{}]+)\}/g)) {
          if (!expression) continue;
          const choices = expression
            .match(/\? "([^"]+)" : "([^"]+)"$/)
            ?.slice(1);
          for (const word of choices ?? substitutions[expression] ?? []) {
            labels.add(label.replace(slot, word));
          }
        }
      }
    }
    if (file.endsWith("index.html")) {
      for (const [, prefix] of source.matchAll(
        />([^<>]+)<bdi class="address">/g,
      ))
        labels.add(`${prefix}…`);
    }
  }
  return labels;
}

test("quoted names in the guides still appear in the product", () => {
  const labels = productLabels();
  const unused = new Set(examples);
  const missing = new Set<string>();
  for (const { line, where, code } of guides) {
    if (code) continue;
    for (const [, name] of line.matchAll(/["“]([^"”]+)["”]/g)) {
      if (!name) continue;
      unused.delete(name);
      if (
        (line.includes(`starts with "${name}"`) ||
          line.includes(`begins with "${name}"`)) &&
        [...labels].some((label) => label.startsWith(`${name} `))
      )
        continue;
      if (!examples.includes(name) && !labels.has(name))
        missing.add(`${where} ${name}`);
    }
  }
  expect([...missing]).toEqual([]);
  expect([...unused], "Unused guide exceptions").toEqual([]);
});

test("the keyboard guide and the page know the same shortcuts", () => {
  const guide = guides.filter(({ file }) => file === "keyboard.md");
  // "A, S or P, in a ticket" names three keys and a place, and "G, then I" is one shortcut.
  const rows = guide
    .filter(({ line }) => /^\| (?!Keys |-)/.test(line))
    .map((row) => {
      const cell = row.line.split("|")[1]?.trim() ?? "";
      const keys = cell
        .replace(/, (in|on|after|with) .*$/, "")
        .replace(/^Cmd(\+\S+) on a Mac, Ctrl\1 elsewhere$/, "Mod$1")
        .split(/ or |, (?!then )/);
      return { ...row, keys };
    });
  const inPage = shortcuts.flatMap(({ keys, local }) => {
    const text = keys.replaceAll("Arrow", "");
    return local ? text.split(" ") : [text.replaceAll(" ", ", then ")];
  });
  const inGuide = new Set(rows.flatMap(({ keys }) => keys));
  for (const { line } of guide)
    for (const [, key] of line.matchAll(/Press (\S+) to see/g))
      if (key) inGuide.add(key);
  expect(inPage.filter((key) => !inGuide.has(key))).toEqual([]);

  // The first table is about the whole page. The others also have the keys of single fields and lists.
  const end = guide.findIndex(({ line }) => line.startsWith("Single keys"));
  const first = rows.filter(
    (row) => guide.findIndex(({ where }) => where === row.where) < end,
  );
  expect(first.length).toBeGreaterThan(5);
  expect(
    first.flatMap(({ where, keys }) =>
      keys
        .filter((key) => !inPage.includes(key))
        .map((key) => `${where} ${key}`),
    ),
  ).toEqual([]);
});

test("settings in the guides reach the server", () => {
  const settings = new Set(
    [
      ...read("../internal/config/config.go").matchAll(
        /(?:getenv\(|lookup\(|localAddresses\(getenv, )"([A-Z_]+)"\)/g,
      ),
    ].map((m) => m[1]),
  );
  // Compose uses ADDRESS for the port it publishes.
  if (read("../compose.yaml").includes("${ADDRESS:")) settings.add("ADDRESS");
  const missing = [];
  for (const { where, line } of guides) {
    // Includes assignments in shell blocks and settings mentioned in prose.
    const names = line.matchAll(
      /\b[A-Z][A-Z0-9]*_[A-Z0-9_]*[A-Z0-9]\b|(?<=`)[A-Z][A-Z0-9]+(?=[=`])|^[ \t]*[A-Z]+(?==)/g,
    );
    for (const [value] of names) {
      const name = value.trim();
      if (
        [
          "APP",
          "HOME",
          "XDG_CONFIG_HOME",
          "IMAGE_ID",
          "SHA256SUMS",
          "BACKUP",
          // The runner takes these from the computer, as most programs do.
          "HTTPS_PROXY",
          "HTTP_PROXY",
          "NO_PROXY",
        ].includes(name)
      )
        continue;
      if (!settings.has(name)) missing.push(`${where} ${name}`);
    }
  }
  expect(missing).toEqual([]);
});

// The runner puts some options in the description under the command.
function runnerHelp() {
  const rows: string[] = [];
  const source = read("../cmd/runner/main.go");
  for (const [, help] of source.matchAll(
    /const (?:usageFormat|\w+Usage) = `([^`]+)`/g,
  )) {
    for (const row of help?.split(/\n(?= {2}\w)/) ?? []) {
      const usage = row.match(/^ {2}(\w.*?)(?: {2}|\n|$)/)?.[1];
      if (!usage) continue;
      rows.push(usage);
      for (const [, option] of row.matchAll(/With (--[\w-]+(?: <\w+>)?)/g))
        rows.push(`${usage} ${option}`);
    }
    if (help?.includes("connect --insecure"))
      rows.push("connect --insecure <address>");
  }
  return rows;
}

function inHelp(command: string, help: string[]) {
  const words = command.trim().split(/\s+/);
  return help.some((row) => {
    const parts = row.replace(/<[^>]+>|\b[A-Z][A-Z-]+\b/g, "*").split(" ");
    for (const [i, word] of words.entries()) {
      const part = parts[i];
      if (part === "[arguments]") return true;
      if (word === part) continue;
      if (word.startsWith("-") || !(part === "*" || part === "[name]"))
        return false;
    }
    return parts.slice(words.length).every((part) => part.startsWith("["));
  });
}

test("guide commands and their options appear together in program help", () => {
  const runner = runnerHelp();
  const server =
    read("../cmd/server/main.go")
      .match(/usage: server ([^\\"]+)/)?.[1]
      ?.split("|") ?? [];
  const missing: string[] = [];
  for (const { line, file, where, code } of guides) {
    const check = (command: string, help: string[]) => {
      if (!inHelp(command, help)) missing.push(`${where} ${command}`);
    };
    const snippets = code
      ? [line.trim()]
      : Array.from(line.matchAll(/`([^`]+)`/g), (m) => m[1] ?? "");
    for (const snippet of snippets) {
      const run = snippet.match(
        /^(?:sudo )?(?:\.\/)?(?:workngn-)?runner(?:-beta|-canary)? (.+)/,
      );
      if (run?.[1]) check(run[1], runner);
      const serve = snippet.match(
        /(?:^(?:\.\/)?(?:workngn|server) |docker compose (?:exec server workngn|run .*?server) )([^<>;&|{]+)/,
      );
      if (serve?.[1]) check(serve[1].trim(), server);
      if (file === "runner.md" && line.startsWith("| `"))
        check(snippet, runner);
      if (file === "commands.md" && line.includes("how to run `"))
        check(snippet, server);
      // The settings guide mentions a command without its email argument.
      if (
        file === "settings.md" &&
        line.includes(`Email and \`${snippet}\``) &&
        !server.some((row) => row.split(" ")[0] === snippet)
      )
        missing.push(`${where} ${snippet}`);
    }
  }
  expect(missing).toEqual([]);
});

test.each(["first-day", "first-steps", "tickets", "workspace"])(
  "%s ends with a link to another guide",
  (name) => {
    const last = read(`../docs/guides/${name}.md`).trim().split(/\n\n/).at(-1);
    const links = [...(last ?? "").matchAll(/\]\(\/docs\/([\w-]+)\/\)/g)];
    expect(links.length).toBeGreaterThan(0);
    for (const [, target] of links) {
      expect(target).not.toBe(name);
      expect(guides.some(({ file }) => file === `${target}.md`)).toBe(true);
    }
  },
);
