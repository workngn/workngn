import { memo, useEffect, useRef, useState } from "react";
import { CopyDetails } from "./CopyDetails";
import { Button, LinesChanged, RunLine, RunLog } from "./design";
import { wasRefused, wasUnreachable } from "./replies";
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
      let retry = run.state === "working";
      while (current) {
        const result = await api.log(run.id, last.current);
        if (!current) return;
        if (!result.ok) {
          setProblem(result.message);
          if (wasUnreachable(result)) {
            retry = true;
          } else {
            // A server response, even one without a message, may revoke access.
            history.current = [];
            last.current = undefined;
            setSteps([]);
            setTotal(0);
            if (wasRefused(result)) retry = false;
          }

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
          // The last command on a pinned page may now have its output.
          const through = until ?? all.length;
          setSteps(all.slice(Math.max(0, through - pageSize), through));
          if (result.more) continue;
        }
        break;
      }
      if (retry) timer = setTimeout(read, askEvery);
    }
    void read();
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [api, run.id, run.state, end]);

  const warning = problem && (
    <p role="alert">
      {problem}
      <CopyDetails message={problem} />
    </p>
  );
  if (problem && !total) return warning;
  const empty = loaded && total === 0;
  return (
    <>
      {warning}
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
