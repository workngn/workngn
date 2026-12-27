import { useEffect, useRef, useState } from "react";
import { AgentTextView } from "./AgentText";
import type { Agent } from "./agents";
import type { Computer } from "./computers";
import { Button, Buttons, Disclosure, Note, Question } from "./design";
import { RunModel } from "./ModelFields";
import { NotYet } from "./NotYet";
import { beforeStart } from "./offlineAgent";
import { appName, runnerName } from "./runnerName";
import {
  codexCommand,
  getsWords,
  leavesWords,
  reach,
  startWords,
} from "./runWords";
import { canStart, changedWords, stateOf } from "./starts";
import { endsRun } from "./suggestions";
import type {
  Preview,
  Run,
  Ticket,
  TicketChanges,
  TicketResult,
  Tickets,
} from "./tickets";

/**
 * What to ask about. "news" says what changed since the person was asked before. "agentId" is the agent that they
 * just chose. Without it, the ticket has its agent already, and stays with it.
 */
type Prompt =
  { stop: string } | { preview: Preview; news?: string; agentId?: string };
/** The page that asks: the ticket as it shows it, and what gets the ticket as it is now. */
type Page = {
  seenOf: (ticketId: string) => Ticket | undefined;
  onNews: (ticket: Ticket) => void;
};
type Accept = (stop?: string) => Promise<TicketResult>;
type Answer = Start | { other: string } | true | undefined; // "other" is another agent
type Asked = {
  ticketId: string;
  prompt: Prompt;
  answer: (start?: Answer) => void; // nothing means no
};
type Start = Preview["start"];
const cancelled: TicketResult = { ok: false, message: "" };

/**
 * Asks before a change stops an agent or starts one. The server decides when a yes is needed, so no change
 * can start one without it, or stop one that has begun, even a moment ago. If something is different by the
 * time of the yes, such as the agent's computer, the server refuses it, and the person is asked again. The
 * same if someone else moved the ticket or gave it to an agent. "seenOf" returns a ticket as the page shows
 * it, and "onNews" gets it as it is now.
 */
export function useTicketQuestion(
  api: Tickets,
  seenOf: Page["seenOf"],
  onNews: Page["onNews"],
) {
  const [asked, setAsked] = useState<Asked>();
  const last = useRef<Asked>(undefined);
  const latest = useRef(seenOf);
  useEffect(() => {
    latest.current = seenOf;
  });
  useEffect(() => () => last.current?.answer(), []);

  function ask(ticketId: string, prompt: Prompt): Promise<Answer> {
    last.current?.answer(); // only one question at a time
    const before = document.activeElement;
    return new Promise((done) => {
      const one: Asked = {
        ticketId,
        prompt,
        answer: (start) => {
          if (last.current !== one) return;
          last.current = undefined;
          setAsked(undefined);
          if (before instanceof HTMLElement) before.focus(); // the buttons are gone
          done(start);
        },
      };
      last.current = one;
      setAsked(one);
    });
  }

  function change(
    ticket: Ticket,
    changes: TicketChanges,
    runs?: Run[],
    accept?: Accept,
  ) {
    return changeWithQuestions(
      api,
      ticket,
      changes,
      (prompt) => ask(ticket.id, prompt),
      runs,
      accept,
      { seenOf: (id) => latest.current(id), onNews },
    );
  }

  return [change, asked] as const;
}

export async function changeWithQuestions(
  api: Pick<Tickets, "change" | "get" | "runs" | "preview">,
  ticket: Ticket,
  changes: TicketChanges,
  ask: (prompt: Prompt) => Promise<Answer>,
  runs?: Run[],
  accept?: Accept,
  page: Page = { seenOf: () => ticket, onNews: () => {} },
): Promise<TicketResult> {
  const { id, assignee } = ticket;
  const { status, agentId, assigneeId } = changes;
  const other =
    assignee?.kind === "agent" &&
    (assigneeId !== undefined ||
      (agentId !== undefined && agentId !== assignee.id));
  const moved =
    assignee?.kind === "agent" && status !== ticket.status ? status : undefined;
  let agreed: Pick<TicketChanges, "start" | "stop"> = {};
  if (other || (moved && moved !== "todo")) {
    // The board has no run history. Check only cards that could stop an agent.
    if (!runs) {
      const result = await api.runs(id);
      if (!result.ok) return result;
      runs = result.runs;
    }
    // Another assignee ends every open run, as Done does.
    const next = other || !moved ? "done" : moved;
    const active = runs.find((run) => endsRun(run, next));
    if (active) {
      if ((await ask({ stop: active.agent.name })) !== true) return cancelled;
      agreed = { stop: active.id };
    }
  }

  // A suggested status change is saved by accepting the suggestion.
  const save = () =>
    accept ? accept(agreed.stop) : api.change(id, { ...changes, ...agreed });
  // Ask before the first write. If someone unassigned the agent since we
  // opened Backlog, a plain status change could silently move the ticket.
  const previewFirst =
    !accept && ticket.status === "backlog" && moved === "todo" && !other;
  let result = previewFirst ? undefined : await save();
  let news: string | undefined;
  while (
    !result ||
    (!result.ok &&
      (result.stops || (!accept && (result.needsYes || result.changed))))
  ) {
    if (result?.stops) {
      const now = await api.runs(id);
      if (!now.ok) return now;
      const active = now.runs.find((run) => endsRun(run, "done"));
      if (!active) return result; // it has just ended
      if ((await ask({ stop: active.agent.name })) !== true) return cancelled;
      agreed = { ...agreed, stop: active.id };
      result = await save();
      continue;
    }
    let seen: Ticket | undefined;
    if (result?.changed) {
      const now = await api.get(id);
      if (!now.ok) return now;
      seen = now.ticket;
      page.onNews(seen);
      if (!canStart(seen, changes)) return result;
    }
    const answer = await api.preview(id, changes.agentId);
    if (!answer.ok) return answer;
    if (seen) {
      let began: Run | undefined;
      if (
        agreed.start &&
        answer.preview.start.ticketRun > agreed.start.ticketRun
      ) {
        const now = await api.runs(id);
        if (!now.ok) return now;
        began = now.runs[0]; // the newest
      }
      news = changedWords(seen, began);
    }
    // Only now, because an earlier choice of the same person may just have been saved.
    seen ??= page.seenOf(id);
    const start = await ask({
      preview: answer.preview,
      ...(news && { news }),
      ...(changes.agentId && { agentId: changes.agentId }),
    });
    if (!start || start === true) return cancelled;
    if ("other" in start) {
      changes = { ...changes, agentId: start.other }; // and ask about that one
      news = undefined;
      continue;
    }
    agreed = { ...agreed, start: { ...start, ...(seen && stateOf(seen)) } };
    result = await save();
  }
  return result;
}

/** "agents" are those that the person may use. Without them, no other can be chosen. */
type Props = {
  asked: Asked;
  name: string;
  agents?: Agent[];
  computers: Computer[];
};

export function TicketQuestion({ asked, name, agents = [], computers }: Props) {
  const { prompt, answer } = asked;
  if ("stop" in prompt)
    return (
      <Question
        title={`Stop ${prompt.stop} on ${name}?`}
        text={`This change will stop ${prompt.stop}'s work on this ticket.`}
        keep={`Don't stop ${prompt.stop}`}
        onKeep={() => answer()}
      >
        <Button kind="danger" onClick={() => answer(true)}>
          Stop {prompt.stop}
        </Button>
      </Question>
    );
  return (
    <StartQuestion
      preview={prompt.preview}
      news={beforeStart(prompt.preview, agents, prompt.news)}
      others={
        prompt.agentId ? agents.filter((one) => one.id !== prompt.agentId) : []
      }
      answer={answer}
      name={name}
      computers={computers}
    />
  );
}

function StartQuestion({
  preview,
  news,
  others,
  answer,
  name,
  computers,
}: {
  preview: Preview;
  news: string | undefined;
  others: Agent[];
  answer: Asked["answer"];
  name: string;
  computers: Computer[];
}) {
  const [start, setStart] = useState(preview.start);
  const { words, text } = reach(preview, computers);
  const computer = computers.find((one) => one.id === preview.start.computerId);
  const command =
    preview.start.tool === "codex" &&
    preview.computerName &&
    codexCommand(name, computer);
  return (
    <Question
      title={`Start ${preview.agentName} on ${name}?`}
      text={startWords(preview, name)}
      detail={
        <>
          {news && <Note>{news}</Note>}
          <NotYet
            computer={computer}
            tool={preview.start.tool ?? "claude"}
            start={preview.agentName}
          />
          {command && (
            <Note>
              The computer’s owner approves {name} locally. In the{" "}
              {appName(computer)} app, open This Computer… → Check programs →
              Coding tools. If Approve ticket is available, enter {name} and
              choose it. Sign in with ChatGPT when prompted. This page can’t
              check or grant approval.
              <br />
              Anyone who can start this ticket can use the approval within 30
              minutes. If it expires before the run starts, approve it again.
              Feedback uses the same session. Only one run at a time can use a
              remembered sign-in. This uses the owner’s plan and may use
              credits. Dollar limits are estimates.
            </Note>
          )}
          {preview.leaves && <Note>{leavesWords(preview)}</Note>}
          <p>{getsWords(preview.text)}</p>
          {words.map((one) => (
            <p key={one}>{one}</p>
          ))}
        </>
      }
      afterDetail={
        <>
          {command && (
            <Disclosure name="Codex terminal commands">
              <p>
                <code>{command}</code> signs in for this ticket only.
              </p>
              <p>
                <code>
                  {runnerName(computer)} codex-approve {name}
                </code>{" "}
                remembers a separate ChatGPT sign-in for this connection.
                Approve each ticket locally.
              </p>
              <p>
                <code>{runnerName(computer)} codex-forget</code> ends future
                feedback using this sign-in. Work in progress continues.
              </p>
            </Disclosure>
          )}
          <RunModel
            tool={preview.start.tool}
            own={preview.start.model}
            choice={start}
            onChange={({ model, level }) =>
              setStart({ ...start, model, level })
            }
          />
          {others.length > 0 && (
            <Disclosure name="Use another agent this time">
              <Buttons>
                {others.map((one) => (
                  <Button
                    key={one.id}
                    onClick={() => answer({ other: one.id })}
                  >
                    {one.name}
                  </Button>
                ))}
              </Buttons>
            </Disclosure>
          )}
          <Disclosure name="See the text">
            <AgentTextView text={text} tool={preview.start.tool} asked />
          </Disclosure>
        </>
      }
      keep="Don't start agent"
      onKeep={() => answer()}
    >
      <Button kind="main" onClick={() => answer(start)}>
        Start {preview.agentName}
      </Button>
    </Question>
  );
}
