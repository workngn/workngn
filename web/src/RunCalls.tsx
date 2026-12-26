import { useCallback, useEffect } from "react";
import { CopyDetails } from "./CopyDetails";
import { callsName, endOf } from "./callWords";
import { AgentUse, AgentUses, Disclosure } from "./design";
import { localFormat } from "./localTime";
import { showHidden } from "./showHidden";
import type { CallList, Run, Tickets } from "./tickets";
import { useAnswer } from "./useAnswer";

const askEvery = 5000; // milliseconds, while the agent works
const isProblem = (result: CallList) => !result.ok;

/** Everything that an agent wanted from connected tools, also what was refused. */
export function RunCalls({ run, api }: { run: Run; api: Tickets }) {
  const load = useCallback(() => api.calls(run.id), [api, run.id]);
  const [result, , reload] = useAnswer<CallList>(load, isProblem);
  const { state } = run;
  useEffect(() => {
    if (state !== "working") return;
    const timer = setInterval(reload, askEvery);
    return () => {
      clearInterval(timer);
      reload(); // what came after the last question
    };
  }, [state, reload]);
  if (result && !result.ok)
    return (
      <p role="alert">
        {result.message}
        <CopyDetails message={result.message} />
      </p>
    );
  if (!result || result.calls.length === 0) return null;
  return (
    <Disclosure name={callsName(run.agent.name, result.calls)}>
      <AgentUses
        name={`What ${run.agent.name} wanted from connected tools in run ${run.number}`}
      >
        {result.calls.map((one) => (
          <AgentUse
            key={one.number}
            kind={
              one.state === "refused"
                ? "refused"
                : one.state === "asked"
                  ? "asked"
                  : "called"
            }
            time={localFormat("clock").format(new Date(one.askedAt))}
            result={endOf(one)}
          >
            {`${one.tool}: ${one.action} ${showHidden(one.fields)}`}
          </AgentUse>
        ))}
      </AgentUses>
      {result.calls.some((call) => call.reason === "needs-owner") && (
        <CopyDetails message="refused, until an owner puts the tool right" />
      )}
    </Disclosure>
  );
}
