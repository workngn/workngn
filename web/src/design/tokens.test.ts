import { describe, expect, test } from "vitest";
import { colorOf, contrast, file, readTokens, type Scheme } from "./reading";

const tokens = readTokens();
const schemes: Scheme[] = ["light", "dark"];

// Text on the surface it stands on. Each pair must reach 4.5 to 1.
const textPairs: [string, string][] = [
  ["text", "page"],
  ["text", "soft"],
  ["text", "code"],
  ["quiet", "page"],
  ["quiet", "soft"],
  ["link", "page"],
  ["link", "soft"],
  ["link", "action-soft"],
  ["text", "action-soft"],
  ["on-action", "action"],
  ["on-action", "action-hover"],
  ["on-side", "side"],
  ["on-side-quiet", "side"],
  ["on-side-current", "side-current"],
  ["on-needs-you", "needs-you"],
  ["on-needs-you-soft", "needs-you-soft"],
  ["text", "needs-you-soft"],
  ["quiet", "needs-you-soft"],
  ["link", "needs-you-soft"],
  ["good", "good-soft"],
  ["good", "page"],
  ["text", "good-soft"],
  ["problem", "problem-soft"],
  ["problem", "page"],
  ["text", "problem-soft"],
  ["on-person", "person-1"],
  ["on-person", "person-2"],
  ["on-person", "person-3"],
  ["on-person", "person-4"],
];

// Lines that a person must see to use a part. Each pair must reach 3 to 1.
const linePairs: [string, string][] = [
  ["control-border", "page"],
  ["control-border", "soft"],
  ["focus", "page"],
  ["focus", "soft"],
  ["focus-on-side", "side"],
  ["needs-you-border", "page"],
  ...["gray", "blue", "teal", "olive", "brown", "pink", "purple"].flatMap(
    (name): [string, string][] => [
      [`tag-${name}`, "page"],
      [`tag-${name}`, "soft"],
    ],
  ),
];

function color(name: string, scheme: Scheme): string {
  const value = tokens.get(name);
  if (!value) throw new Error(`tokens.css has no --w-${name}`);
  return colorOf(value, scheme);
}

describe.each(schemes)("contrast in %s", (scheme) => {
  test.each(textPairs)("%s can be read on %s", (text, surface) => {
    const ratio = contrast(color(text, scheme), color(surface, scheme));
    expect(ratio).toBeGreaterThanOrEqual(4.5);
  });

  test.each(linePairs)("%s can be seen on %s", (line, surface) => {
    const ratio = contrast(color(line, scheme), color(surface, scheme));
    expect(ratio).toBeGreaterThanOrEqual(3);
  });
});

test("the amber of 'needs you' is used for nothing else", () => {
  const amber = [...tokens]
    .filter(([, value]) => /#ffb020/.test(value))
    .map(([name]) => name);
  expect(amber).toEqual(["needs-you"]);

  const css = file("./parts.css").replace(/\/\*[\s\S]*?\*\//g, "");
  const users = [...css.matchAll(/([^{}]+)\{[^}]*var\(--w-needs-you\)[^}]*\}/g)]
    .map(([, selector]) => selector?.trim())
    .sort();
  expect(users).toEqual([".w-label-needs-you", ".w-needs-count"]);
});

test("README.md explains every value, and names none that is gone", () => {
  const readme = file("./README.md");
  const explained = new Set(
    [...readme.matchAll(/`--w-([a-z0-9-]+)`/g)].map(([, name]) => name),
  );
  expect([...explained].sort()).toEqual([...tokens.keys()].sort());
});

test("every font that fonts.css names is here, with its license", () => {
  const named = [
    ...file("./fonts.css").matchAll(/url\("\.\/(fonts\/[^"]+)"\)/g),
  ];
  expect(named).toHaveLength(2);
  for (const [, path] of named) {
    expect(file(`./${path}`).startsWith("wOF2"), path).toBe(true);
  }
  for (const license of ["Inter-LICENSE.txt", "SourceCodePro-LICENSE.txt"]) {
    expect(file(`./fonts/${license}`)).toContain("SIL Open Font License");
  }
});

test("the parts and the basic styles only use values that exist", () => {
  for (const name of ["./parts.css", "./base.css", "./look/look.css"]) {
    for (const [, used] of file(name).matchAll(/var\(--w-([a-z0-9-]+)/g)) {
      if (used === "sign-size") continue; // set by the sign itself
      expect(tokens.has(used ?? ""), `${name} uses --w-${used}`).toBe(true);
    }
  }
});

test("touch controls use the full target height", () => {
  expect(tokens.get("target")).toBe("2.75rem");
  const css = file("./parts.css");
  const targets = [
    ...css.matchAll(/([^{}]+)\{[^{}]*height: var\(--w-target\)/g),
  ].flatMap(([, names]) => names?.split(",").map((name) => name.trim()));
  expect(targets).toEqual(
    expect.arrayContaining([
      ".w-needs-card .w-button",
      ".w-panel-head > .w-button",
      ".w-question .w-button",
      ".w-inbox-action .w-button",
      ".w-side-list .w-row",
      ".w-add-files",
      ".w-waiting-retry",
      ".w-tag-remove",
      ".w-ticket-link",
    ]),
  );
});
