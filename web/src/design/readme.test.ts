import { expect, test } from "vitest";
import * as parts from "./index";
import { file } from "./reading";

/** The classes on the desktop app's own pages, which have no React. */
function pageClasses() {
  const used = new Set<string>();
  for (const name of ["index.html", "own.css", "own.js"]) {
    const source = file(`../../../desktop/pages/${name}`);
    // Both words in a class such as w-note-${missing ? "warning" : "good"} count.
    const choices =
      /(w-[\w-]+-)\$\{[^{}?]+\?\s*["']([\w-]+)["']\s*:\s*["']([\w-]+)["']\s*\}/g;
    const expanded = source.replace(choices, "$1$2 $1$3");
    for (const name of expanded.match(/(?<![\w-])w-[\w-]*\w(?![\w-])/g) ?? [])
      used.add(name);
  }
  return used;
}

test("the table of parts names every part, and every class that a plain page uses", () => {
  const table =
    file("./README.md").split("## Parts\n")[1]?.split("\n## ")[0] ?? "";
  const names = new Set<string>();
  const classes = new Set<string>();
  for (const row of table.split("\n")) {
    if (!row.startsWith("|")) continue;
    const react = row.split("|")[3] ?? "";
    for (const [, name] of react.matchAll(/`(\w+)`/g)) {
      if (name) names.add(name);
    }
    for (const name of row.match(/(?<![\w-])w-[\w-]+/g) ?? [])
      classes.add(name);
  }

  // Types aren't here, because they are gone when the code runs.
  const exported = new Set(Object.keys(parts));
  const css = [file("./tokens.css"), file("./base.css"), file("./parts.css")]
    .join("\n")
    .replace(/\/\*[\s\S]*?\*\//g, "");
  const styled = new Set(
    [...css.matchAll(/\.(w-[\w-]+)/g)].map((match) => match[1]),
  );
  const used = pageClasses();
  expect(used.size).toBeGreaterThan(0);

  expect({
    missingExports: [...exported].filter((name) => !names.has(name)),
    goneExports: [...names].filter((name) => !exported.has(name)),
    missingClasses: [...used].filter((name) => !classes.has(name)),
    goneClasses: [...classes].filter((name) => !styled.has(name)),
  }).toEqual({
    missingExports: [],
    goneExports: [],
    missingClasses: [],
    goneClasses: [],
  });
});
