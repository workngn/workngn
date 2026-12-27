import { excess, trimSpace } from "./excess";

// Match internal/names. Hidden signs may join letters or emoji, but cannot
// make a name visible on their own.
const blank = "\u2800\ufffc\u{1d159}\u{13441}\u{13442}\u{16fe4}";

function visible(sign: string) {
  return (
    /[\p{L}\p{N}\p{P}\p{S}]/u.test(sign) &&
    !/\p{Default_Ignorable_Code_Point}/u.test(sign) &&
    !blank.includes(sign)
  );
}

export function nameProblem(
  name: string,
  kind: "workspace" | "project" | "agent" | "label" = "workspace",
) {
  const text = trimSpace(name);
  const limit = kind === "label" ? 30 : 80;
  const what = kind === "label" ? "A label name" : "A name";
  const length = excess(text, what, limit);
  if (length) return length;
  if (!/\p{Cc}/u.test(text) && [...text].some(visible)) return undefined;
  if (kind === "workspace")
    return "The name needs a visible character, and at most 80 in all.";
  if (kind === "agent") return "The name must have 1 to 80 visible characters.";
  return `The name must have 1 to ${limit} characters, and at least one that can be seen.`;
}

export function channelNameProblem(name: string) {
  return excess(name.trimStart().replace(/^#/, "").trim(), "A name", 80);
}

export function skillNameProblem(name: string) {
  return excess(name, "A name", 64);
}
