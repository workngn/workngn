import { type ReactNode, useCallback, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { FileOfRun } from "./ChangedFile";
import {
  type ChangeList,
  type ChangeListResult,
  type Changes,
  count,
  notShown,
  openAtFirst,
  readView,
  saveView,
  type View,
} from "./changes";
import {
  Button,
  EmptyState,
  ErrorState,
  LinesChanged,
  Note,
  Question,
  SendButton,
} from "./design";
import type { Live } from "./live";
import { CantShow, Loading } from "./NotLoaded";
import type { Talk } from "./RunTalk";
import { useTicketNews } from "./TicketPages";
import { useAnswer } from "./useAnswer";
import { useNarrow } from "./useNarrow";
import "./board.css"; // the look of the switch
import "./changes.css";

type Props = {
  runId: string;
  api: Changes;
  live: Live;
  agent: string;
  computer: string;
  branch: string;
  /** What else isn't shown, because it isn't on the branch. */
  leftOut?: string[];
  /** What people say about the lines. */
  talk?: Talk;
  /** Only if the reader owns the computer: the project's prefix, for the command that shows the lines. */
  ownersPrefix?: string;
  /** What the runner is called on that computer. */
  runner: string;
  /** Stands below the files. "know" is all that the reader couldn't see. Not while the changes are missing. */
  foot?: (know: string[], readable: boolean) => ReactNode;
};

/** Changes that aren't there are an answer too, because someone may have lost access. */
const isLoadProblem = (result: ChangeListResult) =>
  !result.ok && !result.missing;

/** The files that an agent changed in one run, and their lines. */
export function ChangesView(props: Props) {
  const { api, runId, live } = props;
  const [result, , reload] = useAnswer<ChangeListResult>(
    useCallback(() => api.list(runId), [api, runId]),
    isLoadProblem,
  );
  useTicketNews(live, undefined, reload);
  // Files is replaced when the state changes. Only focus after our own deletion.
  const removedHere = useRef(false);
  function onRemove() {
    removedHere.current = true;
    reload();
  }
  const focusNotice = useCallback((notice: HTMLDivElement | null) => {
    if (notice && removedHere.current) {
      removedHere.current = false;
      notice.focus();
    }
  }, []);
  if (!result) return <Loading />;
  if (!result.ok && !result.missing)
    return (
      <CantShow title="The changes can't be shown" message={result.message} />
    );
  if (!result.ok)
    return (
      <ErrorState align="left" title="The changes can't be shown" level={2}>
        They don't exist, or you can't see them.
      </ErrorState>
    );
  const { state, files } = result.changes;
  if (state === "nothing" || (state === "here" && files.length === 0))
    return (
      <EmptyState align="left" title="No files changed" level={2}>
        {props.agent} changed nothing in this run.
      </EmptyState>
    );
  // With the lines there are new files to open at first.
  return (
    <Files
      key={state}
      {...props}
      changes={result.changes}
      onRemove={onRemove}
      focusNotice={focusNotice}
    />
  );
}

type FilesProps = Props & {
  changes: ChangeList;
  onRemove: () => void;
  focusNotice: (notice: HTMLDivElement | null) => void;
};

function Files(props: FilesProps) {
  const { changes, api, branch } = props;
  const { files, more = 0, state } = changes;
  const [chosen, setChosen] = useState(readView);
  const [open] = useState(() => openAtFirst(files));
  const narrow = useNarrow();
  const readable = state === "here";
  const view = narrow ? "inline" : chosen;
  const why = readable ? "" : stateWords(props, state);
  const left = [
    ...(readable ? notShown(changes) : []),
    ...(props.leftOut ?? []),
  ];
  const sum = (kind: "added" | "removed") =>
    files.reduce((all, file) => all + file[kind], 0);
  function choose(next: View) {
    setChosen(next);
    saveView(next);
  }
  return (
    <section className="changes" aria-labelledby="changes-files">
      {why && (
        <div
          role="status"
          tabIndex={state === "deleted" ? -1 : undefined}
          ref={state === "deleted" ? props.focusNotice : undefined}
        >
          <Note>{why}</Note>
        </div>
      )}
      {left.length > 0 && (
        <details className="changes-left">
          <summary>Not everything is shown</summary>
          <ul className="changes-know">
            {left.map((one) => (
              <li key={one}>{one}</li>
            ))}
          </ul>
        </details>
      )}
      {files.length > 0 && (
        <>
          <div className="changes-tools">
            <h2 id="changes-files">
              {count(files.length + more, "file")} changed
            </h2>
            {/* Without the files that aren't in the list, the sum would be wrong. */}
            {more === 0 && (
              <LinesChanged added={sum("added")} removed={sum("removed")} />
            )}
            {readable && !narrow && (
              <fieldset className="view-switch">
                <legend className="w-hidden-text">How to show changes</legend>
                <button
                  type="button"
                  aria-pressed={view === "inline"}
                  onClick={() => choose("inline")}
                >
                  Inline
                </button>
                <button
                  type="button"
                  aria-pressed={view === "beside"}
                  onClick={() => choose("beside")}
                >
                  Side by side
                </button>
              </fieldset>
            )}
          </div>
          {readable && props.talk?.open && (
            <p className="changes-hint">
              To comment on a line, choose its number. On a keyboard, the up and
              down arrows go from line to line.
            </p>
          )}
          <ul className="changes-files">
            {files.map((file) => (
              <li key={file.number}>
                <FileOfRun
                  file={file}
                  runId={props.runId}
                  api={api}
                  view={view}
                  branch={branch}
                  open={open.has(file.number)}
                  readable={readable}
                  talk={props.talk}
                />
              </li>
            ))}
          </ul>
        </>
      )}
      {readable && (
        <p className="changes-hint">
          Everyone who can see this ticket can read these changes. Known kinds
          of keys are hidden, but that can't catch everything.
        </p>
      )}
      {state !== "coming" &&
        state !== "unsaved" &&
        props.foot?.(left, readable)}
      {changes.mayDelete && files.length > 0 && <Remove {...props} />}
    </section>
  );
}

/** For the owner of the computer and owners of the workspace, for example because of a key. */
function Remove({ api, runId, branch, computer, onRemove }: FilesProps) {
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  if (!asking)
    return (
      <div>
        <Button ref={opener} kind="quiet" onClick={() => setAsking(true)}>
          Delete the changes from this server
        </Button>
      </div>
    );
  return (
    <Question
      title="Delete these changes from this server?"
      text={`Nobody can read them here any more, and they don't come back.${branch ? ` The branch ${branch} on ${computer} stays.` : ""}`}
      keep="Keep the changes"
      onKeep={() => {
        flushSync(() => setAsking(false));
        opener.current?.focus();
      }}
    >
      <SendButton
        kind="danger"
        send={() => api.remove(runId)}
        onDone={onRemove}
      >
        Delete the changes
      </SendButton>
    </Question>
  );
}

/** Why there are no lines at all. */
function stateWords(
  { computer, branch, ownersPrefix, runner }: Props,
  state: ChangeList["state"],
): ReactNode {
  const look = branch
    ? ` They are on the branch ${branch} on ${computer}.`
    : "";
  switch (state) {
    case "coming":
      return `The changes are on their way from ${computer}. This page shows them as soon as they are here.`;
    case "unsaved":
      return `The work isn't saved on a branch yet. It is still in its folder on ${computer}.`;
    case "lost":
      return `The work is on the branch ${branch} on ${computer}, but the list of changes couldn't be sent. The agent had secrets, and the program on ${computer} ended before it sent the list. It doesn't know the secrets any more, so it can't hide them here.`;
    case "off":
      if (ownersPrefix)
        return (
          <>
            The changed lines aren't shown, because “Show changes” wasn't on for
            this project.{look} To switch it on, run{" "}
            <code>{`${runner} rules ${ownersPrefix} --change`}</code> on{" "}
            {computer}. It counts at once, also for a run that works now.
          </>
        );
      return `The changed lines aren't shown, because the owner of ${computer} hasn't allowed it for this project.${look}`;
    default:
      return `The changed lines were deleted from this server.${look}`;
  }
}
