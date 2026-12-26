import type { CodingTool } from "./computers";
import { ChoiceField, Disclosure } from "./design";
import {
  type Choice,
  type Level,
  levelChoices,
  modelChoices,
  modelWords,
  toolWarning,
} from "./models";

type LevelProps = {
  tool: CodingTool;
  value: Level;
  onChange: (level: Level) => void;
};

export function LevelField({ tool, value, onChange }: LevelProps) {
  return (
    <ChoiceField
      label="Thinking level"
      hint="More thinking takes longer and costs more. Not every model has every level."
      value={value}
      onChange={(event) => onChange(event.target.value as Level)}
    >
      {levelChoices(tool).map((one) => (
        <option key={one.value} value={one.value}>
          {one.name}
        </option>
      ))}
    </ChoiceField>
  );
}

type Props = {
  tool?: CodingTool; // the agent's, if it isn't Claude Code
  own: string; // the agent's model
  choice: Choice;
  onChange: (choice: Choice) => void;
};

/** Says what a run will use, and lets the person take something else for this one. */
export function RunModel(props: Props) {
  const { tool = "claude", own, choice, onChange } = props;
  const warning = toolWarning(tool);
  return (
    <>
      {warning && <p>{warning}</p>}
      <Disclosure name={modelWords(tool, choice)}>
        <div className="stack">
          <ChoiceField
            label="Model"
            hint="Only for this run. The agent keeps its own."
            value={choice.model}
            onChange={(event) =>
              onChange({ ...choice, model: event.target.value })
            }
          >
            {modelChoices(tool, own).map((one) => (
              <option key={one.value} value={one.value}>
                {one.name}
              </option>
            ))}
          </ChoiceField>
          <LevelField
            tool={tool}
            value={choice.level}
            onChange={(level) => onChange({ ...choice, level })}
          />
        </div>
      </Disclosure>
    </>
  );
}
