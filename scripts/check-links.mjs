#!/usr/bin/env node
// Finds links to files and headings that don't exist in this project: in every .md file, in comments of the code
// that name a page such as docs/brand.md, and in complete links to our files on GitHub. It opens nothing on the
// internet. It also checks the guides and the notes of the versions, which the website shows: texts.mjs has the rules.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, statSync } from "node:fs";
import { basename, dirname, join, normalize } from "node:path";
import { checkGuide, readRelease, withoutCode } from "./texts.mjs";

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
  /(?<![\w./~-])(?:docs|deploy|desktop|internal|web)\/[\w./-]*\.md(?![\w-])/g;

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
const guides = files
  .filter((file) => file.startsWith("docs/guides/") && !file.endsWith("/README.md"))
  .map((file) => basename(file));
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
  for (const one of text.matchAll(named))
    look(file, text, one.index, one[0], ".");
  if (!file.endsWith(".md")) continue;
  // The guides and notes have links between pages of the website, not between files.
  const shown = /^docs\/(guides|releases)\/(?!README\.md$)/.exec(file)?.[1];
  if (shown) {
    try {
      if (shown === "guides") checkGuide(basename(file), text, guides);
      else readRelease(basename(file), text);
    } catch (error) {
      problems.add(error.message);
    }
    continue;
  }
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
