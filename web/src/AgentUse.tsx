import { type Ref, useCallback, useEffect, useState } from "react";
import { MonthField, monthName } from "./AIUse";
import { sumWords, tokenWords, unknownWords, workWords } from "./agentUseWords";
import type { AgentUseAnswer, AgentUseLine, AI } from "./ai";
import { toolNames } from "./computers";
import { Card, Note } from "./design";
import { followFocus } from "./focus";
import type { Live } from "./live";
import { useAnswer } from "./useAnswer";
import { useNewMonth } from "./useCalendar";

const isProblem = (answer: AgentUseAnswer) => !answer.ok;

type Props = { owner: boolean; api: AI; live: Live };

/** What agents used, beside AI help. The server decides what this person may see. */
export function AgentUseSection(props: Props) {
  const [month, setMonth] = useState(""); // empty means the current one, also after midnight
  const [menu] = useState(followFocus);
  return (
    <Month
      menu={menu}
      key={month}
      {...props}
      month={month}
      onChosen={setMonth}
    />
  );
}

type MonthProps = Props & {
  menu: Ref<HTMLSelectElement>;
  month: string;
  onChosen: (month: string) => void;
};

function Month({ owner, api, live, menu, month, onChosen }: MonthProps) {
  const ask = useCallback(() => api.agentUse(month), [api, month]);
  const [use, , reload] = useAnswer<AgentUseAnswer>(ask, isProblem);
  useNewMonth(reload, month);
  useEffect(
    () =>
      live.subscribe((news) => {
        // The end of a run is news about its ticket.
        if (news.kind === "tickets" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  const title = owner ? "Use by agents" : "Your use of agents";
  return (
    <section className="ai-group" aria-label={title}>
      <h2>{title}</h2>
      {use && !use.ok && <Note kind="problem">{use.message}</Note>}
      {use?.ok && (
        <Card>
          <div className="ai-form">
            <MonthField
              menu={menu}
              months={use.months}
              month={use.month}
              onChosen={onChosen}
            />
            {use.total.runs === 0 ? (
              <p className="w-quiet w-small">
                {owner
                  ? `No agent finished any work in ${monthName(use.month)}.`
                  : `No agent finished any work for you in ${monthName(use.month)}.`}
              </p>
            ) : (
              <>
                <p className="ai-sum">
                  {monthName(use.month)}: {workWords(use.total)},{" "}
                  {sumWords(use.total)}
                </p>
                <p className="w-quiet w-small">
                  {tokenWords(use.total).replace(/^./, (a) => a.toUpperCase())}
                </p>
                {use.people && <Lines title="By person" lines={use.people} />}
                <Lines title="By agent" lines={use.agents} />
                <Lines
                  title="By coding tool"
                  lines={use.tools}
                  nameOf={({ name }) =>
                    Object.hasOwn(toolNames, name)
                      ? toolNames[name as keyof typeof toolNames]
                      : "Unknown coding tool"
                  }
                />
                <Lines
                  title="By model"
                  lines={use.models}
                  nameOf={({ name }) => name || "Unknown model"}
                />
              </>
            )}
            <p className="w-quiet w-small">
              {unknownWords(use.total)}
              Text from the cache is what the AI service still had from an
              earlier request. The costs are estimates by the coding tool. The
              real bill goes to the owner of the agent's computer. Work that is
              still going on and answers in channels aren't counted.
              {!owner &&
                " Only you and the owners see these sums. The cost of a single run is on its ticket."}
            </p>
          </div>
        </Card>
      )}
    </section>
  );
}

type LinesProps = {
  title: string;
  lines: AgentUseLine[];
  nameOf?: (line: AgentUseLine) => string;
};

function Lines({ title, lines, nameOf = ({ name }) => name }: LinesProps) {
  return (
    <div className="ai-group">
      <h3>{title}</h3>
      <ul className="ai-lines">
        {lines.map((line, index) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: two people can have the same name, and a line keeps nothing
          <li key={index}>
            <span>
              {nameOf(line)}
              {line.owner && ` of ${line.owner}`}
              {line.gone && (line.owner ? " (archived)" : " (removed)")}
              <span className="w-quiet w-small"> {workWords(line)}</span>
            </span>
            <span>{sumWords(line)}</span>
            <span className="ai-tokens w-quiet w-small">
              {tokenWords(line)}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
