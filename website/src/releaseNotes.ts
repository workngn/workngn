import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { type Entry, inOrder, labels, readEntry } from "./entries.ts";

/**
 * Writes the notes of a version from the changelog: every entry that the version before didn't have,
 * under its first label, the oldest first. They have the format of content/releases.
 */
export function releaseNotes(
  entries: Entry[],
  before: Set<string>, // the files that the version before had
  date: string,
): string {
  const fresh = inOrder(entries)
    .filter((entry) => !before.has(`${entry.date}-${entry.slug}.md`))
    .reverse();
  if (fresh.length === 0)
    throw new Error("The changelog has nothing new for this version");
  const parts = labels.flatMap((label) => {
    const some = fresh.filter((entry) => entry.labels[0] === label);
    if (some.length === 0) return [];
    const lines = some.map((entry) => `- **${entry.title}.** ${entry.summary}`);
    return [`## ${label}\n\n${lines.join("\n")}\n`];
  });
  const summary =
    before.size === 0
      ? "The first version."
      : `What is new since the version before: ${fresh.length} ${fresh.length === 1 ? "change" : "changes"}.`;
  return `---\ndate: ${date}\nsummary: ${summary}\n---\n\n${parts.join("\n")}`;
}

/** Usage: node releaseNotes.ts DATE CHANGELOG-FOLDER [CHANGELOG-FOLDER-OF-THE-VERSION-BEFORE] */
if (import.meta.main) {
  const [date = "", folder = "", old] = process.argv.slice(2);
  try {
    const read = (name: string) =>
      readEntry(name, readFileSync(join(folder, name), "utf8"));
    const before = new Set(old ? readdirSync(old) : []);
    const entries = readdirSync(folder).map(read);
    console.log(releaseNotes(entries, before, date).trimEnd());
  } catch (error) {
    console.error(error instanceof Error ? error.message : error);
    process.exitCode = 1;
  }
}
