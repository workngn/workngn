import { useEffect, useState } from "react";
import { LinesChanged, RunLine, RunLog } from "./design";
import { joinOutputs, type LogStep } from "./runLog";
import type { LogLine, Run, Tickets } from "./tickets";

const askEvery = 2000; // milliseconds, while the agent works

/** What an agent did, line by line. While it works, new lines come by themselves. */
export function RunLogView({ run, api }: { run: Run; api: Tickets }) {
  const [lines, setLines] = useState<LogLine[]>([]);
  const [problem, setProblem] = useState("");
  const [loaded, setLoaded] = useState(false);
  // What was there before must not be read out from the start, only what comes from now on.
  const [upToDate, setUpToDate] = useState(false);
  const [speaks, setSpeaks] = useState(false);
  useEffect(() => {
    if (!upToDate) return;
    const timer = setTimeout(() => setSpeaks(true), 500); // after the old lines are drawn
    return () => clearTimeout(timer);
  }, [upToDate]);
  const working = run.state === "working";
  const last = lines.at(-1)?.number;

  // Each answer asks for the next one. "loaded" and "problem" are no reason to ask again.
  const [round, setRound] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: a new round asks again
  useEffect(() => {
    let current = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    api.log(run.id, last).then((result) => {
      if (!current) return;
      setProblem(result.ok ? "" : result.message);
      if (result.ok) {
        setLoaded(true);
        if (result.lines.length > 0) {
          setLines((old) => [...old, ...result.lines]);
          if (result.more) return; // the new last line asks at once
        }
        setUpToDate(true);
      }
      if (working) timer = setTimeout(() => setRound((n) => n + 1), askEvery);
    });
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [api, run.id, last, working, round]);

  if (problem) return <p role="alert">{problem}</p>;
  if (loaded && lines.length === 0)
    return <p>{working ? "Nothing yet." : "There is no log."}</p>;
  return (
    <>
      <RunLog name={`Log of run ${run.number}`} quiet={!speaks}>
        {joinOutputs(lines).map((step) => (
          <Line key={step.line.number} step={step} />
        ))}
      </RunLog>
      <p>
        Everyone who can see this ticket can read this log. Known kinds of keys
        and passwords are hidden, but that can't catch everything.
      </p>
    </>
  );
}

function Line({ step }: { step: LogStep }) {
  const { line, output } = step;
  const changed = line.kind === "changed";
  return (
    <RunLine
      kind={line.kind}
      time={new Date(line.happenedAt).toLocaleTimeString([], {
        hour: "2-digit",
        minute: "2-digit",
      })}
      result={
        changed ? (
          <LinesChanged added={line.added} removed={line.removed} />
        ) : (
          (output ?? line).failed && "failed"
        )
      }
      more={output?.text && (output.cut ? `…${output.text}` : output.text)}
    >
      {line.file || line.text}
    </RunLine>
  );
}
