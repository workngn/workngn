import { readFileSync } from "node:fs";
import { basename } from "node:path";
import { type Release, readRelease } from "./content.ts";
import { site } from "./site.ts";

/**
 * Makes the notes of a version for GitHub from its file in content/releases. GitHub doesn't have our
 * pictures, and its links need our whole address. The lines between the dashes stay out of its page.
 */
export function releaseNotes(
  release: Release,
  about: string, // deploy/notes.md: how to get it, and what it can't do
): string {
  const { version, date, summary, changes } = release;
  const list = changes.map(({ title, text }) => `- **${title}.** ${text}`);
  const text = release.body
    .replace(/^!\[[^\]]*\]\([^)]*\)\n*/gm, "")
    .replaceAll("](/", `](${site.address}/`);
  const closing = about.replaceAll("VERSION", version).trim();
  return `---\ndate: ${date}\nsummary: ${summary}\n---\n\n${summary}\n\n## Key changes\n\n${list.join("\n")}\n\n${text}\n\n${closing}\n`;
}

/** Usage: node releaseNotes.ts RELEASE-FILE ABOUT-FILE */
if (import.meta.main) {
  const [file = "", about = ""] = process.argv.slice(2);
  try {
    const release = readRelease(basename(file), readFileSync(file, "utf8"));
    console.log(releaseNotes(release, readFileSync(about, "utf8")).trimEnd());
  } catch (error) {
    console.error(error instanceof Error ? error.message : error);
    process.exitCode = 1;
  }
}
