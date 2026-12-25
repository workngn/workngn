import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { makeSite, readContent } from "./makeSite.ts";

const dist = join(import.meta.dirname, "../dist");

/** Writes the finished site to dist/. A mistake stops it before anything is written. */
export function build(): void {
  const files = makeSite(readContent());
  rmSync(dist, { recursive: true, force: true });
  for (const [name, body] of files) {
    const file = join(dist, name);
    mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, body);
  }
  const pages = [...files.keys()].filter((name) => name.endsWith(".html"));
  console.log(`Wrote ${pages.length} pages to website/dist. No broken links.`);
}

if (import.meta.main) {
  try {
    build();
  } catch (error) {
    console.error(error instanceof Error ? error.message : error);
    process.exitCode = 1;
  }
}
