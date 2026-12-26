// Uses the test app with the real server and Postgres inside: from the name to quitting, and once more. Its home folder is
// made up, so it touches nobody's data. Usage: desktop/check.sh, with WORKNGN_POSTGRES and WORKNGN_POSTGRES_SUM set.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import {
  existsSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  realpathSync,
  rmSync,
} from "node:fs";
import { connect } from "node:net";
import { join } from "node:path";
import { after, before, test } from "node:test";

// Short, because the path of Postgres's socket may have only 103 letters. Before app.mjs, which asks for the home folder.
const real = process.env.HOME;
const home = realpathSync(mkdtempSync("/tmp/workngn."));
process.env.HOME = home;
process.env.CARGO_TARGET_DIR ??= join(import.meta.dirname, "../target");
const { act, app, finish, folder, open, pause, prepare, settings, stop } =
  await import("./app.mjs");

const port = 8470; // of Workngn itself. A test must not meet somebody's own one
const answers = () =>
  new Promise((done) => {
    const visit = connect(port, "127.0.0.1", () => done(!!visit.destroy()));
    visit.on("error", () => done(false));
  });
const data = join(home, "Library/Application Support/Workngn Local");
const bin = join(app, "Contents/Resources/postgres/bin");
/** Every program of this test that runs. Its app has another folder than any other app. */
const left = () =>
  execFileSync("ps", ["-axo", "pid=,command="], { encoding: "utf8" })
    .split("\n")
    .filter((line) => line.includes(home) || line.includes(`${app}/Contents/`));
/** The rows of a table. The package has no psql. */
const rows = (table) =>
  execFileSync(
    join(bin, "pg_dump"),
    ["-h", join(data, "run"), "-U", "workngn", "-a", "-t", table, "workngn"],
    { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] },
  )
    .split("\n")
    .filter((_, i, all) => {
      const begin = all.findIndex((l) => l.startsWith("COPY "));
      return begin >= 0 && i > begin && i < all.indexOf("\\.");
    });
async function until(what, check) {
  for (const end = Date.now() + 90_000; Date.now() < end; await pause(200)) {
    try {
      if (await check()) return;
    } catch {
      // not yet
    }
  }
  const log = join(folder, "app.log");
  const said = existsSync(log) ? readFileSync(log, "utf8").slice(-2000) : "";
  assert.fail(`never happened: ${what}. The app says: ${said}`);
}

before(async () => {
  // Every copy of the project has the same port here, so another one that tests comes first.
  for (let i = 0; i < 600 && (await answers()); i++) {
    if (!i) console.log(`Something answers at port ${port}. Waiting for it.`);
    await pause(1000);
  }
  assert.equal(
    await answers(),
    false,
    `something still answers at port ${port}, so this can't be tried`,
  );
  await prepare();
});
after(async () => {
  await finish();
  rmSync(home, { recursive: true, force: true });
  process.env.HOME = real;
});

let known;
test("a name is enough to use the real Workngn in the app", async () => {
  await open();
  await until("the account", () => rows("public.users").length === 1);
  assert.match(rows("public.users")[0], /\tAna\t/);
  // The page has used the link, and so the person is signed in.
  await until("the sign-in", () => rows("public.sessions").length === 1);
  known = rows("public.sessions");
  const { server, here } = JSON.parse(readFileSync(settings, "utf8"));
  assert.deepEqual([server, here], [`http://127.0.0.1:${port}/`, true]);
  await stop();
  await until("the end of everything", () => left().length === 0);
  assert.equal(await answers(), false);
});

test("the next start opens it without a question", async () => {
  await open(`http://127.0.0.1:${port}/`, { here: true, told: ["here"] });
  await until("another sign-in", () =>
    rows("public.sessions").some((row) => !known.includes(row)),
  );
  assert.equal(rows("public.users").length, 1);
  known = rows("public.sessions");
  await stop();
  await until("the end of everything", () => left().length === 0);
});

test("a backup is saved while it runs, and opened after a question", async () => {
  const backups = () => readdirSync(join(data, "backups"));
  await open(`http://127.0.0.1:${port}/`, { here: true, told: ["here"] });
  await until("the page", () =>
    rows("public.sessions").some((row) => !known.includes(row)),
  );
  const before = rows("public.sessions");
  act("backups");
  await until("the saved one", () => backups().some((f) => /^saved-/.test(f)));
  await until("what was there before", () =>
    backups().some((f) => /^before-opening-/.test(f)),
  );
  // The app is signed in again after that, in the database from the backup.
  await until("another sign-in", () =>
    rows("public.sessions").some((row) => !before.includes(row)),
  );
  assert.equal(rows("public.users").length, 1);
  assert.equal(backups().length, 2, backups().join());
  await stop();
  await until("the end of everything", () => left().length === 0);
});
