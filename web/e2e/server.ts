import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import { databaseName, serverPort } from "./worker";

export type Server = ReturnType<typeof createServer>;

const { E2E_FILES, E2E_TEMPLATE, E2E_MAIN_DATABASE_URL = "" } = process.env; // set by scripts/e2e.sh

/** The real server, with an empty database of its own. "settings" adds to the usual ones. */
export function createServer(settings: Record<string, string> = {}) {
  const program = `${E2E_FILES}/server`;
  const database = new URL(E2E_MAIN_DATABASE_URL);
  database.pathname = `/${databaseName}`;
  const env = {
    ...process.env,
    DATABASE_URL: database.href,
    LISTEN_ADDR: `127.0.0.1:${serverPort}`,
    FILES_FOLDER: `${E2E_FILES}/uploads-${serverPort}`,
    ...settings,
  };
  let running: ChildProcess | undefined;
  let log = "";
  let latestStart = 0; // where its part of the log begins

  return {
    log: () => log,
    /** What the server printed for the first person, at its latest start. */
    setupCode: () =>
      log
        .match(/Setup code [^:]*: (\w+)/g)
        ?.at(-1)
        ?.split(": ")[1],
    /** The link for the first person, from its latest start. It comes just after "Listening on". */
    async setupLink() {
      for (const end = Date.now() + 5000; Date.now() < end; ) {
        // With the line's end, so that it's never half a link.
        const [, link] =
          /(http\S+\/sign-up#\w+)\n/.exec(log.slice(latestStart)) ?? [];
        if (link) return link;
        await new Promise((wait) => setTimeout(wait, 10));
      }
      throw new Error(`The server printed no link:\n${log}`);
    },
    /** A copy of the finished database that scripts/e2e.sh prepared. It has all tables and nobody in it. */
    emptyDatabase() {
      const sql = [
        "SET client_min_messages = warning",
        `DROP DATABASE IF EXISTS ${databaseName} WITH (FORCE)`,
        `CREATE DATABASE ${databaseName} TEMPLATE ${E2E_TEMPLATE} STRATEGY file_copy`,
      ];
      const commands = sql.flatMap((line) => ["-c", line]);
      const options = ["-X", "-q", "-v", "ON_ERROR_STOP=1"];
      execFileSync("psql", [...options, E2E_MAIN_DATABASE_URL, ...commands], {
        stdio: "pipe",
      });
    },
    /** Returns when the server answers. */
    async start() {
      const started = spawn(program, ["serve"], { env });
      running = started;
      latestStart = log.length; // the log goes on after a restart
      await new Promise<void>((ready, failed) => {
        started.stderr.on("data", (data) => {
          log += String(data);
          if (log.slice(latestStart).includes("Listening on")) ready();
        });
        started.once("exit", () => {
          // Ctrl+C also reaches the server, so it can be gone before anyone ends it.
          if (running === started) running = undefined;
          failed(new Error(`The server stopped by itself:\n${log}`));
        });
      });
    },
    /** Ends the server in the middle of everything, as a power cut would. */
    async kill() {
      const ending = running;
      if (!ending) return;
      await new Promise<void>((gone) => {
        ending.once("exit", gone);
        ending.kill("SIGKILL");
      });
    },
  };
}
