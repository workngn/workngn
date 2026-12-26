// Starts a program in Sandbox Runtime like its own program "srt" does, with one more rule: the port of the
// Workngn on this computer stays closed. Its settings can only open all local ports together, and some tools
// need that. Before the program, the probe has to fail in the same area, see the package area.
//
// node area.mjs LIBRARY SETTINGS RULES PROBE PROGRAM..., where RULES and PROBE are JSON.
import { spawn, spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

const [library, settings, rules, probe, ...program] = process.argv.slice(2);

function refuse(why) {
  console.error(`Error: ${why}`);
  process.exit(1);
}

try {
  const { SandboxManager } = await import(pathToFileURL(library).href);
  const wanted = JSON.parse(readFileSync(settings, "utf8"));
  // Our rules come right after the one that opens local ports: all of them, or only the one of our relay.
  const port = wanted.network.allowLocalBinding
    ? "*"
    : wanted.network.allowLocalPorts?.[0];
  const quote = (words) =>
    words.map((word) => `'${word.replaceAll("'", `'\\''`)}'`).join(" ");
  const inArea = async (words) => {
    const command = await SandboxManager.wrapWithSandbox(quote(words));
    const open = `(allow network-outbound (remote ip "localhost:${port}"))`;
    const parts = command.split(open);
    if (parts.length !== 2)
      throw new Error(
        "Sandbox Runtime writes its rules in another way than we know",
      );
    return `${parts[0]}${open}\n${JSON.parse(rules)}${parts[1]}`; // the last rule that fits counts
  };
  let child;
  let stopped = false;
  for (const signal of ["SIGINT", "SIGTERM"]) {
    process.on(signal, () => {
      stopped = true;
      child?.kill(signal);
    });
  }
  await SandboxManager.initialize(wanted);
  const tried = spawnSync("/bin/sh", ["-c", await inArea(JSON.parse(probe))], {
    encoding: "utf8",
    timeout: 20_000,
  });
  if (tried.status !== 0 || tried.stdout.trim() !== "closed") {
    refuse(
      "the protection around the Workngn on this computer didn't work when we tried it",
    );
  }
  const command = await inArea(program);
  await new Promise((resolve) => setImmediate(resolve)); // a signal from meanwhile
  if (stopped) process.exit(0);
  child = spawn("/bin/sh", ["-c", command], { stdio: "inherit" });
  child.on("error", (error) => refuse(error.message));
  child.on("exit", (code, signal) => {
    SandboxManager.cleanupAfterCommand();
    process.exit(signal === "SIGINT" || signal === "SIGTERM" ? 0 : (code ?? 1));
  });
} catch (error) {
  refuse(error.message);
}
