// Stops if a package of a folder with a pnpm-lock.yaml has a license that cmd/licenses/allowed.json doesn't name.
// Usage: node scripts/check-licenses.mjs web. docs/licenses.md says what to do then.
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { join } from "node:path";

const root = join(import.meta.dirname, "..");
const { inside, onlyForBuildingToo } = JSON.parse(
  readFileSync(join(root, "cmd/licenses/allowed.json"), "utf8"),
);

/** Only the simple form "A OR B AND C". Anything else needs a person's look, so it counts as not allowed. */
const fits = (license, allowed) =>
  license
    .replace(/^\(([^()]*)\)$/, "$1")
    .split(" OR ")
    .some((one) => one.split(" AND ").every((name) => allowed.includes(name)));

const folder = process.argv[2];
if (!folder) throw new Error("Say which folder, such as: web");
let failed = false;
for (const [which, allowed] of [
  ["--prod", inside],
  ["--dev", [...inside, ...onlyForBuildingToo]],
]) {
  const answer = execFileSync("pnpm", ["licenses", "list", "--json", which], {
    cwd: join(root, folder),
    encoding: "utf8",
  });
  if (!answer.trim().startsWith("{")) continue; // it has no packages of this kind
  for (const [license, packages] of Object.entries(JSON.parse(answer)))
    if (!fits(license, allowed)) {
      failed = true;
      for (const { name } of packages)
        console.error(`${folder}: ${name} has the license ${license}`);
    }
}
if (failed) {
  console.error("These licenses aren't allowed yet. See docs/licenses.md.");
  process.exit(1);
}
