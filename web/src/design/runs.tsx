// What people see of an agent's run: its head, its limits, its log, and the text it received.
import { type ReactNode, type Ref, useState } from "react";
import { Icon } from "./icons";
import { Note, RunState, type RunStateName } from "./parts";
import { AgentSign, AgentWord } from "./signs";

/**
 * The head of a run: which agent, which run, its state, and the buttons. "detail" follows
 * the state, like "for 4 min". "reason" says why it waits or how it ended. The children are
 * a quieter line below, like who started it and where.
 */
export function RunHead(props: {
  agent: string;
  number: number;
  state: RunStateName;
  detail?: ReactNode;
  reason?: ReactNode;
  actions?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <header className="w-run-head">
      <div className="w-run-line">
        <span className="w-run-who">
          <AgentSign name={props.agent} small />
          <span className="w-run-agent">{props.agent}</span>
          <AgentWord />
        </span>
        <span className="w-run-number">Run {props.number}</span>
        <span className="w-run-state">
          <RunState state={props.state} />
          {props.detail && <span className="w-run-detail">{props.detail}</span>}
        </span>
        {props.actions && (
          <span className="w-run-actions">{props.actions}</span>
        )}
      </div>
      {props.reason && <p className="w-run-reason">{props.reason}</p>}
      {props.children && <div className="w-run-more">{props.children}</div>}
    </header>
  );
}

/**
 * An older run, closed to one line: which agent, which run, how it ended, and a detail like
 * the day. It opens to the rest of the run: "reason" and "more" as in a RunHead, then the
 * children, like the result and the log. The line already says who and which run, so no
 * RunHead goes inside. Show the newest run of a ticket open and whole, with a RunHead, and
 * the ones before it like this.
 *
 * "open" says how it starts. After that it stays as the person left it, also when new data
 * arrives, as long as the value of "open" doesn't change. With "fixed" it is always open and
 * has nothing to close it: for a run that works or waits.
 */
export function RunFold(props: {
  agent: string;
  number: number;
  state: RunStateName;
  detail?: ReactNode;
  /** Why it waited or how it ended. */
  reason?: ReactNode;
  /** A quieter line, like who started it and where. */
  more?: ReactNode;
  open?: boolean;
  onToggle?: (open: boolean) => void;
  fixed?: boolean;
  children?: ReactNode;
}) {
  const line = (
    <>
      <span className="w-run-who">
        <AgentSign name={props.agent} small />
        <span className="w-run-agent">{props.agent}</span>
      </span>
      <span className="w-run-number">Run {props.number}</span>
      <span className="w-run-state">
        <RunState state={props.state} />
        {props.detail && <span className="w-run-detail">{props.detail}</span>}
      </span>
    </>
  );
  const body = (
    <div className="w-run-fold-body">
      {props.reason && <p className="w-run-reason">{props.reason}</p>}
      {props.more && <div className="w-run-more">{props.more}</div>}
      {props.children}
    </div>
  );
  if (props.fixed)
    return (
      <div className="w-run-fold w-run-fold-fixed">
        <div className="w-run-line w-run-fold-line">{line}</div>
        {body}
      </div>
    );
  return (
    <details
      className="w-run-fold"
      open={props.open}
      onToggle={(event) => props.onToggle?.(event.currentTarget.open)}
    >
      <summary className="w-run-line w-run-fold-line">
        <span className="w-run-fold-sign">
          <Icon name="opens" size={12} />
        </span>
        {line}
      </summary>
      {body}
    </details>
  );
}

export type RunFact = {
  name: string;
  value: string;
  /** People type or paste it somewhere, like the name of a branch. It gets a "Copy" button. */
  copy?: boolean;
};

/**
 * What to know first about a run that ended. "said" is the agent's own last message, under
 * "name", like "Claude says". "seen" is what the computer saw itself, with the last commands.
 * The two stand apart, so nobody takes the agent's word for a fact.
 */
export function RunSummary(props: {
  name: string;
  said: string;
  /** What follows a message that was too long. */
  more?: ReactNode;
  seen: ReactNode;
  commands: { text: string; failed: boolean }[];
}) {
  return (
    <div className="w-run-summary">
      {props.said && (
        <section className="w-run-part" aria-label={props.name}>
          <p className="w-run-summary-name">{props.name}</p>
          <p className="w-run-said">{props.said}</p>
          {props.more && <p className="w-run-more">{props.more}</p>}
        </section>
      )}
      <section className="w-run-part" aria-label="From the log">
        <p className="w-run-summary-name">From the log</p>
        <p>{props.seen}</p>
        {props.commands.length > 0 && (
          <ul aria-label="Commands run">
            {props.commands.map((one) => (
              <li key={one.text}>
                <code>{one.text}</code>{" "}
                {one.failed ? "ended with an error" : "ended without an error"}
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}

/**
 * What a run left behind. The children are one short line, like "Changed 1 file. Nothing is
 * merged yet." The facts follow by name: the branch, the folder, the computer. Give only
 * the facts there are: without a branch, leave the branch out. "note" is what people should
 * know, in one or more sentences. "warning" is what they must read before they go on, like
 * that Git starts changed files by itself: it has a frame and stands first.
 */
export function RunResult(props: {
  facts: RunFact[];
  note?: ReactNode;
  warning?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className="w-run-result">
      <p className="w-run-result-line">{props.children}</p>
      {props.facts.length > 0 && (
        <dl className="w-run-facts" aria-label="Run details">
          {props.facts.map((fact) => (
            <div key={fact.name}>
              <dt>{fact.name}</dt>
              <dd>
                <code>{fact.value}</code>
                {fact.copy && <CopyButton name={fact.name} text={fact.value} />}
              </dd>
            </div>
          ))}
        </dl>
      )}
      {props.warning && <Note kind="warning">{props.warning}</Note>}
      {props.note && <Note>{props.note}</Note>}
    </div>
  );
}

/** Copies a text that people paste somewhere else. "name" says what it is, like "branch". */
export function CopyButton(props: {
  name: string;
  text: string;
  /** Beside something to do, such as a command. Without it, it looks like a link. */
  button?: boolean;
}) {
  const [said, setSaid] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(props.text);
      setSaid("Copied");
    } catch {
      setSaid("Couldn't copy. Select the text instead.");
    }
    setTimeout(() => setSaid(""), 3000);
  }
  return (
    <>
      <button
        type="button"
        className={props.button ? "w-button" : "w-run-copy"}
        onClick={copy}
      >
        Copy
        <span className="w-hidden-text"> the {props.name.toLowerCase()}</span>
      </button>
      <span className="w-run-copied" role="status">
        {said}
      </span>
    </>
  );
}

/**
 * How much of a limit is used, like time or cost. The words say it; the bar only shows it.
 * "share" goes from 0 to 1. From four fifths on, the bar has the color of "needs you".
 */
export function RunLimit(props: {
  name: string;
  share: number;
  children: ReactNode;
}) {
  const share = Math.min(1, Math.max(0, props.share));
  return (
    <p className="w-limit">
      <span className="w-limit-name">{props.name}</span>
      <span className="w-limit-text">{props.children}</span>
      <span
        className={share >= 0.8 ? "w-limit-bar w-limit-near" : "w-limit-bar"}
        aria-hidden="true"
      >
        <span style={{ width: `${Math.round(share * 100)}%` }} />
      </span>
    </p>
  );
}

/** The log of a run. New lines are read out as they come, unless it is "quiet". */
export function RunLog(props: {
  ref?: Ref<HTMLDivElement>;
  name: string;
  quiet?: boolean;
  children: ReactNode;
}) {
  return (
    <div
      ref={props.ref}
      className="w-log"
      role="log"
      aria-label={props.name}
      aria-live={props.quiet ? "off" : undefined}
    >
      <ol className="w-log-lines">{props.children}</ol>
    </div>
  );
}

const lineWords = {
  said: "Said",
  ran: "Ran",
  output: "Output",
  read: "Read",
  changed: "Changed",
  refused: "Refused",
  note: "",
} as const;

const useWords = {
  searched: "Searched",
  read: "Read",
  commented: "Commented",
  created: "Created",
  suggested: "Suggested",
  asked: "Asked",
  called: "Called",
  refused: "Refused",
} as const;

export type AgentUseKind = keyof typeof useWords;

/** What an agent did in the workspace during a run, like searching or commenting. Looks like the log. */
export function AgentUses(props: { name: string; children: ReactNode }) {
  return (
    <ul className="w-log w-log-lines w-uses" aria-label={props.name}>
      {props.children}
    </ul>
  );
}

/**
 * One request. The children say what it was about, in plain text. "result" is what came of it:
 * how much it found, a link that the person may open, or why it was refused.
 */
export function AgentUse(props: {
  kind: AgentUseKind;
  time: ReactNode;
  result?: ReactNode;
  children: ReactNode;
}) {
  return (
    <li className={`w-log-line w-log-${props.kind}`}>
      <span className="w-log-time">{props.time}</span>
      <span className="w-log-kind">
        {props.kind === "refused" && <Icon name="failed" size={12} />}
        {useWords[props.kind]}
      </span>
      <span className="w-log-what">
        {props.children}
        {props.result && <span className="w-log-result">{props.result}</span>}
      </span>
    </li>
  );
}

export type RunLineKind = keyof typeof lineWords;

/**
 * One line of the log. The kind says what the children are: what the agent said, a command,
 * a file, or a note from us. "result" stands after it, like a label "failed" or the changed
 * lines. "more" opens below, like the output of a command; it is plain text.
 */
export function RunLine(props: {
  kind: RunLineKind;
  time: ReactNode;
  result?: ReactNode;
  more?: ReactNode;
  /** The word on what opens. "Output" if nothing is said. */
  moreName?: string;
  children: ReactNode;
}) {
  const { kind } = props;
  const asCode = kind !== "said" && kind !== "note" && kind !== "output";
  return (
    <li className={`w-log-line w-log-${kind}`}>
      <span className="w-log-time">{props.time}</span>
      <span className="w-log-kind">
        {kind === "refused" && <Icon name="failed" size={12} />}
        {lineWords[kind]}
      </span>
      <span className="w-log-what">
        {kind === "output" ? (
          <pre className="w-log-output">{props.children}</pre>
        ) : asCode ? (
          <code>{props.children}</code>
        ) : (
          props.children
        )}
        {props.result && <span className="w-log-result">{props.result}</span>}
        {props.more && (
          <details className="w-log-more">
            <summary>{props.moreName ?? "Output"}</summary>
            <pre className="w-log-output">{props.more}</pre>
          </details>
        )}
      </span>
    </li>
  );
}

/** How many lines of a file changed. The signs say which is which, not the colors. */
export function LinesChanged(props: { added: number; removed: number }) {
  return (
    <span className="w-lines">
      <span className="w-lines-added" aria-hidden="true">
        +{props.added}
      </span>{" "}
      <span className="w-lines-removed" aria-hidden="true">
        −{props.removed}
      </span>
      <span className="w-hidden-text">
        {props.added} {props.added === 1 ? "line" : "lines"} added,{" "}
        {props.removed} removed
      </span>
    </span>
  );
}

/**
 * One piece of the text that the agent received, like the rules, the ticket or one message.
 * The text is shown as it was sent, as plain text. A piece that was taken back shows
 * "removed" instead. "action" is a button for it, like taking an old version back.
 */
export function SentPart(props: {
  title: string;
  /** The level of the title's heading. 3 if nothing is said. */
  level?: 2 | 3 | 4;
  /** Who wrote it and when. */
  by?: ReactNode;
  /** Said instead of the text, like "This message was deleted." */
  removed?: ReactNode;
  note?: ReactNode;
  action?: ReactNode;
  children?: ReactNode;
}) {
  const Heading = `h${props.level ?? 3}` as const;
  return (
    <section className="w-sent">
      <div className="w-sent-head">
        <Heading className="w-sent-title">{props.title}</Heading>
        {props.by && <span className="w-sent-by">{props.by}</span>}
        {props.action && <span className="w-sent-action">{props.action}</span>}
      </div>
      {props.removed ? (
        <p className="w-sent-removed">{props.removed}</p>
      ) : (
        <pre className="w-sent-text">{props.children}</pre>
      )}
      {props.note && <p className="w-field-hint">{props.note}</p>}
    </section>
  );
}
