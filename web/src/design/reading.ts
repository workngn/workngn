// Helpers for the tests: read the values out of tokens.css, and compare two colors.
import { readFileSync } from "node:fs";

export type Scheme = "light" | "dark";

export function file(name: string): string {
  return readFileSync(new URL(name, import.meta.url), "utf8");
}

/** Every value in tokens.css by its name, without the two dashes and "w-". */
export function readTokens(): Map<string, string> {
  const found = new Map<string, string>();
  for (const [, name, value] of file("./tokens.css").matchAll(
    /--w-([a-z0-9-]+):\s*([^;]+);/g,
  )) {
    if (name && value) found.set(name, value.replace(/\s+/g, " ").trim());
  }
  return found;
}

/** The color a value has in light or in dark, as "#rrggbb". */
export function colorOf(value: string, scheme: Scheme): string {
  const pair = /^light-dark\((#[0-9a-f]{6}), (#[0-9a-f]{6})\)$/.exec(value);
  if (!pair?.[1] || !pair[2]) throw new Error(`Not a pair of colors: ${value}`);
  return scheme === "light" ? pair[1] : pair[2];
}

function brightness(color: string): number {
  const parts = [1, 3, 5].map((at) => {
    const part = Number.parseInt(color.slice(at, at + 2), 16) / 255;
    return part <= 0.04045 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4;
  });
  const [red = 0, green = 0, blue = 0] = parts;
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}

/** How well two colors can be told apart, from 1 (not at all) to 21. WCAG's formula. */
export function contrast(one: string, other: string): number {
  const [dark = 0, light = 0] = [brightness(one), brightness(other)].sort(
    (a, b) => a - b,
  );
  return (light + 0.05) / (dark + 0.05);
}
