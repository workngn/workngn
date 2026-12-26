#!/usr/bin/env node
// Makes the notes of a version for GitHub from its file in docs/releases, for scripts/release.sh. GitHub doesn't have
// our pictures, and its links need our whole address. .github/release.sh leaves out the lines between the dashes.
// A line of deploy/notes.md with "only in a trial" says that something is missing which the version promises. So there's no
// version until somebody has taken it out, together with the change that makes it untrue.
// Usage: node scripts/release-notes.mjs FILE deploy/notes.md
import { readFileSync } from "node:fs";
import { basename } from "node:path";
import { readRelease } from "./texts.mjs";

const [file = "", about = ""] = process.argv.slice(2);
try {
  const release = readRelease(basename(file), readFileSync(file, "utf8"));
  const { version, date, summary } = release;
  const changes = release.changes.map(([title, text]) => `- **${title}.** ${text}`).join("\n");
  const body = release.body
    .replace(/^!\[[^\]]*\]\([^)]*\)\n*/gm, "")
    .replaceAll("](/", "](https://workngn.ai/");
  const closing = readFileSync(about, "utf8").replaceAll("VERSION", version).trim();
  const missing = closing.split("\n").filter((line) => line.includes("<!-- only in a trial -->"));
  if (missing.length)
    throw new Error(
      `${about} still says that something is missing. Take each line out once it isn't true any more, or change ${file}:\n${missing.join("\n")}`,
    );
  console.log(
    `---\ndate: ${date}\nsummary: ${summary}\n---\n\n${summary}\n\n## Key changes\n\n${changes}\n\n${body}\n\n${closing}`,
  );
} catch (error) {
  console.error(error.message);
  process.exitCode = 1;
}
