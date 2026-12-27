import {
  type CodingTool,
  type Computer,
  type ToolOnComputer,
  timeOf,
  toolNames,
} from "./computers";
import { hasTexts } from "./replies";
import { runnerName } from "./runnerName";

export type ReadinessLine = {
  text: string;
  /** What to type on the computer. */
  command?: string;
  link?: { text: string; address: string };
};
type Readiness = {
  good: boolean;
  result: string;
  lines: ReadinessLine[];
  /** Such as "Checked 14:02". Empty if the computer never looked. */
  checked: string;
};

/** Read the finding, leaving the instructions on the page. */
export function finding(line: ReadinessLine) {
  const end = line.text.indexOf(". ");
  return end < 0 ? line.text : line.text.slice(0, end + 1);
}

/** Says whether the programs that agents need are on a computer, and what to do if not. */
export function readiness(
  computer: Pick<Computer, "status" | "tools" | "channel">,
  now: Date,
  locale?: string,
): Readiness {
  const { tools } = computer;
  const missing = programLines(tools, false, "claude", runnerName(computer));
  if (!isKnown(tools))
    return { good: false, result: "", lines: missing, checked: "" };
  const online = computer.status === "online";
  const time = timeOf(tools.checkedAt, now, locale);
  const checked = `${online ? "Checked" : "Last checked"} ${time}`;
  const claude = toolOn(tools, "claude");
  const key = keyLine(claude?.key, runnerName(computer));
  const first = missing[0];
  if (!first) {
    const programs = `Git and Claude Code ${claude?.version}`;
    const text = online
      ? `${programs} are installed.`
      : `${programs} were installed at the last check.`;
    return {
      good: !key,
      result: key ? finding(key) : text,
      lines: key ? [{ text }, key] : [{ text }],
      checked,
    };
  }
  const last = key && claude?.state !== "unsupported" ? [key] : [];
  return {
    good: false,
    result: finding(first),
    lines: [...missing, ...last],
    checked,
  };
}

type Tools = NonNullable<Computer["tools"]>;

const isKnown = (tools: Computer["tools"]): tools is Tools =>
  hasTexts(tools, ["git", "checkedAt"]) &&
  Array.isArray((tools as Tools).tools) &&
  (tools as Tools).tools.every((one) =>
    hasTexts(one, ["tool", "state", "version"]),
  );

/** What a computer found out about one coding tool. Undefined if its runner doesn't know the tool. */
export const toolOn = (tools: Computer["tools"], name: CodingTool) =>
  isKnown(tools) ? tools.tools.find((one) => one.tool === name) : undefined;

/** Its owner lets no agent use the tool there. An older runner doesn't say it, and then nobody knows. */
export const notConnected = (tools: Computer["tools"], name: CodingTool) =>
  toolOn(tools, name)?.connected === false;

/** Agents can't use the tool there yet, in this version or on this system. Nobody can do anything about it. */
export const mustWait = (tools: Computer["tools"], name: CodingTool) =>
  ["found", "unsupported"].includes(toolOn(tools, name)?.state ?? "");

const otherNames = ["codex", "opencode", "kimi"] as const;
const needsAnother = "needs another program on the computer";

/** OpenCode accepts only its tested version, because its sandbox depends on it. */
export function versionNotes(tools: Computer["tools"]): string[] {
  // The same as OldestVersion in the runner's packages.
  const known = { claude: "2.1.358", codex: "0.180.0" };
  return (["claude", "codex"] as const).flatMap((name) => {
    const one = toolOn(tools, name);
    if (one?.state !== "ready" || !/^\d+\.\d+\.\d+$/.test(one.version))
      return [];
    if (one.version.localeCompare(known[name], "en", { numeric: true }) <= 0)
      return [];
    return [
      `${toolNames[name]} is newer than the version that Workngn knows. You don't need to do anything.`,
    ];
  });
}

/** Which coding tools are there that agents can't use yet. Undefined if we don't know. */
export function otherTools(tools: Computer["tools"]): string | undefined {
  const words = otherNames.flatMap((name) => {
    const one = toolOn(tools, name);
    if (!one) return [];
    if (one.state === "ready")
      return [
        `${toolNames[name]} ${one.version} is installed${one.connected === false ? ", but not connected" : ""}.`,
      ];
    if (one.state === "found") return [`We found ${toolNames[name]}.`];
    if (one.state === "missing") return [`We didn't find ${toolNames[name]}.`];
    if (one.state === "needsPackages")
      return [`${toolNames[name]} ${needsAnother}.`];
    return [`We couldn't look for ${toolNames[name]}.`];
  });
  if (words.length === 0) return undefined;
  const isReady = (name: CodingTool) => toolOn(tools, name)?.state === "ready";
  const usable = (["claude", ...otherNames] as const)
    .filter(
      (name) =>
        !notConnected(tools, name) && (name === "claude" || isReady(name)),
    )
    .map((name) => toolNames[name]);
  if (usable.length === 0)
    return `${words.join(" ")} No coding tool is connected, so agents can't start.`;
  // Only a computer that can start Kimi names it at all.
  const all = (["claude", ...otherNames] as const).every(
    (name) =>
      usable.includes(toolNames[name]) ||
      (name === "kimi" && !toolOn(tools, name)),
  );
  const names = [usable.slice(0, -1).join(", "), usable.at(-1)]
    .filter(Boolean)
    .join(" and ");
  return `${words.join(" ")} Agents can ${all ? `use ${names}` : `only use ${names} so far`}.`;
}

/** What to do about Git and Claude Code. Empty only if both are there, or if we asked for Git alone. */
export function programLines(
  tools: Computer["tools"],
  onlyGit = false,
  tool: CodingTool = "claude",
  runner = "workngn-runner",
): ReadinessLine[] {
  if (!isKnown(tools)) {
    const text =
      "We don't know yet whether Git and Claude Code are on this computer.";
    return [{ text }];
  }
  if (tool !== "claude") {
    const lines = [gitLine(tools), otherLine(tools, tool, runner)];
    return lines.filter((line) => line !== undefined);
  }
  const claude = toolOn(tools, "claude");
  const lines =
    claude?.state === "unsupported"
      ? [claudeLine(claude)] // then nothing else matters
      : [
          gitLine(tools),
          onlyGit
            ? undefined
            : (claudeLine(claude) ?? connectLine(tools, "claude", runner)),
        ];
  return lines.filter((line) => line !== undefined);
}

function otherLine(
  tools: Tools,
  tool: CodingTool,
  runner: string,
): ReadinessLine | undefined {
  const name = toolNames[tool];
  switch (toolOn(tools, tool)?.state) {
    case "ready":
      return connectLine(tools, tool, runner);
    case "missing":
      return { text: `We didn't find ${name}.` };
    case "tooOld":
      return { text: `${name} is too old. Update it on the computer.` };
    case "needsPackages":
      return { text: `${name} ${needsAnother}.` };
    default:
      return { text: `Agents can't use ${name} on this computer yet.` };
  }
}

/** Only what works there is worth connecting. */
function connectLine(
  tools: Tools,
  tool: CodingTool,
  runner: string,
): ReadinessLine | undefined {
  if (!notConnected(tools, tool)) return undefined;
  return {
    text: `${toolNames[tool]} isn't connected. The computer's owner connects it there, in the Workngn app under “This Computer…”, “Check programs” and “Coding tools”. Without the app, type this on the computer:`,
    command: `${runner} coding-tools connect ${tool}`,
  };
}

function gitLine({ git, gitVersion }: Tools): ReadinessLine | undefined {
  switch (git) {
    case "ready":
      return undefined;
    case "missing":
      return {
        text: "Git isn't installed.",
        link: { text: "Install Git", address: "https://git-scm.com/downloads" },
      };
    case "tooOld":
      return {
        text: `Git ${gitVersion} is too old. Agents need 2.34 or newer. Update it on the computer.`,
        link: { text: "Get Git", address: "https://git-scm.com/downloads" },
      };
    default:
      return {
        text: "We couldn't check Git. Check again, or start it once in a terminal on the computer.",
      };
  }
}

/** Says nothing about an older runner, or one that can't keep a key. */
export function keyLine(
  state: ToolOnComputer["key"] | undefined,
  runner: string,
): ReadinessLine | undefined {
  switch (state) {
    case "missing":
      return {
        text: "There's no key for Claude Code yet. To save one, open “This Computer…” in the Workngn app there, then “Check programs”. Without the app, type this on the computer:",
        command: `${runner} key`,
      };
    case "there":
    case "unsupported":
    case undefined:
      return undefined;
    default:
      return {
        text: "We couldn't check whether there's a key. Check again.",
      };
  }
}

function claudeLine(
  claude: ToolOnComputer | undefined,
): ReadinessLine | undefined {
  switch (claude?.state) {
    case "ready":
      return undefined;
    case "missing":
      return {
        text: "We didn't find Claude Code.",
        link: {
          text: "Install Claude Code",
          address: "https://code.claude.com/docs/en/setup",
        },
      };
    case "tooOld":
      return {
        text: `Claude Code ${claude.version} is too old. Update it on the computer.`,
      };
    case "needsPackages":
      return {
        text: "Agents need more programs there. On Linux: bubblewrap and socat, in a system that lets bubblewrap start. On a Mac with a Workngn of its own: Node and Sandbox Runtime 0.0.84. Install them on the computer.",
      };
    case "unsupported":
      return {
        text: "Agents can't work on this system yet, only on macOS and Linux.",
      };
    case "found":
      return {
        text: "Agents can't use Claude Code on this computer yet. So far, that takes a Mac without a Workngn of its own, and the newest Workngn app or runner there.",
      };
    default:
      return {
        text: "We couldn't check Claude Code. Check again, or start it once in a terminal on the computer.",
      };
  }
}
