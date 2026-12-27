import { useRef, useState } from "react";
import { flushSync } from "react-dom";
import { AgentTextView } from "./AgentText";
import type { Agent } from "./agents";
import { count } from "./changes";
import { type Offered, offeredComments, placeWords } from "./comments";
import type { Computer } from "./computers";
import { Disclosure, Note, Question, SendButton } from "./design";
import { RunModel } from "./ModelFields";
import type { Choice } from "./models";
import { beforeStart } from "./offlineAgent";
import { goOnWords, reach } from "./runWords";
import { showHidden } from "./showHidden";
import type { Preview, Run, Tickets } from "./tickets";

type Props = {
  run: Run;
  agent?: Agent;
  computers: Computer[];
  ticketId: string;
  name: string; // of the ticket, such as APP-12
  api: Tickets;
  /** Says when the question opens and closes. */
  onOpen?: (open: boolean) => void;
  onDone: () => void;
  onCheck: () => void;
};

/**
 * Lets the agent go on with its earlier work: after a finished run with comments, and after another
 * end also without. It costs money, so the person sees before what the agent gets.
 */
export function SendBack(props: Props) {
  const { run, ticketId, api } = props;
  const { name: agent } = run.agent;
  const [first, setFirst] = useState<Preview>();
  const opener = useRef<HTMLDivElement>(null);
  if (!first)
    return (
      <div ref={opener}>
        <SendButton<{ ok: true; preview: Preview }>
          send={() => api.preview(ticketId, undefined, { runId: run.id })}
          onDone={({ preview }) => {
            setFirst(preview);
            props.onOpen?.(true);
          }}
        >
          {run.state === "finished"
            ? `Send back to ${agent}`
            : `Continue with ${agent}`}
        </SendButton>
      </div>
    );
  return (
    <Asked
      {...props}
      first={first}
      onClose={() => {
        flushSync(() => {
          setFirst(undefined);
          props.onOpen?.(false);
        });
        opener.current?.querySelector("button")?.focus();
      }}
    />
  );
}

function Asked(props: Props & { first: Preview; onClose: () => void }) {
  const { run, ticketId, name, api, first, onDone, onClose } = props;
  const back = run.state === "finished";
  const { name: agent } = run.agent;
  const [offered, setOffered] = useState<Offered[]>(() =>
    offeredComments(first),
  );
  const [left, setLeft] = useState<string[]>([]); // comments that the agent shouldn't get
  // What the person would say yes to. Nothing while the server is asked again.
  const [preview, setPreview] = useState<Preview | undefined>(first);
  const [problem, setProblem] = useState("");
  const [choice, setChoice] = useState<Choice>(); // for this run, instead of the agent's own
  const round = useRef(0);

  async function load(leaveOut: string[], again = false) {
    round.current += 1;
    const mine = round.current;
    setPreview(undefined);
    setProblem("");
    const result = await api.preview(ticketId, undefined, {
      runId: run.id,
      leaveOut,
    });
    if (mine !== round.current) return;
    if (!result.ok) {
      setProblem(result.message);
      return;
    }
    setPreview(result.preview);
    if (again) setOffered(offeredComments(result.preview));
  }
  function choose(id: string, on: boolean) {
    const next = on ? left.filter((one) => one !== id) : [...left, id];
    setLeft(next);
    load(next);
  }
  async function send() {
    if (!preview)
      return {
        ok: false,
        message: problem ? "" : "One moment, the text is being put together.",
      } as const;
    const result = await api.change(ticketId, {
      status: "todo",
      start: { ...preview.start, ...choice },
    });
    if (!result.ok && result.unreachable) props.onCheck();
    if (result.ok || !(result.needsYes || result.changed)) return result;
    setLeft([]);
    setChoice(undefined);
    await load([], true);
    return {
      ok: false,
      message: "Something has changed. Read it again before you send it.",
    } as const;
  }
  const current = preview ?? first;
  const away = beforeStart(current, props.agent ? [props.agent] : []);
  const can = reach(current, props.computers);
  const words = [away, goOnWords(current, name, run.work?.branch)]
    .filter(Boolean)
    .join(" ");
  return (
    <Question
      title={back ? `Send this back to ${agent}?` : `Continue with ${agent}?`}
      text={words}
      beforeDetail={
        offered.length > 0 && (
          <fieldset className="talk-choice">
            <legend>{agent} gets these comments</legend>
            <span role="status">
              {count(offered.length - left.length, "comment")} selected
            </span>
            {offered.map(({ id, part }) => (
              <label key={id}>
                <input
                  type="checkbox"
                  checked={!left.includes(id)}
                  onChange={(event) => choose(id, event.target.checked)}
                />
                <span>
                  <span className="talk-quiet">
                    {[part.author, showHidden(placeWords(part))]
                      .filter(Boolean)
                      .join(", ")}
                  </span>
                  <span className="talk-short">{showHidden(part.text)}</span>
                </span>
              </label>
            ))}
          </fieldset>
        )
      }
      detail={
        (can.words.length > 0 || problem) && (
          <>
            {can.words.map((one) => (
              <p key={one}>{one}</p>
            ))}
            {problem && <Note kind="problem">{problem}</Note>}
          </>
        )
      }
      afterDetail={
        <>
          <RunModel
            tool={current.start.tool}
            own={current.start.model}
            choice={choice ?? current.start}
            onChange={({ model, level }) => setChoice({ model, level })}
          />
          {preview && (
            <Disclosure name="See the text">
              <AgentTextView text={can.text} tool={preview.start.tool} asked />
            </Disclosure>
          )}
        </>
      }
      keep="Cancel"
      onKeep={onClose}
    >
      {!problem && (
        <SendButton kind="main" send={send} onDone={onDone}>
          {back ? "Send back" : "Continue run"}
        </SendButton>
      )}
    </Question>
  );
}

/** What stands in the place of the question once there is nothing to send yet. */
export const NothingToSend = ({ agent }: { agent: string }) => (
  <p className="changes-hint">
    To send this back to {agent}, write a comment first. For words from the
    ticket's thread, choose “Add as a comment” there.
  </p>
);
