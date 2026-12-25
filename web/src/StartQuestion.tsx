import { useEffect, useRef, useState } from "react";
import { AgentTextView } from "./AgentText";
import { Button, Disclosure, Question } from "./design";
import { RunModel } from "./ModelFields";
import { NotYet } from "./NotYet";
import { getsWords, startWords, toolWords, workspaceWords } from "./runWords";
import type { Preview, TicketChanges, TicketResult, Tickets } from "./tickets";

type Asked = {
  ticketId: string;
  preview: Preview;
  answer: (start?: Start) => void; // nothing means no
};
type Start = Preview["start"];
const cancelled: TicketResult = { ok: false, message: "" };

/**
 * Asks before a change starts an agent, because that costs money. The server decides when a yes is
 * needed, so no change can start one without it. If something is different by the time of the yes, such
 * as the agent's computer, the server refuses it, and the person is asked again.
 */
export function useStartQuestion(api: Tickets) {
  const [asked, setAsked] = useState<Asked>();
  const last = useRef<Asked>(undefined);
  useEffect(() => () => last.current?.answer(), []);

  function ask(ticketId: string, preview: Preview): Promise<Start | undefined> {
    last.current?.answer(); // only one question at a time
    const before = document.activeElement;
    return new Promise((done) => {
      const one: Asked = {
        ticketId,
        preview,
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

  /** Changes a ticket. Without a yes, nothing changes, and there is no message either. */
  async function change(
    ticketId: string,
    changes: TicketChanges,
  ): Promise<TicketResult> {
    let result = await api.change(ticketId, changes);
    while (!result.ok && result.needsYes) {
      const answer = await api.preview(ticketId, changes.agentId);
      if (!answer.ok) return answer;
      const start = await ask(ticketId, answer.preview);
      if (!start) return cancelled;
      result = await api.change(ticketId, { ...changes, start });
    }
    return result;
  }

  return [change, asked] as const;
}

type Props = { asked: Asked; name: string };

export function StartQuestion({ asked, name }: Props) {
  const { preview, answer } = asked;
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
