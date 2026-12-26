// Tests the program that signs betas and canaries, with keys made for this one run. The app's own answer to such a
// signature is tested in src/updates.rs. Usage: desktop/check.sh
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash, createPrivateKey } from "node:crypto";
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";
import { fileURLToPath } from "node:url";
import { line, list, make, sign } from "../sign-channel.mjs";
import { fits } from "../update.mjs";

const work = mkdtempSync(join(tmpdir(), "workngn-sign-"));
after(() => rmSync(work, { recursive: true }));
const password = "only for this one test";
const { secret, open } = make(password);
const key = createPrivateKey({ key: secret, passphrase: password });
const other = make(password);
const version = "0.1.0-canary.812";
const file = (kind, number = version, name = "Workngn-Canary") =>
  `${name}-${number}-${kind}-macos14.0.app.tar.gz`;

/** A folder with these files, and one with the project's version and the public keys of the three apps. */
let count = 0;
function lay(files, keys = {}) {
  const folder = join(work, `${count++}`);
  mkdirSync(join(folder, "keys"), { recursive: true });
  for (const one of files) writeFileSync(join(folder, one), `made ${one}`);
  for (const [end, text] of Object.entries({
    "": other.open,
    "-beta": "",
    "-canary": open,
    ...keys,
  }))
    writeFileSync(
      join(folder, "keys", `update-key${end}.pub`),
      `# a comment\n${text}\n`,
    );
  writeFileSync(
    join(folder, "keys", "tauri.conf.json"),
    JSON.stringify({ version: "0.1.0" }),
  );
  return folder;
}
const sum = (text) => createHash("sha256").update(text).digest("hex");
const both = [file("apple"), file("intel")];
/** What the build says about its files. */
const sums = (name = "Workngn-Canary", number = version) => ({
  apple: sum(`made ${file("apple", number, name)}`),
  intel: sum(`made ${file("intel", number, name)}`),
});
const run = (
  folder,
  number = version,
  by = key,
  built = sums(),
  count = "812",
) => list(number, built, folder, by, count, join(folder, "keys"));

test("the list has both kinds of Mac, and each signature fits its file", () => {
  const folder = lay(both);
  const all = run(folder);
  assert.equal(all.version, version);
  assert.deepEqual(Object.keys(all.platforms), [
    "darwin-aarch64",
    "darwin-x86_64",
  ]);
  for (const [i, { url, signature }] of Object.values(
    all.platforms,
  ).entries()) {
    assert.equal(
      url,
      `https://github.com/workngn/workngn/releases/download/canary-812/${both[i]}`,
    );
    const path = join(folder, both[i]);
    assert.ok(fits(path, signature, open, version));
    assert.ok(!fits(path, signature, open, "0.1.0-canary.813"));
    assert.ok(!fits(path, signature, other.open, version));
    writeFileSync(path, "changed");
    assert.ok(!fits(path, signature, open, version));
  }
  const news = join(folder, `Workngn-Canary-${version}-news-macos14.0`);
  writeFileSync(news, `Workngn-Canary-${version}-news-macos14.0`);
  assert.ok(fits(news, all.notes, open, version));
});

test("a beta has its own names and its own place", () => {
  const number = "0.1.0-beta.3";
  const files = ["apple", "intel"].map((kind) =>
    file(kind, number, "Workngn-Beta"),
  );
  const folder = lay(files, { "-beta": open, "-canary": "" });
  const built = sums("Workngn-Beta", number);
  assert.ok(
    run(folder, number, key, built, "3").platforms[
      "darwin-aarch64"
    ].url.endsWith(`/beta-0.1.0-3/${files[0]}`),
  );
  assert.throws(
    () => run(folder, number, key, built, "4"),
    /number of this run/,
  );
});

test("it refuses everything that isn't exactly one beta or canary", () => {
  const good = lay(both);
  for (const number of [
    "0.1.0",
    "0.1.0-rc.1",
    "0.1.0-canary.0",
    "0.1.0-beta.3.canary.1",
    "../x",
    "",
  ])
    assert.throws(() => run(good, number), /isn't the number/, number);
  const wrong = {
    "only one Mac": [file("apple")],
    "a file too many": [...both, file("apple", "0.1.0-canary.811")],
    "the files of Workngn": [
      file("apple", version, "Workngn"),
      file("intel", version, "Workngn"),
    ],
    "the files of a beta": [
      file("apple", version, "Workngn-Beta"),
      file("intel", version, "Workngn-Beta"),
    ],
    "two kinds of macOS": [
      file("apple"),
      file("intel").replace("14.0", "15.0"),
    ],
  };
  for (const [what, files] of Object.entries(wrong))
    assert.throws(
      () =>
        run(lay(files), version, key, {
          apple: sum(`made ${files[0]}`),
          intel: sum(`made ${files[1]}`),
        }),
      /isn't a file of|needs one file/,
      what,
    );
});

test("it signs only what the build made, even under the right name", () => {
  const folder = lay(both);
  writeFileSync(join(folder, both[1]), "something else");
  assert.throws(() => run(folder), /isn't the file that was built/);
  const { apple, intel } = sums();
  const good = lay(both);
  assert.throws(
    () => run(good, version, key, { apple: intel, intel: apple }),
    /isn't the file that was built/,
  );
  for (const built of [{ apple }, { apple, intel: "" }, {}])
    assert.throws(() => run(good, version, key, built), /checksum/);
});

test("it refuses a number that this run can't have", () => {
  const folder = lay(both);
  for (const number of ["99.0.0-canary.812", "0.2.0-beta.1"])
    assert.throws(() => run(folder, number), /doesn't fit this project/);
  assert.throws(() => run(folder, "0.1.0-canary.99999"), /number of this run/);
  assert.throws(
    () => list(version, sums(), folder, key, undefined, join(folder, "keys")),
    /number of this run/,
  );
});

test("it signs only with the key of this channel, and never with the one of Workngn", () => {
  const theirs = createPrivateKey({ key: other.secret, passphrase: password });
  assert.throws(() => run(lay(both), version, theirs), /isn't the key/);
  assert.throws(() => run(lay(both, { "-canary": "" })), /isn't the key/);
  for (const end of ["", "-beta"])
    assert.throws(() => run(lay(both, { [end]: open })), /the same key/);
});

test("the command writes the list, and never says anything of the key", () => {
  const folder = lay(both);
  // The program looks for the public keys beside itself.
  copyFileSync(
    fileURLToPath(new URL("../sign-channel.mjs", import.meta.url)),
    join(folder, "keys/sign-channel.mjs"),
  );
  const start = (words, env) =>
    spawnSync(
      process.execPath,
      [join(folder, "keys/sign-channel.mjs"), ...words],
      {
        encoding: "utf8",
        env: { PATH: process.env.PATH, ...env },
      },
    );
  const right = {
    WORKNGN_CHANNEL_KEY: secret,
    WORKNGN_CHANNEL_PASSWORD: password,
    GITHUB_RUN_NUMBER: "812",
  };
  const { apple, intel } = sums();
  const words = ["sign", version, apple, intel, folder];
  const done = start(words, right);
  assert.equal(done.status, 0, done.stderr);
  const written = JSON.parse(
    readFileSync(join(folder, "updates.json"), "utf8"),
  );
  assert.ok(
    fits(
      join(folder, both[0]),
      written.platforms["darwin-aarch64"].signature,
      open,
      version,
    ),
  );
  for (const { url, signature } of Object.values(written.platforms))
    assert.equal(
      readFileSync(join(folder, `${url.split("/").pop()}.sig`), "utf8"),
      signature,
    );
  const parts = secret.split("\n").filter((one) => one && !one.startsWith("-"));
  for (const env of [
    {},
    { ...right, WORKNGN_CHANNEL_PASSWORD: "wrong" },
    { ...right, WORKNGN_CHANNEL_KEY: secret.slice(0, 80) },
  ]) {
    const failed = start(words, env);
    assert.equal(failed.status, 1);
    for (const one of [password, ...parts])
      assert.ok(!(failed.stdout + failed.stderr).includes(one));
  }
  assert.equal(start(["sign", version, folder], right).status, 1); // without the sums
  assert.equal(start(["new", "canary", join(folder, "key")]).status, 1); // nobody is there to type
  assert.equal(start(["new", "stable", join(folder, "key")]).status, 1);
  assert.throws(() => make("short"), /at least 16/);
});

const skip = process.platform === "win32" && "Windows has other terminals";
test("a new key is made in a terminal, which never shows the password", {
  skip,
}, () => {
  const folder = lay([]);
  // Python opens a terminal of its own, because Node can't. It types as soon as it's asked.
  const typed = `
import os, pty, sys
word = sys.argv[1].encode()
child, screen = pty.fork()
if child == 0:
    os.execv(sys.argv[2], sys.argv[2:])
shown, times = b"", 0
while True:
    try:
        part = os.read(screen, 4096)
    except OSError:
        break
    if not part:
        break
    shown += part
    if times < 2 and shown.count(b": ") > times:
        os.write(screen, word + b"\\r")
        times += 1
sys.stdout.buffer.write(shown)
sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]))
`;
  const program = fileURLToPath(
    new URL("../sign-channel.mjs", import.meta.url),
  );
  const file = join(folder, "new.key");
  const start = () =>
    spawnSync(
      "python3",
      ["-c", typed, password, process.execPath, program, "new", "canary", file],
      { encoding: "utf8", timeout: 30_000 },
    );
  const done = start();
  assert.equal(done.status, 0, done.stdout + done.stderr);
  assert.ok(!done.stdout.includes(password));
  const made = readFileSync(file, "utf8");
  assert.ok(
    done.stdout.includes(
      line(createPrivateKey({ key: made, passphrase: password })),
    ),
  );
  assert.equal(statSync(file).mode & 0o777, 0o600);
  assert.equal(start().status, 1); // never over another key
  assert.equal(readFileSync(file, "utf8"), made);
});

test("with a Node that is too old, the programs stop instead of doing nothing", () => {
  const folder = lay([]);
  for (const name of ["sign-channel", "pack-update", "update"]) {
    const text = readFileSync(
      new URL(`../${name}.mjs`, import.meta.url),
      "utf8",
    );
    // An old Node doesn't know import.meta.main.
    writeFileSync(
      join(folder, `${name}.mjs`),
      text.replaceAll("import.meta.main", "import.meta.nothing"),
    );
  }
  for (const name of ["sign-channel", "pack-update", "update"]) {
    const done = spawnSync(process.execPath, [join(folder, `${name}.mjs`)], {
      encoding: "utf8",
    });
    assert.equal(done.status, 1, name);
    assert.match(done.stderr, /Node is too old/, name);
  }
});

test("the key has the form of the tool that makes the one of Workngn", () => {
  const [comment, text] = Buffer.from(line(key), "base64")
    .toString()
    .split("\n");
  assert.match(
    comment,
    /^untrusted comment: minisign public key: [0-9A-F]{16}$/,
  );
  assert.equal(Buffer.from(text, "base64").length, 42);
  assert.ok(sign(Buffer.from("a"), "a", version, key));
});
