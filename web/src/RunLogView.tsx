import { memo, useEffect, useRef, useState } from "react";
import { CopyDetails } from "./CopyDetails";
import { Button, LinesChanged, RunLine, RunLog } from "./design";
import { joinOutputs, type LogStep } from "./runLog";
import { runTime } from "./runTime";
import type { LogLine, Run, Tickets } from "./tickets";
import { useAlone } from "./useAlone";

const askEvery = 2000; // milliseconds, while the agent works

const pageSize = 200;

/** What an agent did, line by line. While it works, new lines come by themselves. */
export function RunLogView({ run, api }: { run: Run; api: Tickets }) {
  return <Log key={run.id} run={run} api={api} />;
}

function Log({ run, api }: { run: Run; api: Tickets }) {
  const alone = useAlone();
  // Keep the history out of the render loop. Only copy the visible steps.
  const history = useRef<LogStep[]>([]);
  const last = useRef<number | undefined>(undefined);
  const [end, setEnd] = useState<number>();
  const [steps, setSteps] = useState<LogStep[]>([]);
  const [total, setTotal] = useState(0);
  const start = (end ?? total) - steps.length;
  const [problem, setProblem] = useState("");
  const [loaded, setLoaded] = useState(false);
  const log = useRef<HTMLDivElement>(null);
  const working = run.state === "working";
  function show(until: number) {
    setEnd(until < total ? until : undefined);
    setSteps(history.current.slice(Math.max(0, until - pageSize), until));
  }

  useEffect(() => {
    let current = true;
    let until = end;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function read() {
      while (current) {
        const result = await api.log(run.id, last.current);
        if (!current) return;
        if (!result.ok) {
          setProblem(result.message);
          break;
        }
        setProblem("");
        setLoaded(true);
        if (result.lines.length > 0) {
          const before = history.current.length;
          const all = joinOutputs(result.lines, history.current);
          last.current = result.lines.at(-1)?.number;
          setTotal(all.length);
          // Whoever uses the keyboard on a line keeps it. "Later lines" goes on. A click doesn't stop the log.
          if (
            until === undefined &&
            all.length > pageSize &&
            all.length > before &&
            log.current?.querySelector(":focus-visible")
          ) {
            until = before;
            setEnd(before);
          }
          if (until === undefined) setSteps(all.slice(-pageSize));
          if (result.more) continue;
        }
        break;
      }
      if (working) timer = setTimeout(read, askEvery);
    }
    void read();
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [api, run.id, working, end]);

  if (problem)
    return (
      <p role="alert">
        {problem}
        <CopyDetails message={problem} />
      </p>
    );
  const empty = loaded && total === 0;
  return (
    <>
      {empty && <p>{working ? "Nothing yet." : "There is no log."}</p>}
      {total > pageSize && (
        <div className="w-log-pages">
          <Button
            kind="quiet"
            aria-disabled={!start}
            onClick={() => start && show(start)}
          >
            Earlier lines
          </Button>
          <span>
            {start + 1}–{end ?? total} of {total}
          </span>
          <Button
            kind="quiet"
            aria-disabled={end === undefined}
            onClick={() => end && show(Math.min(total, end + pageSize))}
          >
            Later lines
          </Button>
        </div>
      )}
      <RunLog name={`Log of run ${run.number}`} ref={log} quiet>
        {steps.map((step) => (
          <Line key={step.line.number} step={step} />
        ))}
      </RunLog>
      {!empty && (
        <p>
          {!alone && "Everyone who can see this ticket can read this log. "}
          Known kinds of keys and passwords are hidden, but that can't catch
          everything.
        </p>
      )}
    </>
  );
}

function text(line: LogLine) {
  if (line.cut && !/^\[\d+ bytes left out\]\n/.test(line.text)) {
    return `…${line.text}`;
  }
  return line.text;
}

const Line = memo(function Line({ step }: { step: LogStep }) {
  const { line, output } = step;
  const changed = line.kind === "changed";
  return (
    <RunLine
      kind={line.kind}
      time={runTime(line.happenedAt, "log")}
      result={
        changed ? (
          <LinesChanged added={line.added} removed={line.removed} />
        ) : (
          (output ?? line).failed && "failed"
        )
      }
      more={output && text(output)}
    >
      {line.file || text(line)}
    </RunLine>
  );
});
