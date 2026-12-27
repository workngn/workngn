import {
  Fragment,
  type KeyboardEvent,
  memo,
  type ReactNode,
  useEffect,
  useEffectEvent,
  useId,
  useLayoutEffect,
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
import {
  commentsIn,
  commentsOn,
  numberOn,
  type Place,
  reviewLine,
} from "./comments";
import { Button, Icon, Label, LinesChanged, Note } from "./design";
import { focusOn } from "./focus";
import { CommentForm, keyOf, OneComment, type Talk } from "./RunTalk";
import type { Destination } from "./reviewLines";
import { useNarrow } from "./useNarrow";

const kindWords = {
  added: "New",
  changed: "",
  deleted: "Deleted",
  renamed: "Renamed",
} as const;

type Props = {
  file: ChangedFile;
  target?: Destination;
  runId: string;
  api: Changes;
  view: View;
  branch: string; // where to look for what isn't shown
  open: boolean;
  read: boolean;
  toggle: () => void;
  mark: () => void;
  /** Without it, only the name and the numbers are here. */
  readable: boolean;
  talk?: Talk;
};

export function FileName({
  file,
  talk,
  read,
  sign,
  listed,
  id,
}: Pick<Props, "file" | "talk" | "read"> & {
  sign?: ReactNode;
  listed?: boolean;
  id?: string; // of the name alone
}) {
  const said = talk ? commentsIn(talk.comments, file).length : 0;
  return (
    <>
      <span className="changes-who">
        {sign}
        <span className="changes-path" id={id}>
          {file.oldName !== undefined && file.oldName !== file.name && (
            <>
              <Marked text={file.oldName} /> <span aria-hidden="true">→</span>
              <span className="w-hidden-text">is now</span>{" "}
            </>
          )}
          <Marked
            text={
              listed
                ? file.name.slice(file.name.lastIndexOf("/") + 1)
                : file.name
            }
          />
        </span>
      </span>
      {kindWords[file.kind] && <Label>{kindWords[file.kind]}</Label>}
      {file.prepared && <Label>Preparation</Label>}
      {file.hidden > 0 && (
        <Label icon="private">Hidden in {count(file.hidden, "line")}</Label>
      )}
      {file.executable && <Label icon="about">Can run as a program now</Label>}
      {file.missing && (listed || file.missing !== "off") && (
        <Label icon="about">Not shown</Label>
      )}
      {read && <Label>Read</Label>}
      {listed &&
        talk &&
        [...talk.writing].some((key) => key.startsWith(`${file.number} `)) && (
          <Label>Unsent comment</Label>
        )}
      {said > 0 && <Label icon="reply">{count(said, "comment")}</Label>}
      {(listed || file.added + file.removed > 0) && (
        <LinesChanged added={file.added} removed={file.removed} />
      )}
    </>
  );
}

/** Keep the name and mark mounted even when the lines go away. */
export function FileOfRun(props: Props) {
  const { file, branch, readable, open, read, toggle, mark } = props;
  const canOpen = readable && !file.missing;
  const name = useId();
  return (
    <div
      className="changes-file"
      id={`file-${file.number}`}
      data-file={file.number}
    >
      <div className="changes-name">
        {canOpen ? (
          <button
            type="button"
            className="changes-toggle"
            aria-expanded={open}
            onClick={toggle}
          >
            <FileName
              {...props}
              id={name}
              sign={
                <span className="changes-sign">
                  <Icon name="opens" size={12} />
                </span>
              }
            />
          </button>
        ) : (
          <div className="changes-name-fixed">
            <FileName {...props} id={name} />
          </div>
        )}
        <Button kind="quiet" aria-describedby={name} onClick={mark}>
          {read ? "Mark as unread" : "Mark as read"}
        </Button>
      </div>
      {file.missing && file.missing !== "off" && (
        <p className="changes-why">{missingWords(file.missing, branch)}</p>
      )}
      {canOpen && open && (
        <NearLines
          file={file}
          target={props.target}
          runId={props.runId}
          api={props.api}
          view={props.view}
          talk={props.talk}
        />
      )}
    </div>
  );
}

type LineProps = Pick<
  Props,
  "file" | "runId" | "api" | "view" | "talk" | "target"
>;
const step = 1000; // lines drawn at once

/** Leave room for unloaded files so opening all doesn't request all their lines. */
const NearLines = memo(function NearLines(props: LineProps) {
  const { file, runId, api } = props;
  const box = useRef<HTMLDivElement>(null);
  const [result, setResult] = useState<PiecesResult>();
  // After a question, the runner replaces the files of the same run. A file can
  // disappear between the list and its lines. Try again if a newer list has it.
  const requested = useRef(file);
  const rememberFile = useEffectEvent(() => {
    requested.current = file;
  });
  useEffect(() => {
    if (result && !result.ok && result.missing && requested.current !== file)
      setResult(undefined);
  }, [file, result]);
  useEffect(() => {
    const node = box.current;
    if (!node || result) return;
    let current = true;
    const watch = new IntersectionObserver(
      (entries) => {
        if (!current || !entries.some((entry) => entry.isIntersecting)) return;
        watch.disconnect();
        rememberFile();
        api.file(runId, file.number).then((next) => {
          if (!current) return;
          // Keep the next file in place even in browsers without scroll anchoring. A place
          // from before a reload counts from the top of its file instead.
          const bottom = node.getBoundingClientRect().bottom;
          const row = node.closest<HTMLElement>(".changes-file");
          const resumed = row?.style.getPropertyValue("--saved-offset");
          const edge =
            node
              .closest(".changes")
              ?.querySelector(".changes-progress")
              ?.getBoundingClientRect().bottom ?? 0;
          const cut = (row?.getBoundingClientRect().top ?? edge) < edge;
          if (
            bottom <= edge ||
            (cut && bottom <= window.innerHeight && !resumed)
          ) {
            flushSync(() => setResult(next));
            window.scrollBy(0, node.getBoundingClientRect().bottom - bottom);
          } else setResult(next);
        });
      },
      { rootMargin: "400px" },
    );
    watch.observe(node);
    return () => {
      current = false;
      watch.disconnect();
    };
  }, [api, runId, file.number, result]);
  const lines = Math.min(step, file.added + file.removed);
  return (
    <div ref={box}>
      {!result ? (
        <p
          className="changes-why changes-loading"
          style={{
            minHeight: `max(var(--saved-offset, 0px), ${lines * 1.25}rem)`,
          }}
        >
          Loading the lines…
        </p>
      ) : result.ok ? (
        <Lines {...props} result={result} />
      ) : (
        <div className="changes-why">
          <Note kind="problem">{result.message}</Note>
          <Button onClick={() => setResult(undefined)}>Try again</Button>
        </div>
      )}
    </div>
  );
});

function Lines({
  file,
  view,
  talk,
  result,
  target,
}: LineProps & { result: Extract<PiecesResult, { ok: true }> }) {
  const narrow = useNarrow();
  const [most, setMost] = useState(step);
  const table = useRef<HTMLTableElement>(null);
  const position =
    target && reviewLine(result.pieces, target.comment, target.previous);
  useLayoutEffect(() => {
    if (!target || !position) return;
    setMost((n) => Math.max(n, position));
    const { side, line } = target.comment;
    const cell = table.current?.querySelector<HTMLElement>(
      `[data-${side}="${line}"]`,
    );
    focusOn(cell);
    cell?.scrollIntoView({ block: "center" });
  }, [target, position]);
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
    Math.max(most, position ?? 0),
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
      <section
        className="changes-scroll"
        aria-label={narrow ? file.name : undefined}
        tabIndex={narrow ? 0 : undefined}
      >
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
                          inline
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
      </section>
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
  same: { sign: " ", word: "Unchanged: " },
  added: { sign: "+", word: "Added: " },
  removed: { sign: "−", word: "Removed: " },
} as const;

/** The number and the text of a line. Without a line, the other side has more. */
function Half(props: {
  line?: NumberedLine;
  side: Place["side"];
  inline?: boolean;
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
      <td
        className={`changes-number changes-${line.kind}`}
        data-old={
          side === "old" || props.inline ? numberOn("old", line) : undefined
        }
        data-new={side === "new" ? number : undefined}
      >
        {talk?.open && number !== undefined ? (
          <button
            type="button"
            data-place={keyOf({ file: file.number, side, line: number })}
            aria-describedby={description}
            aria-label={`Comment on line ${number}${side === "old" ? " before the change" : ""}`}
            // One stop for the Tab key in each file. The arrows go to the other lines.
            tabIndex={props.first ? 0 : -1}
            onClick={(event) => {
              const key = keyOf({ file: file.number, side, line: number });
              flushSync(() => talk.write(key, true));
              event.currentTarget
                .closest("table")
                ?.querySelector<HTMLTextAreaElement>(
                  `[data-form="${key}"] textarea`,
                )
                ?.focus();
            }}
          >
            {number}
            <span hidden id={description}>
              {word}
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
        <span className="w-hidden-text">{word}</span>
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
  function close() {
    // Reading goes on at the line.
    const at = `button[data-place="${key}"]`;
    // After a change of the view, the line above can have another number to press.
    const above = form.current?.closest("tr")?.previousElementSibling;
    const line =
      form.current?.closest("table")?.querySelector<HTMLElement>(at) ??
      above?.querySelector<HTMLElement>("button[data-place]");
    line?.focus();
    talk.write(key, false);
  }
  return (
    <div ref={form} data-form={key}>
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
export function Marked({ text }: { text: string }) {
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
