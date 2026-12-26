// Packs an app for the Mac into the file that updates an installed one. It signs nothing: update.mjs does that for Workngn, and
// sign-channel.mjs for a beta or a canary.
// Usage: node desktop/pack-update.mjs "…/Workngn Canary.app" FOLDER   only for a beta or a canary, from build.sh
import { execFileSync } from "node:child_process";
import { mkdirSync } from "node:fs";
import { basename, dirname, join } from "node:path";

/** One line of what an app says about itself. */
export const read = (app, what) =>
  execFileSync(
    "/usr/libexec/PlistBuddy",
    ["-c", `Print :${what}`, join(app, "Contents/Info.plist")],
    { encoding: "utf8" },
  ).trim();

/** Packs an app into one file. Its name says which Macs it is for, and the app checks that, see src/updates.rs. */
export function pack(app, folder) {
  execFileSync("codesign", ["--verify", "--deep", "--strict", app]);
  const title = basename(app, ".app");
  const channel = { "Workngn Beta": "beta", "Workngn Canary": "canary" }[title];
  const end = channel ? `-${channel}` : "";
  const kinds = [`workngn${end}`, `workbench-runner${end}`].map((program) =>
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
    `${channel ? title.replace(" ", "-") : "Workngn"}-${version}-${name}-macos${system}.app.tar.gz`,
  );
  execFileSync("tar", ["-czf", file, "-C", dirname(app), basename(app)], {
    env: { ...process.env, COPYFILE_DISABLE: "1" }, // no hidden second files of the Mac
  });
  return { file, version, system, target: `darwin-${kind}` };
}

// For update.mjs too, which begins with this file. Otherwise, both would do nothing and look fine.
if (import.meta.main === undefined)
  throw new Error("Node is too old. It has to be 24.2 or newer, see .nvmrc.");
if (import.meta.main) {
  const [, , app = "", folder] = process.argv;
  if (!folder || !/^Workngn (Beta|Canary)\.app$/.test(basename(app)))
    throw new Error("Only a beta or a canary is packed without its signature.");
  console.log(pack(app, folder).file);
}
