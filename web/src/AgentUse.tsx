import { type Ref, useCallback, useEffect, useState } from "react";
import { MonthField, monthName, sameUse, UseTable } from "./AIUse";
import { sumWords, tokenWords, unknownWords, workWords } from "./agentUseWords";
import type { AgentUseAnswer, AgentUseLine, AI } from "./ai";
import { toolNames } from "./computers";
import { Card, Disclosure, Note } from "./design";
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
  const notKnown = use?.ok && unknownWords(use.total);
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
                {notKnown && <p className="w-quiet w-small">{notKnown}</p>}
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
              The costs are estimates by the coding tool, in US dollars. The
              real bill goes to the owner of the agent's computer, and only that
              bill counts.
              {!owner &&
                " Only you and the owners see these sums. The cost of a single run is on its ticket."}
            </p>
            <Disclosure name="How agents are counted">
              <ul className="ai-notes">
                <li>
                  {owner
                    ? "A run counts for the person who started it, also if the agent belongs to somebody else."
                    : "You see the runs that you started. What others start with your agents isn't here."}
                </li>
                <li>
                  Failed and stopped runs count too. If a result goes back to
                  the agent, that's a new run.
                </li>
                <li>
                  Work counts in the month in which it began. A run that goes on
                  in the next month, after a question, counts in both.
                </li>
                <li>
                  Work that is still going on isn't counted yet, and waiting for
                  an answer is never part of the time.
                </li>
                <li>
                  Text from the cache is what the AI service still had from an
                  earlier request.
                </li>
                <li>
                  Limits for a run and for a day are set on the agent's
                  computer. The monthly limit of AI help doesn't stop agents.
                </li>
                <li>{sameUse} “At least” is always rounded down.</li>
              </ul>
            </Disclosure>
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
    <UseTable title={title}>
      {lines.map((line, index) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: two people can have the same name, and a line keeps nothing
        <tr key={index}>
          <th scope="row">
            {nameOf(line)}
            {line.owner && ` of ${line.owner}`}
            {line.gone && (line.owner ? " (archived)" : " (removed)")}
          </th>
          <td className="w-quiet w-small">
            {" "}
            {workWords(line)}
            <div>{tokenWords(line)}</div>
          </td>
          <td>{sumWords(line)}</td>
        </tr>
      ))}
    </UseTable>
  );
}
