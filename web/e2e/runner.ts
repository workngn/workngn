import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  renameSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from "node:fs";
import { expect } from "@playwright/test";
import { serverPort } from "./worker";

export type Runner = ReturnType<typeof createRunner>;

const confirmation = "Type yes to continue, or press Enter to cancel: ";
const { E2E_FILES } = process.env; // set by scripts/e2e.sh

/** Plays a program on someone's computer that agents use as a tool. It notes each call in a file. */
const notes = `
import { appendFileSync } from "node:fs";
import { createInterface } from "node:readline";
const inputSchema = { type: "object", required: ["text"], properties: { text: { type: "string", description: "The words" } } };
const tools = ["read_notes", "write_note"].map((name) => ({ name, description: name + " of this computer", inputSchema }));
for await (const line of createInterface({ input: process.stdin })) {
  const { id, method, params } = JSON.parse(line);
  let result = { supportedVersions: ["2026-07-28"] };
  if (method === "tools/list") result = { tools };
  if (method === "tools/call") {
    appendFileSync(process.argv[2], params.name + " " + params.arguments.text + "\\n");
    result = { content: [{ type: "text", text: "Noted: " + params.arguments.text }] };
  }
  console.log(JSON.stringify({ jsonrpc: "2.0", id, result }));
}
`;

/**
 * The real runner in its own window, as if on someone's own computer. It keeps its file in an
 * empty folder, so it never touches the files of the person who runs the tests.
 */
export function createRunner({
  other,
}: {
  other?: "codex" | "opencode" | "kimi";
} = {}) {
  const home = mkdtempSync(`${E2E_FILES}/home-`);
  const programs = `${home}/programs`; // the runner looks here first
  // Agents can work with another tool only with a runner that has it switched on.
  const program = `${E2E_FILES}/${other ? `runner-${other}` : "runner"}`;
  mkdirSync(programs, { recursive: true });
  // Linux needs these two packages for agents. Always both pretend ones, because a computer can
  // have only one of them. The runner only looks if they start.
  for (const name of ["bwrap", "socat"])
    writeFileSync(`${programs}/${name}`, "#!/bin/sh\n", {
      mode: 0o700,
    });
  const env: Record<string, string | undefined> = {
    PATH: `${programs}:${process.env.PATH}`,
    HOME: home,
  };
  let running: ChildProcess | undefined;
  let ended: Promise<void> = Promise.resolve();
  let uses = 0; // of the tools for the workspace
  let shown = ""; // by the program that was started last

  function start(...words: string[]) {
    const started = spawn(program, words, { env });
    running = started;
    shown = "";
    const show = (data: unknown) => {
      shown += String(data);
    };
    started.stdout.on("data", show);
    started.stderr.on("data", show);
    ended = new Promise((done) => {
      started.once("exit", () => {
        running = undefined;
        done();
      });
    });
  }

  async function shows(text: string | RegExp) {
    // Trying again after a lost connection can take up to 10 seconds.
    const patience = { timeout: 20_000, message: `the runner shows ${text}` };
    await expect.poll(() => shown, patience).toMatch(text);
  }

  function installWithSandbox(tool: "opencode" | "kimi") {
    for (const name of [tool, "srt"])
      symlinkSync(`${E2E_FILES}/pretend-claude`, `${programs}/${name}`);
    writeFileSync(`${programs}/rg`, "#!/bin/sh\nexit 1\n", { mode: 0o700 }); // Linux needs it to be there
  }

  /** Answers the questions about the rules of a project one by one. An empty answer keeps a rule. */
  async function changeRules(prefix: string, answers: string[]) {
    const window = spawn(program, ["rules", prefix, "--change"], { env });
    let text = "";
    let seen = 0;
    window.stdout.on("data", (data: unknown) => {
      text += String(data);
      for (; text.split("\n> ").length - 1 > seen; seen++)
        window.stdin.write(`${answers[seen]}\n`);
      if (seen === answers.length && text.includes(confirmation)) {
        seen++;
        window.stdin.write("yes\n");
      }
    });
    await new Promise<void>((done) => window.once("close", done));
    expect(text).toContain("Saved.");
  }

  return {
    shows,
    /** Asks the server for a code, and returns it. */
    async startConnecting() {
      start("connect", `http://127.0.0.1:${serverPort}`);
      await shows(/[A-Z]{4}-[A-Z]{4}/);
      return /[A-Z]{4}-[A-Z]{4}/.exec(shown)?.[0] ?? "";
    },
    /** Answers "Is that you?", once the runner asks. */
    async answer(text: "yes" | "no" | "") {
      await shows(confirmation); // it ignores what was typed before
      running?.stdin.write(`${text}\n`);
    },
    /** The pretend Claude Code of web/e2e/claude works until this. */
    letAgentFinish: () => writeFileSync(`${home}/agent-may-finish`, ""),
    /** Lets the working agent use a tool for the workspace, and returns what it hears. */
    async use(name: string, values: Record<string, string>) {
      uses += 1;
      const file = `${home}/agent-uses-${uses}`;
      writeFileSync(`${file}-new`, JSON.stringify({ name, arguments: values }));
      renameSync(`${file}-new`, file); // so that the agent never reads half of it
      await expect
        .poll(() => existsSync(`${file}-answer`), { timeout: 20_000 })
        .toBe(true);
      const { result } = JSON.parse(readFileSync(`${file}-answer`, "utf8"));
      return String(result.content[0].text);
    },
    /** From now on, it works until the test lets it finish again. */
    keepAgentWorking: () => rmSync(`${home}/agent-may-finish`, { force: true }),
    /** The next time that the pretend Claude Code starts, it only asks a question. */
    letAgentAsk: () => writeFileSync(`${home}/agent-may-ask`, ""),
    /** Ask about the review, then change the same line on the next start. */
    letAgentRevise: () => writeFileSync(`${home}/agent-review`, ""),
    /** The next time that it starts, it only asks for a command. */
    letAgentWant: () => writeFileSync(`${home}/agent-may-want`, ""),
    /** Goes online again. */
    async run() {
      start("run");
      await shows("Online. Keep this window open.");
    },
    /** A Codex that breaks if anyone starts it. The runner only looks whether it is there. */
    installCodex() {
      writeFileSync(`${programs}/codex`, "#!/bin/sh\nexit 1\n", {
        mode: 0o755,
      });
    },
    /** The pretend one, for a runner that has Codex switched on. */
    installPretendCodex: () =>
      symlinkSync(`${E2E_FILES}/pretend-claude`, `${programs}/codex`),
    /** The same for OpenCode. It also plays Sandbox Runtime, without any protection. */
    installPretendOpenCode: () => installWithSandbox("opencode"),
    installPretendKimi: () => installWithSandbox("kimi"),
    /** Lets agents work with the runner's other tool in a project, and people read what they changed. */
    allowOther: (prefix: string) =>
      changeRules(prefix, ["", "", "", "", "", "yes", "", "yes"]),
    /** Puts something in the place of Claude Code. The runner starts only the pretend one. */
    installClaude(kind: "pretend" | "strange") {
      const path =
        kind === "pretend" ? `${E2E_FILES}/pretend-claude` : "/bin/echo";
      rmSync(`${programs}/claude`, { force: true });
      symlinkSync(path, `${programs}/claude`);
    },
    /** The pretend one, with the owner's yes to it. Without that, no agent starts. */
    async connectClaude() {
      this.installClaude("pretend");
      expect(await this.command("coding-tools", "connect", "claude")).toContain(
        "Connected: Claude Code.",
      );
    },
    /** Makes a Git project with one commit in the person's home folder, and returns its path. */
    newProject(name: string, rules?: string, largeReview = false) {
      const path = `${env.HOME}/${name}`;
      const git = (...args: string[]) =>
        execFileSync("git", ["-C", path, ...args], { env });
      mkdirSync(path, { recursive: true });
      git("init", "--quiet", "--initial-branch=main");
      git("config", "user.name", "Ana");
      git("config", "user.email", "ana@example.com");
      if (rules) writeFileSync(`${path}/CLAUDE.md`, rules);
      if (largeReview) {
        writeFileSync(`${path}/old-name.txt`, "Keep this name in mind.\n");
        writeFileSync(`${path}/obsolete.txt`, "No longer needed.\n");
      }
      git("add", ".");
      git("commit", "--quiet", "--allow-empty", "-m", "First");
      return path;
    },
    /**
     * Lets agents answer questions in channels, about the files on main. No command does this yet,
     * so it changes the file with the approved folders. Only while the runner is closed.
     */
    allowAnswers() {
      const path = String(
        execFileSync("find", [home, "-name", "folders.json"], { env }),
      ).trim();
      const text = readFileSync(path, "utf8");
      const file = JSON.parse(text, (name, value) =>
        name === "" || !value?.prefix
          ? value
          : {
              ...value,
              rules: {
                from: "main",
                prepare: "",
                commands: [],
                read: [],
                websites: [],
                answers: true,
              },
            },
      );
      writeFileSync(path, JSON.stringify(file));
    },
    /** Runs one command in a second window, while the first may be online. It types yes. */
    async command(...words: string[]) {
      const window = spawn(program, words, { env });
      let text = "";
      let answered = false;
      const show = (data: unknown) => {
        text += String(data);
        if (!answered && text.includes(confirmation)) {
          answered = true;
          window.stdin.write("yes\n");
        }
      };
      window.stdout.on("data", show);
      window.stderr.on("data", show);
      await new Promise<void>((done) => window.once("close", done));
      return text;
    },
    /**
     * Adds a pretend program as a tool, which the runner starts itself. Returns the path of the script, and a
     * function that reads which calls it got.
     */
    async addNotes() {
      const script = `${home}/notes.mjs`;
      const calls = `${home}/notes-calls`;
      writeFileSync(script, notes);
      writeFileSync(calls, "");
      const said = await this.command(
        ...["tools", "add", "Notes", "node", script, calls],
      );
      expect(said).toContain("Added.");
      return { script, calls: () => readFileSync(calls, "utf8") };
    },
    /** Switches on for a project that people can read what an agent changed. It keeps the other rules. */
    showChanges: (prefix: string) =>
      changeRules(prefix, ["", "", "", "", "", "yes", ""]),
    /** Switches on for a project that the computer's owner can allow commands on the page. */
    approveOnPage: (prefix: string) =>
      changeRules(prefix, ["", "", "", "", "", "", "yes"]),
    /** Presses Ctrl+C. */
    async close() {
      running?.kill("SIGINT");
      await ended;
    },
    /** Ends it in the middle of everything, as a power cut would. */
    async kill() {
      running?.kill("SIGKILL");
      await ended;
    },
    /** Waits until it stops by itself. */
    hasEnded: () => ended,
  };
}
