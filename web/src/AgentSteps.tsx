import { useCallback, useEffect, useId } from "react";
import { Link } from "react-router";
import type { AgentProps } from "./AgentsPage";
import type { Agent } from "./agents";
import { beforeWork } from "./beforeWork";
import { WhatToDo } from "./ComputerReadiness";
import { type Computer, createComputers, type Folder } from "./computers";
import { Card, Note, Step, Steps } from "./design";
import { insideApp } from "./desktopApp";
import { offlineWords } from "./offlineAgent";
import { useAnswer } from "./useAnswer";

type Answer =
  | { ok: true; computer?: Computer; folders: Folder[] }
  | { ok: false; message: string };
const isProblem = (answer: Answer) => !answer.ok;

/** What is still missing before an agent can work. Only its owner sees the steps. */
export function AgentSteps(props: AgentProps & { agent: Agent }) {
  const { agent, base, workspace, accountId, live, onSessionEnded } = props;
  const { computerId } = agent;
  const mine = agent.ownerId === accountId;
  const id = useId();
  const load = useCallback(async (): Promise<Answer> => {
    const api = createComputers(
      window.location.origin,
      workspace.id,
      accountId,
      onSessionEnded,
    );
    const [list, folders] = await Promise.all([
      api.list(),
      api.folders(computerId),
    ]);
    if (!list.ok) return list;
    if (!folders.ok) return folders;
    const computer = list.computers.find((one) => one.id === computerId);
    return { ok: true, computer, folders: folders.folders };
  }, [workspace.id, accountId, onSessionEnded, computerId]);
  const [answer, , reload] = useAnswer<Answer>(load, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (
          ["computers", "projects", "channels", "reload", "back"].includes(
            news.kind,
          )
        )
          reload();
      }),
    [live, reload],
  );

  const away = offlineWords(agent);
  if (away && !mine) return <Note>{away}</Note>;
  if (!answer) return null;
  if (!answer.ok) {
    return mine ? (
      <Note kind="problem">
        We can't tell what this agent still needs. {answer.message}
      </Note>
    ) : null;
  }
  const steps = beforeWork(
    answer.computer,
    answer.folders,
    props.projects,
    agent.tool,
    insideApp(),
  );
  if (!mine) {
    // A folder may be there for a project that this person can't see. So a missing one says nothing.
    const missing = steps.some(
      (step) => step.state !== "done" && step.kind !== "folder",
    );
    return missing ? (
      <Note>
        Ask {agent.ownerName} to finish setting up this agent before it can
        work.
      </Note>
    ) : null;
  }
  if (steps.length === 0) return null;
  const pages = {
    agent: {
      to: `${base}/agents/${agent.id}/edit`,
      text: "Choose another computer",
    },
    computers: { to: `${base}/computers`, text: "See your computers" },
    projects: { to: `${base}/projects`, text: "See all projects" },
  };
  return (
    <section className="agents-users" aria-labelledby={id}>
      <h2 id={id}>Before this agent can work</h2>
      {away && <Note>{away}</Note>}
      <Card>
        <Steps>
          {steps.map((step) => {
            const page = step.page && pages[step.page];
            return (
              <Step key={step.kind} name={step.name} state={step.state}>
                {step.lines.map((line) => (
                  <WhatToDo key={line.text} line={line} />
                ))}
                {page && (
                  <p>
                    <Link to={page.to}>{page.text}</Link>
                  </p>
                )}
              </Step>
            );
          })}
        </Steps>
      </Card>
    </section>
  );
}
