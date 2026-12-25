import {
  Fragment,
  type KeyboardEvent,
  type ReactNode,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import {
  type ChangedFile,
  type ChangedLine,
  type Changes,
  count,
  firstLines,
  lineDescription,
  missingWords,
  type NumberedLine,
  numbered,
  type PiecesResult,
  sideBySide,
  type View,
  withMarks,
  withoutReturns,
} from "./changes";
import { commentsIn, commentsOn, numberOn, type Place } from "./comments";
import { Button, Icon, Label, LinesChanged, Note } from "./design";
import { focusOn } from "./focus";
import { CommentForm, keyOf, OneComment, type Talk } from "./RunTalk";

const kindWords = {
  added: "New",
  changed: "",
  deleted: "Deleted",
  renamed: "Renamed",
} as const;

type Props = {
  file: ChangedFile;
  runId: string;
  api: Changes;
  view: View;
  branch: string; // where to look for what isn't shown
  open: boolean; // at first
  /** Without it, only the name and the numbers are here. */
  readable: boolean;
  talk?: Talk;
};

/** One file: its name, and its lines once it's opened. */
export function FileOfRun(props: Props) {
  const { file, branch, readable } = props;
  const [open, setOpen] = useState(props.open);
  const said = props.talk ? commentsIn(props.talk.comments, file).length : 0;
  const name = (sign?: ReactNode) => (
    <>
      <span className="changes-who">
        {sign}
        <span className="changes-path">
          {file.oldName !== undefined && file.oldName !== file.name && (
            <>
              <Marked text={file.oldName} /> <span aria-hidden="true">→</span>
              <span className="w-hidden-text">is now</span>{" "}
            </>
          )}
          <Marked text={file.name} />
        </span>
      </span>
      {kindWords[file.kind] && <Label>{kindWords[file.kind]}</Label>}
      {file.hidden > 0 && (
        <Label icon="private">Hidden in {count(file.hidden, "line")}</Label>
      )}
      {file.executable && <Label icon="about">Can run as a program now</Label>}
      {file.missing && file.missing !== "off" && (
        <Label icon="about">Not shown</Label>
      )}
      {said > 0 && <Label icon="reply">{count(said, "comment")}</Label>}
      {file.added + file.removed > 0 && (
        <LinesChanged added={file.added} removed={file.removed} />
      )}
    </>
  );
  if (file.missing || !readable)
    return (
      <div className="changes-file">
        <div className="changes-name changes-name-fixed">{name()}</div>
        {file.missing && file.missing !== "off" && (
          <p className="changes-why">{missingWords(file.missing, branch)}</p>
        )}
      </div>
    );
  return (
    <details
      className="changes-file"
      open={open}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className="changes-name">
        {name(
          <span className="changes-sign">
            <Icon name="opens" size={12} />
          </span>,
        )}
      </summary>
      {open && <Lines {...props} />}
    </details>
  );
}

const step = 1000; // lines that are drawn at once, because very many make a page slow

function Lines({ file, runId, api, view, talk }: Props) {
  const [result, setResult] = useState<PiecesResult>();
  const [round, setRound] = useState(0);
  const [most, setMost] = useState(step);
  const table = useRef<HTMLTableElement>(null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: a new round asks again
  useEffect(() => {
    let current = true;
    setResult(undefined);
    api.file(runId, file.number).then((next) => {
      if (current) setResult(next);
    });
    return () => {
      current = false;
    };
  }, [api, runId, file.number, round]);
  if (!result) return <p className="changes-why">Loading the lines…</p>;
  if (!result.ok)
    return (
      <div className="changes-why">
        <Note kind="problem">{result.message}</Note>
        <Button onClick={() => setRound((n) => n + 1)}>Try again</Button>
      </div>
    );
  if (result.pieces.every((piece) => piece.lines.length === 0))
    return (
      <p className="changes-why">
        {file.kind === "renamed"
          ? "Only the name changed."
          : "No line changed. The file is empty, or only its rights changed."}
      </p>
    );
  const { shown, left } = firstLines(
    numbered(withoutReturns(result.pieces)),
    most,
  );
  // One side of a new or deleted file would be empty.
  const beside =
    view === "beside" && file.kind !== "added" && file.kind !== "deleted";
  const pieces = shown.map((piece) => ({
    ...piece,
    pairs: beside ? sideBySide(piece.lines) : [],
  }));
  // Beside each other, each column has its own way in, and the first row can have only one side.
  const pairs = pieces.flatMap((piece) => piece.pairs);
  const firstOld = pairs.find((pair) => pair.old)?.old;
  const firstNow = pairs.find((pair) => pair.now)?.now;
  function showMore() {
    const before = table.current?.rows.length ?? 0;
    flushSync(() => setMost((n) => n + step));
    if (left > step) return; // the button is still there
    const added = [...(table.current?.rows ?? [])].slice(before);
    const lines = added.map((row) =>
      row.querySelector<HTMLElement>("button[data-place]"),
    );
    focusOn(lines.find((line) => line !== null) ?? added[0]);
  }
  return (
    <>
      <div className="changes-scroll">
        <table
          ref={table}
          onKeyDown={moveBetweenLines}
          className={beside ? "changes-lines changes-beside" : "changes-lines"}
        >
          <caption className="w-hidden-text">
            Changed lines of {file.name}
          </caption>
          <colgroup>
            <col className="changes-numbers" />
            <col />
            {beside && <col className="changes-numbers" />}
            {beside && <col />}
          </colgroup>
          <thead className="w-hidden-text">
            <tr>
              {beside ? (
                <>
                  <th scope="col">Old line</th>
                  <th scope="col">Before</th>
                  <th scope="col">New line</th>
                  <th scope="col">After</th>
                </>
              ) : (
                <>
                  <th scope="col">Line</th>
                  <th scope="col">Text</th>
                </>
              )}
            </tr>
          </thead>
          {pieces.map((piece, place) => (
            <tbody key={piece.key}>
              {piece.skipped > 0 && (
                <tr className="changes-skipped">
                  <td colSpan={beside ? 4 : 2}>
                    {count(piece.skipped, "unchanged line")} not shown
                  </td>
                </tr>
              )}
              {beside
                ? piece.pairs.map((pair) => (
                    <Fragment key={pair.key}>
                      <tr>
                        <Half
                          line={pair.old}
                          side="old"
                          first={pair.old === firstOld}
                          file={file}
                          talk={talk}
                        />
                        <Half
                          line={pair.now}
                          side="new"
                          first={pair.now === firstNow}
                          file={file}
                          talk={talk}
                        />
                      </tr>
                      <Said
                        lines={
                          pair.old === pair.now
                            ? [pair.old]
                            : [pair.old, pair.now]
                        }
                        file={file}
                        talk={talk}
                        columns={4}
                      />
                    </Fragment>
                  ))
                : piece.lines.map((line, at) => (
                    <Fragment key={line.key}>
                      <tr>
                        <Half
                          line={line}
                          side={line.kind === "removed" ? "old" : "new"}
                          first={place + at === 0}
                          file={file}
                          talk={talk}
                        />
                      </tr>
                      <Said
                        lines={[line]}
                        file={file}
                        talk={talk}
                        columns={2}
                      />
                    </Fragment>
                  ))}
            </tbody>
          ))}
        </table>
      </div>
      {left > 0 && (
        <div className="changes-why">
          <p>{count(left, "more line")} of this file not shown yet.</p>
          <Button onClick={showMore}>
            Show {Math.min(left, step).toLocaleString("en")} more
            <span className="w-hidden-text"> lines of {file.name}</span>
          </Button>
        </div>
      )}
    </>
  );
}

const signs = {
  same: { sign: " ", word: "" },
  added: { sign: "+", word: "Added: " },
  removed: { sign: "−", word: "Removed: " },
} as const;

/** The number and the text of a line. Without a line, the other side has more. */
function Half(props: {
  line?: NumberedLine;
  side: Place["side"];
  first: boolean; // in the table
  file: ChangedFile;
  talk?: Talk;
}) {
  const { line, side, file, talk } = props;
  const description = useId();
  if (!line)
    return (
      <>
        <td className="changes-number changes-none" />
        <td className="changes-none" />
      </>
    );
  const { sign, word } = signs[line.kind];
  const number = numberOn(side, line);
  return (
    <>
      <td className={`changes-number changes-${line.kind}`}>
        {talk?.open && number !== undefined ? (
          <button
            type="button"
            data-place={keyOf({ file: file.number, side, line: number })}
            aria-describedby={description}
            aria-label={`Comment on line ${number}${side === "old" ? " before the change" : ""}`}
            // One stop for the Tab key in each file. The arrows go to the other lines.
            tabIndex={props.first ? 0 : -1}
            onClick={() =>
              talk.write(keyOf({ file: file.number, side, line: number }), true)
            }
          >
            {number}
            <span hidden id={description}>
              {lineDescription(line.text)}
            </span>
          </button>
        ) : (
          number
        )}
      </td>
      <td className={`changes-text changes-${line.kind}`}>
        <span className="changes-plus" aria-hidden="true">
          {sign}
        </span>
        {word && <span className="w-hidden-text">{word}</span>}
        <code>
          <Marked text={line.text} />
        </code>
        <LineNotes line={line} />
      </td>
    </>
  );
}

/** Arrow up and down lead to the same column of the next line that has a number there. */
function moveBetweenLines(event: KeyboardEvent<HTMLTableElement>) {
  const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
  const from = event.target;
  if (!step || !(from instanceof HTMLButtonElement) || !from.dataset.place)
    return;
  const column = from.closest("td")?.cellIndex;
  const all = [
    ...event.currentTarget.querySelectorAll<HTMLButtonElement>(
      "button[data-place]",
    ),
  ].filter((one) => one.closest("td")?.cellIndex === column);
  event.preventDefault();
  all[all.indexOf(from) + step]?.focus();
}

/** What people say about these lines, and what this person is writing. */
function Said(props: {
  lines: (NumberedLine | undefined)[]; // one, or the two sides of a row
  file: ChangedFile;
  talk?: Talk;
  columns: number;
}) {
  const { file, talk } = props;
  if (!talk) return null;
  const lines = props.lines.filter((one) => one !== undefined);
  const both = lines.length === 2;
  // Beside each other, the old line stands left and the new one right.
  const comments = lines.flatMap((line, at) =>
    commentsOn(
      talk.comments,
      file,
      line,
      both ? [at === 0 ? "old" : "new"] : undefined,
    ),
  );
  const writing = (["old", "new"] as const).flatMap((side) =>
    lines.flatMap((line) => {
      const number = numberOn(side, line);
      if (number === undefined) return [];
      const place = { file: file.number, side, line: number };
      return talk.open && talk.writing.has(keyOf(place)) ? [place] : [];
    }),
  );
  if (comments.length + writing.length === 0) return null;
  return (
    <tr className="changes-talk">
      <td colSpan={props.columns}>
        <div className="changes-talk-in">
          {comments.length > 0 && (
            <ul className="talk-list">
              {comments.map((one) => (
                <OneComment key={one.id} comment={one} talk={talk} />
              ))}
            </ul>
          )}
          {writing.map((place) => (
            <LineForm key={keyOf(place)} place={place} talk={talk} />
          ))}
        </div>
      </td>
    </tr>
  );
}

function LineForm({ place, talk }: { place: Place; talk: Talk }) {
  const key = keyOf(place);
  const form = useRef<HTMLDivElement>(null);
  useEffect(() => form.current?.querySelector("textarea")?.focus(), []);
  function close() {
    // Reading goes on at the line.
    const table = form.current?.closest("table");
    table
      ?.querySelector<HTMLButtonElement>(`button[data-place="${key}"]`)
      ?.focus();
    talk.write(key, false);
  }
  return (
    <div ref={form}>
      <CommentForm
        label={`Comment on line ${place.line}${place.side === "old" ? " before the change" : ""}`}
        draft={key}
        place={place}
        talk={talk}
        onDone={close}
        onCancel={close}
      />
    </div>
  );
}

function LineNotes({ line }: { line: ChangedLine }) {
  return (
    <>
      {line.hidden && (
        <span className="changes-note">
          <Label icon="private">
            Something that looks like a key was hidden here
          </Label>
        </span>
      )}
      {line.noBreak && (
        <span className="changes-note">
          No line break at the end of the file
        </span>
      )}
    </>
  );
}

/** Plain text, in which characters that nobody would see are marked. */
function Marked({ text }: { text: string }) {
  return withMarks(text).map((part, at) =>
    part.mark ? (
      // biome-ignore lint/suspicious/noArrayIndexKey: the text of a line never changes
      <mark key={at} className="changes-unseen">
        {part.text}
      </mark>
    ) : (
      part.text
    ),
  );
}
