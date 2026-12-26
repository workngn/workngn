import { useCallback, useEffect } from "react";
import { Link } from "react-router";
import { CopyDetails } from "./CopyDetails";
import { AgentUse, AgentUses, Disclosure } from "./design";
import { isWriting, lookupLine, lookupsName } from "./lookups";
import { runTime } from "./runTime";
import type { Lookup, LookupList, Run, Tickets } from "./tickets";
import { useAnswer } from "./useAnswer";

const askEvery = 5000; // milliseconds, while the agent works
const isProblem = (result: LookupList) => !result.ok;

/** What an agent did in the workspace. What it wrote stands first. If that is nothing, nothing is shown. */
export function RunRequests(props: { run: Run; api: Tickets; base: string }) {
  const { run, api, base } = props;
  const load = useCallback(() => api.lookups(run.id), [api, run.id]);
  const [result, , reload] = useAnswer<LookupList>(load, isProblem);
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
  if (!result || result.requests.length === 0) return null;
  const { requests } = result;
  const written = requests.filter(isWriting);
  const others = requests.filter((one) => !isWriting(one));
  const did = `What ${run.agent.name} did in the workspace in run ${run.number}`;
  return (
    <Disclosure name={lookupsName(run.agent.name, requests)}>
      {written.length > 0 && <Uses name={did} list={written} base={base} />}
      {written.length === 0 ? (
        <Uses name={did} list={others} base={base} />
      ) : (
        others.length > 0 && (
          <Disclosure
            name={`${others.length} more request${others.length === 1 ? "" : "s"}`}
          >
            <Uses
              name={`What ${run.agent.name} looked up in run ${run.number}`}
              list={others}
              base={base}
            />
          </Disclosure>
        )
      )}
    </Disclosure>
  );
}

function Uses(props: { name: string; list: Lookup[]; base: string }) {
  return (
    <AgentUses name={props.name}>
      {props.list.map((one) => {
        const { kind, what, result, link } = lookupLine(one, props.base);
        return (
          <AgentUse
            key={one.number}
            kind={kind}
            time={runTime(one.askedAt)}
            result={
              link ? (
                <Link to={link.to}>
                  Open<span className="w-hidden-text"> {link.about}</span>
                </Link>
              ) : (
                result
              )
            }
          >
            {what}
          </AgentUse>
        );
      })}
    </AgentUses>
  );
}
