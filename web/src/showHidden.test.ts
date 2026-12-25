import { expect, test } from "vitest";
import { showHidden, unusualSigns } from "./showHidden";

const tags = (text: string) =>
  [...text]
    .map((a) => String.fromCodePoint(0xe0000 + a.charCodeAt(0)))
    .join("");
const selectors = (text: string) =>
  [...text]
    .map((a) => String.fromCodePoint(0xe0100 + a.charCodeAt(0)))
    .join("");

test.each([
  ["a\u202eb\u200bc\rd\u2028e", "a[U+202E]b[U+200B]c[U+000D]d[U+2028]e"],
  [`Notes.${tags("Hi")}`, "Notes.[U+E0048][U+E0069]"],
  [`😀${selectors("Hi")}`, "😀[U+E0148][U+E0169]"],
  ["😀\ufe0f\ufe0f", "😀\ufe0f[U+FE0F]"],
  ["a\u200d\u200cb", "a[U+200D][U+200C]b"],
  ["ن\u200c\u200cم", "ن[U+200C][U+200C]م"],
  // Only the flags that exist. Words can't hide behind the black flag.
  [
    `🏴${tags("gbeng")}`,
    `🏴${[..."gbeng"].map((a) => `[U+E00${a.charCodeAt(0).toString(16).toUpperCase()}]`).join("")}`,
  ],
  ["ക്\u200d\u200c", "ക്[U+200D][U+200C]"],
  ["a\u200d b\u200c", "a[U+200D] b[U+200C]"],
  [
    "a\u3164\u2800\u00ad\ufeff\u0000",
    "a[U+3164][U+2800][U+00AD][U+FEFF][U+0000]",
  ],
])("hidden signs in %j become visible", (text, want) => {
  expect(showHidden(text)).toBe(want);
});

test("normal text stays as it is", () => {
  const text =
    "Zażółć\t日本語 👩‍💻 👩🏽‍🚀 ❤️‍🔥 1️⃣ ✔︎ 10\u00a0km\nمی\u200cخواهم क्\u200dष “é” e\u0301";
  expect(showHidden(text)).toBe(text);
});

test("flags and joined letters stay as they are", () => {
  const flag = (region: string) => `🏴${tags(region)}\u{e007f}`;
  const text = [
    `🇵🇱 🏳️‍🌈 🏴‍☠️ ${["gbeng", "gbsct", "gbwls"].map(flag).join(" ")}`,
    "👨‍👩‍👧‍👦 🧑🏽‍🤝‍🧑🏻 👁️‍🗨️ ⛹🏽‍♂️",
    "র\u200d্যাব", // the joiner stands before a mark
    "അവന\u0d4d\u200d വന്നു", // at the end of a word
    "سال ۱۴۰۳ ه\u200d.ش",
  ].join("\n");
  expect(showHidden(text)).toBe(text);
});

test("letters of a command that can fool the eye are named once", () => {
  expect(unusualSigns("sh scripts/test.sh && go test ./...")).toEqual([]);
  expect(unusualSigns("sh t\u0435st.sh t\u0435st")).toEqual([
    { sign: "\u0435", number: "U+0435" },
  ]);
  expect(unusualSigns("cp \u05d0 \u05d1").map((one) => one.number)).toEqual([
    "U+05D0",
    "U+05D1",
  ]);
  expect(unusualSigns("rm \u202e")).toEqual([]); // it already shows as a mark
});
