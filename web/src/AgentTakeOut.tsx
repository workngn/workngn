import { useId, useRef, useState } from "react";
import { flushSync } from "react-dom";
import type { Agent, Agents } from "./agents";
import { takeInstructionsOut } from "./confirmationWords";
import { Button, Note, Question, SendButton } from "./design";

/** Lets the owner delete the instructions from the agent's earlier runs, for example because of a password. */
export function AgentTakeOut({ agent, api }: { agent: Agent; api: Agents }) {
  const id = useId();
  const [asking, setAsking] = useState(false);
  const [done, setDone] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);

  /** Closes the question, and puts the focus back on the button that opened it. */
  function close(now: boolean) {
    flushSync(() => {
      setAsking(false);
      setDone(now);
    });
    opener.current?.focus();
  }

  return (
    <section className="agents-users" aria-labelledby={id}>
      <h2 id={id}>Instructions in earlier runs</h2>
      <p>
        Each run keeps the instructions that it got, also after you change them.
        If they contained something private, you can delete them there.
      </p>
      {asking ? (
        <Question
          text={takeInstructionsOut(agent.name)}
          detail={`${agent.name} keeps the instructions it has now, so remove anything private there too. What the AI service and the agent's computer already got can't be taken back. What the agent wrote itself, such as its log or its summary, and backups can still repeat it.`}
          keep="Keep them"
          onKeep={() => close(false)}
        >
          <SendButton
            kind="danger"
            send={() => api.takeInstructionsOut(agent.id)}
            onDone={() => close(true)}
          >
            Delete instructions from earlier runs
          </SendButton>
        </Question>
      ) : (
        <div>
          <Button
            ref={opener}
            onClick={() => {
              setDone(false);
              setAsking(true);
            }}
          >
            Delete instructions from earlier runs
          </Button>
        </div>
      )}
      <div aria-live="polite">
        {done && (
          <Note kind="good">
            The instructions are deleted from all earlier runs.
          </Note>
        )}
      </div>
    </section>
  );
}
