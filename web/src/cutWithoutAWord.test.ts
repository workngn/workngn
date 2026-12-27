import { readdirSync, readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { shorten } from "./messageWords";

test("a shortened text ends with a whole letter", () => {
  for (const sign of ["e\u0301", "👩🏽‍💻", "🇦🇪"])
    expect(shorten(`a${sign}more`, 3)).toBe("a…");
});

// The browser cuts what somebody pastes without a word, and counts an emoji as two. Let the
// server refuse what is too long instead: then the text stays in the field, with the reason.
test("no field cuts off what somebody pastes", () => {
  const cutting = readdirSync("src", { recursive: true, encoding: "utf8" })
    .filter((file) => /\.tsx$/.test(file))
    .filter((file) => /\bmaxLength=/.test(readFileSync(`src/${file}`, "utf8")));
  expect(cutting).toEqual(["SignInPages.tsx"]); // a name when signing up: 80 letters
});
