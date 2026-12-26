// Signs the updates of Workngn Beta and Workngn Canary, and writes the list that their apps ask for. A job on GitHub runs
// it, so it uses nothing but Node itself, never opens or starts what was built, and publishes nothing. It can't sign for
// Workngn: update.mjs does that, on the owner's computer, with a key that never comes to GitHub.
//
//   node desktop/sign-channel.mjs new canary SECRET-FILE   once, by the owner alone. It asks for a password
//   node desktop/sign-channel.mjs sign 0.1.0-canary.812 APPLE-SUM INTEL-SUM FOLDER
//
// FOLDER has the two files that build.sh made on both kinds of Mac, such as
// Workngn-Canary-0.1.0-canary.812-apple-macos14.0.app.tar.gz. The signatures are written beside them,
// as .sig files, and the list with all of them as updates.json.
// The two sums are the SHA-256 of these files. They come from the output of the job that made them, not with the files:
// whoever could swap a file on its way could swap a sum beside it too.
// WORKNGN_CHANNEL_KEY is what stands in the secret file, and WORKNGN_CHANNEL_PASSWORD its password.
import {
  createHash,
  createPrivateKey,
  createPublicKey,
  sign as ed25519,
  generateKeyPairSync,
  verify,
} from "node:crypto";
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { basename, dirname, join } from "node:path";
import { createInterface } from "node:readline";
import { Writable } from "node:stream";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const names = { beta: "Workngn-Beta-", canary: "Workngn-Canary-" };
const base64 = (data) => Buffer.from(data).toString("base64");

/** The half that everybody may know, without what stands around it in a key: the last 32 bytes. */
const open = (key) =>
  createPublicKey(key).export({ format: "der", type: "spki" }).subarray(-32);
/** A key's number, by which a signature names it. Made from the key, so nothing else has to be kept. */
const number = (key) =>
  createHash("sha256").update(open(key)).digest().subarray(0, 8);

/** The line for update-key-….pub, in the form that the app's library reads. */
export function line(key) {
  const text = base64(
    Buffer.concat([Buffer.from("Ed"), number(key), open(key)]),
  );
  const shown = Buffer.from(number(key)).reverse().toString("hex");
  return base64(
    `untrusted comment: minisign public key: ${shown.toUpperCase()}\n${text}\n`,
  );
}

/** Signs a file with its name and its version. The app refuses it for every other name or version. */
export function sign(bytes, name, version, key) {
  const sum = createHash("blake2b512").update(bytes).digest();
  const own = ed25519(null, sum, key);
  const said = `timestamp:${Math.floor(Date.now() / 1000)}\tfile:${name}\tversion:${version}`;
  const whole = Buffer.concat([own, Buffer.from(said)]);
  const all = ed25519(null, whole, key);
  const pub = createPublicKey(key);
  if (!verify(null, sum, pub, own) || !verify(null, whole, pub, all))
    throw new Error("The signature is wrong.");
  const first = base64(Buffer.concat([Buffer.from("ED"), number(key), own]));
  return base64(
    `untrusted comment: signature of ${name}\n${first}\ntrusted comment: ${said}\n${base64(all)}\n`,
  );
}

/** The line in the file of a public key. Empty if there is none yet. */
const kept = (folder, end) =>
  readFileSync(join(folder, `update-key${end}.pub`), "utf8")
    .split("\n")
    .map((one) => one.trim())
    .find((one) => one && !one.startsWith("#")) ?? "";

/**
 * The list for one version. `sums` are the checksums of the files for both kinds of Mac, and `run` is GitHub's number of
 * this run. `project` is the folder with the project's version and the public keys that the apps were built with.
 */
export function list(version, sums, folder, key, run, project = here) {
  const [, number, channel, count] =
    /^(\d+\.\d+\.\d+)-(beta|canary)\.([1-9]\d*)$/.exec(version) ?? [];
  if (!channel)
    throw new Error(`${version} isn't the number of a beta or a canary.`);
  // Apps never go back. So a number that is far too high would keep everybody who takes it from all later updates.
  const { version: ours } = JSON.parse(
    readFileSync(join(project, "tauri.conf.json"), "utf8"),
  );
  if (number !== ours)
    throw new Error(`${version} doesn't fit this project, which is ${ours}.`);
  if (channel === "canary" && count !== run)
    throw new Error(
      `${version} doesn't end with the number of this run on GitHub, ${run ?? "because this isn't one"}.`,
    );
  for (const kind of ["apple", "intel"])
    if (!/^[0-9a-f]{64}$/.test(sums[kind] ?? ""))
      throw new Error(`The checksum of the file for ${kind} is missing.`);
  if (kept(project, `-${channel}`) !== line(key))
    throw new Error(
      `This isn't the key in update-key-${channel}.pub, so no app would take the update.`,
    );
  for (const other of ["", "-beta", "-canary"])
    if (other !== `-${channel}` && kept(project, other) === line(key))
      throw new Error(`update-key${other}.pub has the same key.`);
  const start = `${names[channel]}${version}-`;
  const files = readdirSync(folder).filter((one) => one.endsWith(".tar.gz"));
  const found = files.map((file) => {
    const [, kind, system] =
      /^(apple|intel)-macos(\d+\.\d+)\.app\.tar\.gz$/.exec(
        file.startsWith(start) ? file.slice(start.length) : "",
      ) ?? [];
    if (!kind) throw new Error(`${file} isn't a file of ${version}.`);
    const bytes = readFileSync(join(folder, file)); // once, so that exactly these are signed
    if (createHash("sha256").update(bytes).digest("hex") !== sums[kind])
      throw new Error(`${file} isn't the file that was built.`);
    return { file, bytes, kind, system };
  });
  const systems = new Set(found.map((one) => one.system));
  const kinds = new Set(found.map((one) => one.kind));
  if (found.length !== 2 || kinds.size !== 2 || systems.size !== 1)
    throw new Error("It needs one file for each kind of Mac, for one macOS.");
  const tag =
    channel === "canary" ? `canary-${count}` : `beta-${number}-${count}`;
  const place = `https://github.com/workngn/workngn/releases/download/${tag}`;
  const platforms = {};
  for (const { file, bytes, kind } of found.sort((a, b) =>
    a.file < b.file ? -1 : 1,
  ))
    platforms[kind === "apple" ? "darwin-aarch64" : "darwin-x86_64"] = {
      url: `${place}/${file}`,
      signature: sign(bytes, file, version, key),
    };
  // Signs that this version exists. What is signed is only its own name, see src/updates.rs.
  const news = `${start}news-macos${[...systems][0]}`;
  return {
    version,
    notes: sign(Buffer.from(news), news, version, key),
    platforms,
  };
}

/** Asks without showing what is typed. */
function ask(question) {
  if (!process.stdin.isTTY)
    throw new Error(
      "Run this yourself in a terminal, because it asks for a password.",
    );
  const nothing = new Writable({ write: (_part, _kind, done) => done() });
  const input = createInterface({
    input: process.stdin,
    output: nothing,
    terminal: true,
  });
  // Only now, because from here on the terminal itself shows nothing either.
  process.stdout.write(question);
  return new Promise((done) =>
    input.question("", (text) => {
      input.close();
      process.stdout.write("\n");
      done(text);
    }),
  );
}

/** Makes a key. The secret half is locked with the password, and nobody but this person can read its file. */
export function make(password) {
  if (password.length < 16)
    throw new Error("Choose a password with at least 16 characters.");
  const { privateKey } = generateKeyPairSync("ed25519");
  return {
    secret: privateKey.export({
      format: "pem",
      type: "pkcs8",
      cipher: "aes-256-cbc",
      passphrase: password,
    }),
    open: line(privateKey),
  };
}

async function main([what, which, ...more]) {
  const where = more.at(-1);
  if (what === "new" && names[which] && more.length === 1) {
    const password = await ask("A long password for the new key: ");
    if ((await ask("Once more: ")) !== password)
      throw new Error("The two passwords differ.");
    const { secret, open } = make(password);
    writeFileSync(where, secret, { mode: 0o600, flag: "wx" }); // never over another key
    console.log(
      `The secret half is in ${where}. Keep it outside this project, and never send it to anybody.\nPut this line into desktop/update-key-${which}.pub:\n\n${open}`,
    );
  } else if (what === "sign" && more.length === 3) {
    const {
      WORKNGN_CHANNEL_KEY: secret,
      WORKNGN_CHANNEL_PASSWORD: passphrase,
      GITHUB_RUN_NUMBER: run,
    } = process.env;
    if (!secret || !passphrase)
      throw new Error(
        "WORKNGN_CHANNEL_KEY or WORKNGN_CHANNEL_PASSWORD is missing.",
      );
    let key;
    try {
      key = createPrivateKey({ key: secret, passphrase });
    } catch {
      throw new Error("The key doesn't open with this password."); // the reason could hold a part of it
    }
    if (key.asymmetricKeyType !== "ed25519")
      throw new Error("This is another kind of key.");
    const [apple, intel] = more;
    const all = list(which, { apple, intel }, where, key, run);
    for (const { url, signature } of Object.values(all.platforms))
      writeFileSync(join(where, `${basename(url)}.sig`), signature);
    writeFileSync(
      join(where, "updates.json"),
      `${JSON.stringify(all, null, 2)}\n`,
    );
    console.log(
      `Signed ${which}: ${Object.values(all.platforms)
        .map((one) => basename(one.url))
        .join(", ")}`,
    );
  } else {
    throw new Error(
      "The first lines of desktop/sign-channel.mjs say how to use it.",
    );
  }
}

if (import.meta.main === undefined)
  throw new Error("Node is too old. It has to be 24.2 or newer, see .nvmrc.");
if (import.meta.main)
  main(process.argv.slice(2)).catch((e) => {
    console.error(`It stopped, and nothing was made. ${e.message}`);
    process.exit(1);
  });
