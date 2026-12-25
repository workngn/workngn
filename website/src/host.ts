import { writeFileSync } from "node:fs";
import { join } from "node:path";
import { headers } from "./headers.ts";

// What the host needs to know, in the form of Firebase Hosting's firebase.json.
// This file is the source. `pnpm host` writes firebase.json again, and a test keeps the two the same.

/** The Google Cloud project that holds the website, and nothing else. */
export const project = "workngn-website";

/** The Hosting site. Its four addresses and their redirects are set at Firebase. */
export const hostSite = "workngn-website";

export type HostEntry = {
  site: string;
  public: string;
  redirects: { source: string; destination: string; type: 301 }[];
  headers: { source: string; headers: { key: string; value: string }[] }[];
};

/** Addresses that moved for good. Firebase's sign means the folder and everything below it. */
const moved = { "/releases": "/changelog/" };

/** Where an address leads now, if it moved. */
export const movedTo = (path: string): string | undefined =>
  Object.entries(moved).find(
    ([old]) => path === old || path.startsWith(`${old}/`),
  )?.[1];

/** Firebase writes "everything" as "**", and "everything below /fonts" as "/fonts/**". */
const below = (path: string) =>
  path === "/*" ? "**" : path.replace(/\*$/, "**");

export const hostConfig = (): { hosting: HostEntry } => ({
  hosting: {
    site: hostSite,
    // Addresses of folders end with a slash. Firebase does that by itself when nothing else is set,
    // and it shows dist/404.html for an address that doesn't exist.
    public: "dist",
    redirects: Object.entries(moved).map(([old, destination]) => ({
      source: `${old}{,/**}`,
      destination,
      type: 301,
    })),
    headers: Object.entries(headers).map(([path, lines]) => ({
      source: below(path),
      headers: Object.entries(lines).map(([key, value]) => ({ key, value })),
    })),
  },
});

const file = join(import.meta.dirname, "../firebase.json");
if (import.meta.main)
  writeFileSync(file, `${JSON.stringify(hostConfig(), null, 2)}\n`);
