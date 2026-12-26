import { readdirSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { file } from "./reading";

const sheets = readdirSync("src", { recursive: true, encoding: "utf8" })
  .filter((path) => path.endsWith(".css"))
  .map((path) => ({
    path,
    css: readFileSync(`src/${path}`, "utf8").replace(/\/\*[\s\S]*?\*\//g, ""),
  }));

// Contrast blocks contain ordinary rules, with no nested media queries.
const media =
  /@media\s*\((forced-colors: active|prefers-contrast: more)\)\s*\{((?:[^{}]|\{[^{}]*\})*)\}/g;
const forced = sheets
  .flatMap(({ css }) =>
    [...css.matchAll(media)]
      .filter((m) => m[1] === "forced-colors: active")
      .map((m) => m[2]),
  )
  .join("\n");

function rules(css: string) {
  const result = new Map<string, string>();
  for (const [, names = "", body] of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    for (const name of names.trim().split(/,\s*(?![^()]*\))/)) {
      result.set(
        name,
        `${result.get(name) ?? ""} ${body}`.trim().replace(/\s+/g, " "),
      );
    }
  }
  return result;
}

const state =
  /\[(?:aria-|data-)(current|pressed|expanded|selected|checked|disabled|invalid|state|active|open)|:(hover|active|checked|disabled|focus|target)|[.-](active|selected|current|chosen|picked|target|on|off|unread|new|done|added|removed|highlighted|disabled|pressed|checked|open|expanded|marked|focused)\b/;
const cue =
  /(?:^|;\s*)(?:(?:border(?:-[\w-]+)?|outline):\s*[^;]*(?:solid|dashed|dotted|double)|text-decoration: (?:underline|line-through)|font-weight: |content: )/;

function missing(css: string, alternatives: Map<string, string>) {
  return [...rules(css)]
    .filter(
      ([name, body]) =>
        state.test(name) &&
        /(?:background(?:-color)?|box-shadow):\s*(?!none|transparent|\s)/.test(
          body,
        ) &&
        !cue.test(body) &&
        !cue.test(alternatives.get(name) ?? ""),
    )
    .map(([name]) => name);
}

test("give background-only states a border or another visible cue in forced colors", () => {
  const example = ".choice[aria-selected=true] { background: blue; }";
  expect(missing(example, new Map())).toEqual([".choice[aria-selected=true]"]);
  expect(
    missing(
      example,
      rules(".choice[aria-selected=true] { border: 2px solid Highlight; }"),
    ),
  ).toEqual([]);
  const alternatives = rules(forced);
  // The phone menu itself has the edge that replaces the dimmed backdrop.
  alternatives.set(
    ".w-phone-menu-open + .w-phone-shade",
    alternatives.get(".w-phone-frame > .w-phone-menu-open") ?? "",
  );
  const lost = sheets.flatMap(({ css, path }) =>
    missing(css.replace(media, ""), alternatives).map(
      (name) => `${path}: ${name}`,
    ),
  );
  expect(
    lost,
    "Add a border, underline or other visible cue to the same selector under @media (forced-colors: active)",
  ).toEqual([]);
});

test("system colors preserve focus and distinguish both sides of a change", () => {
  const styles = rules(forced);
  expect(styles.get(":focus-visible")).toContain("Highlight");
  expect(styles.get(".changes-added")).toContain("solid");
  expect(styles.get(".changes-removed")).toContain("dashed");
  for (const { css } of sheets) {
    for (const [name, body] of rules(css)) {
      if (/forced-color-adjust:\s*none/.test(body))
        expect(name).toBe(".w-tag-dot");
    }
  }
});

test("more contrast uses the stronger text and line colors in both schemes", () => {
  const more = [...file("./base.css").matchAll(media)].find(
    (m) => m[1] === "prefers-contrast: more",
  );
  const root = rules(more?.[2] ?? "").get(":root");
  expect(root).toContain("--w-quiet: var(--w-text)");
  expect(root).toContain("--w-on-side-quiet: var(--w-on-side)");
  expect(root).toContain("--w-border: var(--w-control-border)");
});
