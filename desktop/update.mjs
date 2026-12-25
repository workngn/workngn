// Makes the updates of a release from its two installers for the Mac: takes the app out of each, packs and signs it, checks
// the signature as the app does, and writes the small file for our website. Only the owner can run it, on their own
// computer, because only they have the key. It uploads nothing.
// Usage: node desktop/update.mjs KEY-FILE "THE CHECKSUMS" Workngn-0.1.0-apple.dmg Workngn-0.1.0-intel.dmg
// The checksums are the lines that the run on GitHub shows. Whoever changes a file in the draft can't change those.
import { execFileSync } from "node:child_process";
import { createHash, createPublicKey, verify } from "node:crypto";
import {
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const read = (app, what) =>
  execFileSync(
    "/usr/libexec/PlistBuddy",
    ["-c", `Print :${what}`, join(app, "Contents/Info.plist")],
    { encoding: "utf8" },
  ).trim();
const lines = (text) =>
  Buffer.from(text, "base64").toString("utf8").trim().split("\n");

/** Whether this key signed exactly this file, with its name, as this version. The app asks the same. */
export function fits(file, signature, key, version) {
  const [, given, comment, whole] = lines(signature);
  const [, open] = lines(key);
  const [sign, pub] = [given, open].map((text) => Buffer.from(text, "base64"));
  if (!sign.subarray(2, 10).equals(pub.subarray(2, 10))) return false; // the number of the key
  const own = createPublicKey({
    key: Buffer.concat([
      Buffer.from("302a300506032b6570032100", "hex"), // says that an Ed25519 key follows
      pub.subarray(10),
    ]),
    format: "der",
    type: "spki",
  });
  const said = comment.replace("trusted comment: ", "");
  const sum = createHash("blake2b512").update(readFileSync(file)).digest();
  return (
    sign.subarray(0, 2).toString() === "ED" &&
    verify(null, sum, own, sign.subarray(10)) &&
    verify(
      null,
      Buffer.concat([sign.subarray(10), Buffer.from(said)]),
      own,
      Buffer.from(whole, "base64"),
    ) &&
    said.split("\t").includes(`version:${version}`) &&
    said.split("\t").includes(`file:${basename(file)}`)
  );
}

/** Signs a file as this version. `more` can hold a password. Otherwise, the tool asks for it. */
export function sign(file, secret, version, more = []) {
  execFileSync(
    process.execPath,
    [
      join(here, "tool/node_modules/@tauri-apps/cli/tauri.js"),
      ...["signer", "sign", "-f", secret, ...more],
      ...(version ? ["--app-version", version] : []),
      file,
    ],
    { stdio: ["inherit", "ignore", "inherit"] },
  );
  return readFileSync(`${file}.sig`, "utf8").trim();
}

/** Signs that this version exists. The file has only its own name in it, and the app checks both, see src/updates.rs. */
export function news(version, system, folder, secret, more) {
  const name = `Workngn-${version}-news-macos${system}`;
  mkdirSync(folder, { recursive: true });
  const file = join(folder, name);
  writeFileSync(file, name);
  const signature = sign(file, secret, version, more);
  return { file, signature };
}

/** Packs an app into one file. Its name says which Macs it is for, and the app checks that, see src/updates.rs. */
export function pack(app, folder) {
  execFileSync("codesign", ["--verify", "--deep", "--strict", app]);
  const kinds = ["workngn", "workbench-runner"].map((program) =>
    execFileSync("lipo", ["-archs", join(app, "Contents/MacOS", program)], {
      encoding: "utf8",
    }).trim(),
  );
  const names = { arm64: ["apple", "aarch64"], x86_64: ["intel", "x86_64"] };
  const [name, kind] = names[kinds[0]] ?? [];
  if (!name || kinds[0] !== kinds[1])
    throw new Error(`This app is for ${kinds.join(" and ")}.`);
  const version = read(app, "CFBundleShortVersionString");
  const system = read(app, "LSMinimumSystemVersion");
  if (!/^\d+\.\d+$/.test(system))
    throw new Error(
      `The app needs macOS ${system}, and it must be two numbers.`,
    );
  mkdirSync(folder, { recursive: true });
  const file = join(
    folder,
    `Workngn-${version}-${name}-macos${system}.app.tar.gz`,
  );
  execFileSync("tar", ["-czf", file, "-C", dirname(app), basename(app)], {
    env: { ...process.env, COPYFILE_DISABLE: "1" }, // no hidden second files of the Mac
  });
  return { file, version, system, target: `darwin-${kind}` };
}

/** Opens an installer without a window, and closes it again. */
function inside(installer, use) {
  const place = mkdtempSync(join(tmpdir(), "workngn-installer-"));
  const quiet = { stdio: ["ignore", "ignore", "inherit"] };
  const how = ["-nobrowse", "-noautoopen", "-readonly", "-mountpoint", place];
  execFileSync("hdiutil", ["attach", ...how, installer], quiet);
  try {
    use(join(place, "Workngn.app"));
  } finally {
    execFileSync("hdiutil", ["detach", place], quiet);
    rmSync(place, { recursive: true });
  }
}

/** Whether the run on GitHub made exactly this file. The text has lines as `shasum` writes them. */
export function made(file, checksums) {
  const sum = createHash("sha256").update(readFileSync(file)).digest("hex");
  return checksums
    .split("\n")
    .map((line) => line.trim().split(/\s+\*?/))
    .some(([one, name]) => one === sum && name === basename(file));
}

/** Refuses an app that must never become an update for everybody. */
export function check(app, key) {
  if (read(app, "CFBundleIdentifier") !== "ai.workngn.desktop")
    throw new Error("This isn't the real app.");
  if (!/^\d+\.\d+\.\d+$/.test(read(app, "CFBundleShortVersionString")))
    throw new Error("Only a finished version can be an update, no trial.");
  // Otherwise, the app was built before the key came in, and could never update itself again.
  if (!readFileSync(join(app, "Contents/MacOS/workngn")).includes(key))
    throw new Error("The app was built without this key. Build it again.");
  // A certificate for apps outside the App Store, which Apple gave out. See "Developer ID" in Apple's TN3127.
  const ours =
    "=anchor apple generic and certificate leaf[field.1.2.840.113635.100.6.1.13]";
  try {
    const how = ["--verify", "--deep", "--strict", "-R", ours];
    execFileSync("codesign", [...how, app], { stdio: "ignore" });
  } catch {
    throw new Error("The app isn't signed with a certificate from Apple.");
  }
}

function release(secret, checksums, installers) {
  const key = readFileSync(join(here, "update-key.pub"), "utf8")
    .split("\n")
    .map((line) => line.trim())
    .find((line) => line && !line.startsWith("#"));
  if (!key) throw new Error("update-key.pub has no key yet.");
  for (const one of installers)
    if (!made(one, checksums))
      throw new Error(`${basename(one)} isn't the file that GitHub made.`);
  const target = process.env.CARGO_TARGET_DIR ?? join(here, "target");
  const folder = join(target, "update");
  rmSync(folder, { recursive: true, force: true });
  const versions = new Set();
  const systems = new Set();
  const platforms = {};
  for (const one of installers)
    inside(one, (app) => {
      check(app, key);
      const { file, version, system, target: kind } = pack(app, folder);
      const signature = sign(file, secret, version);
      if (!fits(file, signature, key, version))
        throw new Error("The signature doesn't fit the key in the app.");
      versions.add(version);
      systems.add(system);
      const place = "https://github.com/workngn/workngn/releases/download";
      platforms[kind] = {
        url: `${place}/v${version}/${basename(file)}`,
        signature,
      };
    });
  if (versions.size !== 1 || Object.keys(platforms).length !== 2)
    throw new Error("It needs both kinds of Mac, in the same version.");
  const list = join(folder, "updates.json");
  const [version] = versions;
  if (systems.size !== 1)
    throw new Error("Both kinds of Mac have to need the same macOS.");
  const { file, signature: notes } = news(version, ...systems, target, secret);
  if (!fits(file, notes, key, version))
    throw new Error("The signature doesn't fit the key in the app.");
  for (const one of [file, `${file}.sig`]) rmSync(one);
  writeFileSync(
    list,
    `${JSON.stringify({ version, notes, platforms }, null, 2)}\n`,
  );
  console.log(
    `Everything is in ${folder}. docs/release.md says what to do with it.`,
  );
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const [, , secret, checksums, ...installers] = process.argv;
  if (installers.length !== 2) {
    console.error(
      'Usage: node desktop/update.mjs KEY-FILE "THE CHECKSUMS" Workngn-0.1.0-apple.dmg Workngn-0.1.0-intel.dmg',
    );
    process.exit(1);
  }
  try {
    release(secret, checksums, installers);
  } catch (e) {
    console.error(`Nothing is ready to publish. ${e.message}`);
    process.exit(1);
  }
}
