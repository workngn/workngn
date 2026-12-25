#!/usr/bin/env node
// Finds links to files and headings that don't exist in this project: in every .md file, in comments of the code
// that name a page such as docs/brand.md, and in the website's links to our files on GitHub. It opens nothing on
// the internet. The website's build looks at the links between its own pages.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, statSync } from "node:fs";
import { dirname, join, normalize } from "node:path";

process.chdir(join(import.meta.dirname, ".."));
const files = execFileSync(
  "git",
  ["ls-files", "-z", "--cached", "--others", "--exclude-standard"],
  { encoding: "utf8", maxBuffer: 1 << 28 },
)
  .split("\0")
  .filter((file) => file && existsSync(file) && statSync(file).isFile());
const known = new Set(files);
for (const file of files)
  for (let at = dirname(file); at !== "."; at = dirname(at)) known.add(at);
known.add(".");

const onGitHub =
  /https:\/\/github\.com\/workngn\/workngn\/(?:blob|tree|raw)\/main\/([^\s"'`)<>]+)/g;
// A page of ours that a text names by its path from the top, such as docs/brand.md.
const named =
  /(?<![\w./~-])(?:docs|deploy|desktop|internal|web|website)\/[\w./-]*\.md(?![\w-])/g;

const withoutCode = (text) =>
  text
    .replace(/^( *)(```+|~~~+)[\s\S]*?^ *\2/gm, blank)
    .replace(/(`+)(?!`)[^\n]*?[^`]\1(?!`)/g, blank);
const blank = (code) => code.replace(/[^\n]/g, " "); // so the lines keep their numbers

/** The names that GitHub gives to the headings of a page. */
function headings(file) {
  const seen = new Map();
  const names = new Set();
  const text = readFileSync(file, "utf8").replace(
    /^( *)(```+|~~~+)[\s\S]*?^ *\2/gm,
    blank,
  );
  for (const [, heading] of text.matchAll(/^#{1,6} +(.+?) *#* *$/gm)) {
    const name = heading
      .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
      .replace(/<[^>]*>/g, "")
      .trim()
      .toLowerCase()
      .replace(/[^\p{L}\p{N}\p{M}_ -]/gu, "")
      .replaceAll(" ", "-");
    const before = seen.get(name) ?? 0;
    seen.set(name, before + 1);
    names.add(before ? `${name}-${before}` : name);
  }
  return names;
}

const problems = new Set();
function look(file, text, at, target, from) {
  const [path, heading] = decodeURI(target).split("#");
  const goal = path
    ? normalize(join(from, path)).replace(/\/$/, "") || "."
    : file;
  const line = text.slice(0, at).split("\n").length;
  if (!known.has(goal))
    problems.add(`${file}:${line} leads to ${target}, which doesn't exist`);
  else if (heading && goal.endsWith(".md") && !headings(goal).has(heading))
    problems.add(
      `${file}:${line} leads to ${target}, but ${goal} has no such heading`,
    );
}

for (const file of files) {
  const bytes = readFileSync(file);
  if (bytes.includes(0)) continue; // a picture or another file without text
  const text = bytes.toString();
  for (const one of text.matchAll(onGitHub))
    look(file, text, one.index, one[1].replace(/[.,]$/, ""), ".");
  // The website's own code and tests name files of website/content.
  if (!/^website\/(src|tests)\//.test(file))
    for (const one of text.matchAll(named))
      look(file, text, one.index, one[0], ".");
  // The guides and entries of the website have links between its pages, not between files.
  if (!file.endsWith(".md") || file.startsWith("website/content/")) continue;
  const words = withoutCode(text);
  const links = [
    ...words.matchAll(/\]\(<?([^)\s>]+)>?(?: +"[^"]*")?\)/g),
    ...words.matchAll(/^ *\[[^\]]+\]: +<?([^\s>]+)>?/gm),
    ...words.matchAll(/(?:src|srcset|href)="([^"\s]+)"/g),
  ];
  for (const one of links)
    if (!/^([a-z][a-z+.-]*:|\/\/)/i.test(one[1]))
      look(file, text, one.index, one[1], dirname(file));
}

if (problems.size) {
  console.error([...problems].join("\n"));
  process.exit(1);
}
