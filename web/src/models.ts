import type { components } from "./api/schema.gen";
import { type CodingTool, toolNames } from "./computers";

export type Level = components["schemas"]["ThinkingLevel"];
/** What an agent works with. An empty text is the coding tool's own choice. */
export type Choice = { model: string; level: Level };

const toolsDefault = "Tool's default";

/** The names that Claude Code documents. Each stands for the newest model of its kind. */
const short: Record<string, string> = {
  fable: "Fable",
  opus: "Opus",
  sonnet: "Sonnet",
  haiku: "Haiku",
};

/** All that the server allows for Codex. Each has a price in its list, see internal/models. */
const forCodex = [
  "gpt-6.3-astra",
  "gpt-6.2-sol",
  "gpt-6.1-terra",
  "gpt-6-luna",
];

/** The same for Kimi. */
const forKimi = ["kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "kimi-k3"];

/** For OpenCode, the owner of the computer chooses the model there. */
const offered: Record<CodingTool, string[]> = {
  claude: Object.keys(short),
  codex: forCodex,
  opencode: [],
  kimi: forKimi,
};

/** What people read before they choose the tool or start a run with it. Undefined if there's nothing to say. */
export const toolWarning = (tool: CodingTool) =>
  tool === "kimi"
    ? "Kimi sends what the agent reads to Moonshot AI. What you send may be used to improve and train the services of Moonshot AI."
    : undefined;

const levels: Record<Level, string> = {
  "": toolsDefault,
  low: "Low",
  medium: "Medium",
  high: "High",
  xhigh: "Extra high",
  max: "Highest",
};

export const levelChoices = (tool: CodingTool) =>
  (Object.keys(levels) as Level[])
    .filter(
      (value) =>
        value === "" ||
        tool === "claude" ||
        (tool === "codex" && value !== "max"),
    )
    .map((value) => ({ value, name: levels[value] }));

/** Only Claude Code can have a model that isn't in our list. */
export const isFullName = (tool: CodingTool, model: string) =>
  tool === "claude" && model !== "" && !(model in short);

export const modelName = (model: string) =>
  model === "" ? toolsDefault : (short[model] ?? model);

export const levelName = (level: Level) => levels[level] ?? level;

/** What someone can choose for one run. A full name is only there if it's the agent's own. */
export const modelChoices = (tool: CodingTool, own: string) =>
  ["", ...offered[tool], ...(isFullName(tool, own) ? [own] : [])].map(
    (value) => ({ value, name: modelName(value) }),
  );

/** Another tool than Claude Code means another company, so people see its name before they say yes. */
const toolWords = (tool: CodingTool) =>
  tool === "claude" ? "" : `Coding tool: ${toolNames[tool]}. `;

export const modelWords = (tool: CodingTool, { model, level }: Choice) =>
  `${toolWords(tool)}Model: ${modelName(model)}. Thinking level: ${levelName(level)}`;

/** The same for a run, with the model that was really used. Empty if nobody chose or knows anything. */
export function runModelWords(
  run: Choice & { usedModel?: string; tool?: CodingTool },
): string {
  const { model, level, usedModel, tool = "claude" } = run;
  const parts = [];
  if (tool !== "claude") parts.push(`Coding tool: ${toolNames[tool]}`);
  if (usedModel && model && model !== usedModel)
    parts.push(`Model: ${usedModel} (chosen: ${modelName(model)})`);
  else if (usedModel || model)
    parts.push(`Model: ${usedModel ?? modelName(model)}`);
  if (level) parts.push(`Thinking level: ${levelName(level)}`);
  return parts.join(". ");
}
