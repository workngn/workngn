import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { gzipSync } from "node:zlib";
import { build } from "./build.ts";
import { type HostEntry, hostConfig, project } from "./host.ts";

// Puts the site online through the Firebase Hosting REST API, with no program of Firebase installed.
// https://firebase.google.com/docs/hosting/api-deploy
//
//   pnpm online preview [name]   builds, and shows the result at a preview address for 7 days
//   pnpm online live             builds, and puts the result at the real address
//   pnpm online releases         lists what was put online, newest first
//   pnpm online back VERSION     puts an earlier version at the real address again
//
// Every call names the project in a header, so the active gcloud project doesn't matter and isn't changed.
// The token is kept in memory only. It is never printed, saved or put into an address.

/** Where the calls go, and as whom. The tests put a small server of their own here. */
export type Host = {
  api: string;
  /** The only places a file may be sent to. An answer can't send the token anywhere else. */
  uploads: string[];
  token: string;
  project: string;
  say: (line: string) => void;
};

type Answer = Record<string, unknown>;

async function call(
  host: Host,
  method: string,
  address: string,
  body?: unknown,
  fine: number[] = [],
): Promise<Answer> {
  const bytes = body instanceof Uint8Array;
  const answer = await fetch(address, {
    method,
    headers: {
      Authorization: `Bearer ${host.token}`,
      "x-goog-user-project": host.project,
      "Content-Type": bytes ? "application/octet-stream" : "application/json",
    },
    body: bytes
      ? (body as Uint8Array<ArrayBuffer>)
      : body === undefined
        ? undefined
        : JSON.stringify(body),
  });
  const text = await answer.text();
  let read: Answer = {};
  try {
    read = text ? JSON.parse(text) : {};
  } catch {}
  if (answer.ok || fine.includes(answer.status)) return read;
  const why = (read.error as { message?: string } | undefined)?.message;
  const where = address.replace(host.api, "").split("?")[0];
  throw new Error(
    `${method} ${where} answered ${answer.status}: ${why ?? "no reason given"}`,
  );
}

const v1 = (host: Host, rest: string) => `${host.api}/v1beta1/${rest}`;

/** firebase.json and the REST API use different names for the same settings. */
export const serving = (entry: HostEntry) => ({
  redirects: entry.redirects.map((one) => ({
    glob: one.source,
    location: one.destination,
    statusCode: one.type,
  })),
  headers: entry.headers.map((one) => ({
    glob: one.source,
    headers: Object.fromEntries(one.headers.map((h) => [h.key, h.value])),
  })),
});

/** Every file below a folder, by its address. */
export function readFolder(
  folder: string,
  under = "",
): Map<string, Uint8Array> {
  const files = new Map<string, Uint8Array>();
  for (const name of readdirSync(join(folder, under)).sort()) {
    const path = `${under}/${name}`;
    if (statSync(join(folder, path)).isDirectory())
      for (const [inner, bytes] of readFolder(folder, path))
        files.set(inner, bytes);
    else files.set(path, readFileSync(join(folder, path)));
  }
  return files;
}

/** Sends the settings and the files, and returns the name of the finished version. Nothing is public yet. */
export async function makeVersion(
  host: Host,
  entry: HostEntry,
  files: Map<string, Uint8Array>,
): Promise<string> {
  if (files.size === 0) throw new Error(`${entry.public}/ has no files`);
  const version = await call(
    host,
    "POST",
    v1(host, `sites/${entry.site}/versions`),
    { config: serving(entry) },
  );
  const name = String(version.name);

  // Firebase knows a file by the SHA-256 of its gzipped bytes, and only wants the ones it doesn't have.
  const packed = new Map<string, Uint8Array>();
  const hashes: [string, string][] = [];
  for (const [path, bytes] of files) {
    const small = gzipSync(bytes);
    const hash = createHash("sha256").update(small).digest("hex");
    packed.set(hash, small);
    hashes.push([path, hash]);
  }
  const wanted = new Set<string>();
  let place = "";
  for (let from = 0; from < hashes.length; from += 1000) {
    const answer = await call(host, "POST", v1(host, `${name}:populateFiles`), {
      files: Object.fromEntries(hashes.slice(from, from + 1000)),
    });
    for (const hash of (answer.uploadRequiredHashes as string[]) ?? [])
      wanted.add(hash);
    place = String(answer.uploadUrl ?? place);
  }
  if (wanted.size > 0 && !host.uploads.includes(new URL(place).origin))
    throw new Error(`The answer names an unknown place for files: ${place}`);
  for (const hash of wanted) {
    const bytes = packed.get(hash);
    if (!bytes) throw new Error(`The answer asks for a file we don't have`);
    await call(host, "POST", `${place}/${hash}`, bytes);
  }
  await call(host, "PATCH", `${v1(host, name)}?updateMask=status`, {
    status: "FINALIZED",
  });
  host.say(
    `Version ${name.split("/").at(-1)}: ${files.size} files, ${wanted.size} of them new.`,
  );
  return name;
}

/** Makes a version public: at the real address, or at the address of a preview channel. */
export async function release(
  host: Host,
  site: string,
  version: string,
  how: { channel?: string; message?: string } = {},
): Promise<void> {
  const parent = how.channel
    ? `sites/${site}/channels/${how.channel}`
    : `sites/${site}`;
  await call(
    host,
    "POST",
    `${v1(host, `${parent}/releases`)}?versionName=${encodeURIComponent(version)}`,
    how.message ? { message: how.message } : {},
  );
}

/** A preview channel has an address of its own that is hard to guess. It ends after 7 days. */
export async function previewAddress(
  host: Host,
  site: string,
  channel: string,
): Promise<string> {
  if (!/^[a-z0-9][a-z0-9-]{0,30}$/.test(channel) || channel === "live")
    throw new Error("A preview name has small letters, digits and hyphens");
  await call(
    host,
    "POST",
    `${v1(host, `sites/${site}/channels`)}?channelId=${channel}`,
    { ttl: `${7 * 24 * 60 * 60}s` },
    [409],
  );
  const found = await call(
    host,
    "GET",
    v1(host, `sites/${site}/channels/${channel}`),
  );
  return String(found.url);
}

type Release = {
  releaseTime?: string;
  type?: string;
  message?: string;
  version?: { name?: string; status?: string };
};

/** What was put at the real address, newest first. */
export async function releases(host: Host, site: string): Promise<string[]> {
  const answer = await call(
    host,
    "GET",
    `${v1(host, `sites/${site}/releases`)}?pageSize=20`,
  );
  return ((answer.releases as Release[]) ?? []).map((one) =>
    [
      one.releaseTime ?? "",
      one.version?.name?.split("/").at(-1) ?? "no version",
      one.version?.status ?? "",
      one.message ?? one.type ?? "",
    ].join("  "),
  );
}

/** Puts an earlier version at the real address again. Firebase keeps the files of the last releases. */
export async function back(host: Host, site: string, version: string) {
  if (!/^[a-z0-9]+$/i.test(version))
    throw new Error("Give the version as `pnpm online releases` shows it");
  await release(host, site, `sites/${site}/versions/${version}`, {
    message: `Back to ${version}`,
  });
}

/** One command, as typed after `pnpm online`. */
export async function run(host: Host, words: string[]): Promise<void> {
  const [what, extra] = words;
  const entry = hostConfig().hosting;
  if (what === "preview" || what === "live") {
    const channel = what === "preview" ? (extra ?? "preview") : undefined;
    const address = channel
      ? await previewAddress(host, entry.site, channel)
      : undefined;
    build();
    const files = readFolder(join(import.meta.dirname, "..", entry.public));
    const version = await makeVersion(host, entry, files);
    await release(host, entry.site, version, { channel });
    host.say(address ? `Preview: ${address}` : "It is at the real address.");
  } else if (what === "releases")
    for (const line of await releases(host, entry.site)) host.say(line);
  else if (what === "back" && extra) {
    await back(host, entry.site, extra);
    host.say(`The real address shows version ${extra} again.`);
  } else
    throw new Error(
      "Use: pnpm online preview [name] | live | releases | back VERSION",
    );
}

if (import.meta.main) {
  try {
    const token = execFileSync("gcloud", ["auth", "print-access-token"], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "inherit"],
    }).trim();
    await run(
      {
        api: "https://firebasehosting.googleapis.com",
        uploads: ["https://upload-firebasehosting.googleapis.com"],
        token,
        project,
        say: console.log,
      },
      process.argv.slice(2),
    );
  } catch (error) {
    console.error(error instanceof Error ? error.message : error);
    process.exitCode = 1;
  }
}
