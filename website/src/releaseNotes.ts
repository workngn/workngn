import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { type Entry, inOrder, labels, problem, readEntry } from "./entries.ts";

/** An entry of the changelog is true on its day. These words say that it can be wrong in a later version. */
const passing =
  /\b(will|soon|no download|(can't|cannot|not|isn't|aren't|don't|doesn't)\b[^.]*\byet)\b/i;

function line(entry: Entry): string[] {
  if (entry.notes === "none") return [];
  const text = entry.notes || `**${entry.title}.** ${entry.summary}`;
  // "See what you haven't read yet" isn't about the product.
  const found = passing.exec(text)?.[0];
  if (found)
    throw problem(
      `${entry.date}-${entry.slug}.md`,
      `"${found}" may be wrong once a version is out. Add a line such as "notes: **Title.** What is true in every version", or "notes: none"`,
    );
  return [`- ${text}`];
}

/**
 * Writes the notes of a version from the changelog: every entry that the version before didn't have,
 * under its first label, the oldest first. They have the format of content/releases.
 */
export function releaseNotes(
  version: string,
  about: string, // deploy/notes.md: how to get it, and what it can't do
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
    const lines = fresh
      .filter((entry) => entry.labels[0] === label)
      .flatMap(line);
    if (lines.length === 0) return [];
    return [`## ${label}\n\n${lines.join("\n")}\n`];
  });
  const summary =
    before.size === 0
      ? "The first version."
      : `What is new since the version before: ${fresh.length} ${fresh.length === 1 ? "change" : "changes"}.`;
  const opening = about.replaceAll("VERSION", version).trim();
  return `---\ndate: ${date}\nsummary: ${summary}\n---\n\n${opening}\n\n${parts.join("\n")}`;
}

/** Usage: node releaseNotes.ts VERSION ABOUT-FILE DATE CHANGELOG-FOLDER [CHANGELOG-FOLDER-OF-THE-VERSION-BEFORE] */
if (import.meta.main) {
  const [version = "", about = "", date = "", folder = "", old] =
    process.argv.slice(2);
  try {
    const read = (name: string) =>
      readEntry(name, readFileSync(join(folder, name), "utf8"));
    const before = new Set(old ? readdirSync(old) : []);
    const entries = readdirSync(folder).map(read);
    console.log(
      releaseNotes(
        version,
        readFileSync(about, "utf8"),
        entries,
        before,
        date,
      ).trimEnd(),
    );
  } catch (error) {
    console.error(error instanceof Error ? error.message : error);
    process.exitCode = 1;
  }
}
