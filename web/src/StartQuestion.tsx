import { useEffect, useRef, useState } from "react";
import { AgentTextView } from "./AgentText";
import { Button, Disclosure, Question } from "./design";
import { RunModel } from "./ModelFields";
import { NotYet } from "./NotYet";
import { getsWords, startWords, toolWords, workspaceWords } from "./runWords";
import { endsRun } from "./suggestions";
import type {
  Preview,
  Run,
  Ticket,
  TicketChanges,
  TicketResult,
  Tickets,
} from "./tickets";

type Prompt = { stop: string } | { preview: Preview };
type Accept = () => Promise<TicketResult>;
type Answer = Start | true | undefined;
type Asked = {
  ticketId: string;
  prompt: Prompt;
  answer: (start?: Answer) => void; // nothing means no
};
type Start = Preview["start"];
const cancelled: TicketResult = { ok: false, message: "" };

/**
 * Asks before a change stops an agent or starts one. The server decides when a yes is
 * needed, so no change can start one without it. If something is different by the time of the yes, such
 * as the agent's computer, the server refuses it, and the person is asked again.
 */
export function useTicketQuestion(api: Tickets) {
  const [asked, setAsked] = useState<Asked>();
  const last = useRef<Asked>(undefined);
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
    );
  }

  return [change, asked] as const;
}

export async function changeWithQuestions(
  api: Pick<Tickets, "change" | "runs" | "preview">,
  ticket: Ticket,
  changes: TicketChanges,
  ask: (prompt: Prompt) => Promise<Answer>,
  runs?: Run[],
  accept?: Accept,
): Promise<TicketResult> {
  const { id, assignee } = ticket;
  const { status, agentId, assigneeId } = changes;
  const other =
    assignee?.kind === "agent" &&
    (assigneeId !== undefined ||
      (agentId !== undefined && agentId !== assignee.id));
  const moved =
    assignee?.kind === "agent" && status !== ticket.status ? status : undefined;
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
    if (active && (await ask({ stop: active.agent.name })) !== true)
      return cancelled;
  }

  // A suggested status change is saved by accepting the suggestion.
  if (accept) return accept();
  let result = await api.change(id, changes);
  while (!result.ok && result.needsYes) {
    const answer = await api.preview(id, changes.agentId);
    if (!answer.ok) return answer;
    const start = await ask({ preview: answer.preview });
    if (!start || start === true) return cancelled;
    result = await api.change(id, { ...changes, start });
  }
  return result;
}

type Props = { asked: Asked; name: string };

export function TicketQuestion({ asked, name }: Props) {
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
  return <StartQuestion preview={prompt.preview} answer={answer} name={name} />;
}

function StartQuestion({
  preview,
  answer,
  name,
}: {
  preview: Preview;
  answer: Asked["answer"];
  name: string;
}) {
  const [start, setStart] = useState(preview.start);
  return (
    <Question
      title={`Start ${preview.agentName} on ${name}?`}
      text={startWords(preview, name)}
      detail={
        <>
          <NotYet start={preview.agentName} />
          <p>{getsWords(preview.text)}</p>
          {preview.start.workspace && <p>{workspaceWords(preview)}</p>}
          {preview.text.tools && <p>{toolWords(preview.text)}</p>}
          <RunModel
            tool={preview.start.tool}
            own={preview.start.model}
            choice={start}
            onChange={({ model, level }) =>
              setStart({ ...start, model, level })
            }
          />
          <Disclosure name="See the text">
            <AgentTextView
              text={preview.text}
              tool={preview.start.tool}
              asked
            />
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
