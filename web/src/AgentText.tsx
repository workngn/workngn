import { createContext, useContext } from "react";
import { type CodingTool, toolNames } from "./computers";
import { SentPart } from "./design";
import { localFormat } from "./localTime";
import { modelWords, runModelWords } from "./models";
import { linkWords } from "./runWords";
import { showHidden } from "./showHidden";
import type { AgentText, Run } from "./tickets";

/** The ticket already has the model choices and the model each run reported. */
export const TicketRunContext = createContext<Run[]>([]);

type Part = AgentText["parts"][number];
type Props = {
  text: AgentText;
  tool?: CodingTool; // that gets it, if it isn't Claude Code
  /** The person is asked before the start, so the project's own file isn't there yet. */
  asked?: boolean;
};

/**
 * Everything that an agent gets to read about a ticket, as plain text. Signs that nobody could see are
 * written out, because words for the agent could hide in them.
 */
export function AgentTextView({ text, tool = "claude", asked }: Props) {
  const run = useContext(TicketRunContext).find((one) => one.id === text.runId);
  if (text.parts.length === 0)
    return <p>The text was deleted, because the run ended 90 days ago.</p>;
  const tools = tool === "claude" ? text.tools : undefined;
  const shown = text.parts.filter((part) => part.gone || part.text);
  return (
    <>
      {run && (
        <p>
          {run.model || run.usedModel
            ? runModelWords(run)
            : modelWords(tool, run)}
        </p>
      )}
      {shown.map((part, index) => (
        <SentPart
          // biome-ignore lint/suspicious/noArrayIndexKey: the list never changes its order
          key={index}
          title={
            part.kind === "comment" && part.file
              ? `Comment on ${showHidden(part.file)}, line ${part.line}${part.side === "old" ? " before the change" : ""}`
              : partNames[part.kind] + partDetail(part)
          }
          by={
            part.chosenBy
              ? `${part.author}, chosen by ${part.chosenBy}`
              : part.author
          }
          removed={
            part.gone &&
            (part.kind === "linked"
              ? "This ticket has changed since, or not everyone here can see it any more, so it isn't shown here."
              : part.gone === "taken_out"
                ? takenOutWords(part.goneBy, part.goneAt)
                : `${removedNames[part.kind]} was ${part.gone} later, so it isn't shown here.`)
          }
        >
          {part.quote && `“${showHidden(part.quote)}”\n`}
          {showHidden(part.text)}
        </SentPart>
      ))}
      {text.skills?.some((skill) => !skill.takenAway) &&
        (tool !== "claude" ? (
          <p>{toolNames[tool]} can't use workspace skills.</p>
        ) : (
          !asked && (
            <p>
              We don't know which skills the agent opened unless the coding tool
              tells us. Look in the log for “Read” and the skill name followed
              by /SKILL.md.
            </p>
          )
        ))}
      {text.skills?.map((skill) => (
        <SentPart
          key={skill.skillId}
          title={`Skill ${skill.name}, version ${skill.version}`}
          removed={
            skill.takenAway &&
            "The agent's owner took it away before this run started, so the agent never got it."
          }
        >
          {showHidden(skill.description)}
        </SentPart>
      ))}
      {text.secrets?.map((secret) => (
        <SentPart
          key={secret.name}
          title={`Secret ${secret.name}`}
          removed={
            secret.takenAway &&
            "The agent's owner took it away before this run started, so the agent never got it."
          }
        >
          {`Only for ${secret.website}. The agent can use it there, but can't read it.`}
        </SentPart>
      ))}
      {tools?.map((tool) => (
        <SentPart
          key={tool.toolId}
          title={`${tool.program ? "Program" : "Connected tool"} ${showHidden(tool.name)}`}
          removed={
            tool.takenAway &&
            "It was removed or turned off before this run started, so the agent never got it."
          }
        >
          {`The agent gets the tool's own words about each action that isn't blocked. ${tool.program ? "The program works on the agent's computer, outside the agent's sandbox." : "The key stays on the server."}`}
        </SentPart>
      ))}
      {text.leftOut > 0 && (
        <p>{text.leftOut} older replies were too much text and are left out.</p>
      )}
      {asked && (
        <p>
          At the start, the computer adds the project's own rules from the file
          CLAUDE.md or AGENTS.md, if there is one. The ticket shows them then.
        </p>
      )}
      <p>
        Workngn adds a few rules, such as working only in the project's folder.{" "}
        {toolNames[tool]} also adds its own instructions, which we can't show.
      </p>
    </>
  );
}

const takenOutWords = (by = "The agent's owner", at?: string) =>
  `${by} deleted these instructions from earlier runs${at ? ` on ${localFormat("long").format(new Date(at))}` : ""}.`;

/** Which file or which ticket it was. */
function partDetail({ kind, file, ticket, link }: Part): string {
  if (kind === "project" && file) return `: ${showHidden(file)}`;
  return ticket && link ? `: ${ticket}, ${linkWords[link]}` : "";
}

const removedNames = {
  instructions: "This text",
  project: "This file",
  title: "The title",
  description: "The description",
  linked: "This ticket",
  message: "This message",
  answer: "This answer",
  comment: "This comment",
  sent: "This message",
};

const partNames = {
  instructions: "Instructions from the agent's owner",
  project: "The project's own rules",
  title: "Title",
  description: "Description",
  linked: "Linked ticket",
  message: "Message",
  answer: "Answer to its question",
  comment: "Comment on the result",
  sent: "Message while it worked",
};
