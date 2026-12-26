import {
  createContext,
  type FormEvent,
  type ReactNode,
  type RefObject,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { useLocation } from "react-router";
import { count, type PiecesResult, withMarks } from "./changes";
import {
  type CommentList,
  type CommentResult,
  type Comments,
  commentsIn,
  type Place,
  placeWords,
  type RunComment,
  reviewLine,
} from "./comments";
import {
  Button,
  Buttons,
  Disclosure,
  LongField,
  Note,
  PersonSign,
  Question,
  SendButton,
} from "./design";
import { excess } from "./excess";
import { focusOn } from "./focus";
import { keepRunTexts, type RunTextKind, type RunTexts } from "./keptRunTexts";
import type { Live } from "./live";
import { newId } from "./messages";
import { ReviewLines } from "./reviewLines";
import { commentsAnchor } from "./runWords";
import { sentWhen } from "./sentWhen";
import { showHidden } from "./showHidden";
import { useTicketNews } from "./TicketPages";
import type { Run } from "./tickets";
import { useAlone } from "./useAlone";
import { useAnswer } from "./useAnswer";
import { useLocalDay } from "./useCalendar";
import { useOpen } from "./useOpen";
import "./comments.css";

const isProblem = (result: CommentList) => !result.ok;

/** The comments on one run, and what this person is writing about it. */
export type Talk = {
  runId: string;
  api: Comments;
  accountId: string;
  /** Whether people can still say something about this result. */
  open: boolean;
  readOnly?: boolean;
  comments: RunComment[];
  loading?: boolean;
  problem: string;
  reload: () => void;
  /** The lines that someone is writing about here, see keyOf. */
  writing: ReadonlySet<string>;
  write: (key: string, on: boolean) => void;
  /** Texts that aren't sent yet. They stay when a file is closed or shown in another way. */
  drafts: RunTexts;
  /** The IDs of those that are on their way, or were when the page was loaded again. */
  sent: RunTexts;
  /** Changes to comments that aren't saved yet. */
  edits: RunTexts;
};

export const keyOf = ({ file, side, line }: Place) => `${file} ${side} ${line}`;

export const RunTextsContext = createContext<
  (runId: string, kind: RunTextKind) => RunTexts
>((runId, kind) =>
  keepRunTexts({ accountId: "", workspaceId: "" }, () => false).of(runId, kind),
);

export function useTalk(props: {
  runId: string;
  api: Comments;
  live: Live;
  home: string;
  accountId: string;
  open: boolean;
  readOnly?: boolean;
}): Talk {
  const { runId, api, live, home, accountId, open } = props;
  const [result, , reload] = useAnswer<CommentList>(
    useCallback(() => api.list(runId), [api, runId]),
    isProblem,
  );
  useTicketNews(live, home, reload);
  const textsFor = useContext(RunTextsContext);
  const [drafts] = useState(() => textsFor(runId, "comments"));
  const [sent] = useState(() => textsFor(runId, "sent"));
  const [edits] = useState(() => textsFor(runId, "edits"));
  const [writing, setWriting] = useState<ReadonlySet<string>>(
    () =>
      new Set(
        drafts
          .all()
          .map(([key]) => key)
          .filter((key) => key !== "whole"),
      ),
  );
  const write = useCallback(
    (key: string, on: boolean) =>
      setWriting((old) => {
        const next = new Set(old);
        if (on) next.add(key);
        else next.delete(key);
        return next;
      }),
    [],
  );
  return {
    runId,
    api,
    accountId,
    open,
    readOnly: props.readOnly,
    loading: !result,
    comments: result?.ok ? result.comments : [],
    problem: result && !result.ok ? result.message : "",
    reload,
    writing,
    write,
    drafts,
    sent,
    edits,
  };
}

/** The server has this text, although its answer didn't reach the page. */
const hasArrived = ({ sent, comments }: Talk, draft: string) => {
  const id = sent.get(draft);
  return id !== undefined && comments.some((one) => one.id === id);
};

/** All comments on a run, also those on lines, and a field for one on the whole result. */
export function RunTalk({ talk, agent }: { talk: Talk; agent: string }) {
  const alone = useAlone();
  const { comments, open, problem } = talk;
  const [round, setRound] = useState(0); // an empty field after each comment
  const field = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  // Someone else can decide while this person still writes. Their words must not vanish with the field.
  const left = open
    ? []
    : talk.drafts
        .all()
        .filter(([key, text]) => text.trim() && !hasArrived(talk, key));
  useEffect(() => {
    if (open) return; // the form does it
    for (const [key] of talk.drafts.all())
      if (hasArrived(talk, key)) {
        talk.drafts.delete(key);
        talk.sent.delete(key);
      }
  });
  const isThere =
    open || comments.length > 0 || problem !== "" || left.length > 0;
  useLinkedHere(heading, isThere, comments.length > 0);
  if (!isThere) return null;
  return (
    <section className="talk" aria-labelledby={commentsAnchor}>
      <h2 id={commentsAnchor} ref={heading}>
        Comments
      </h2>
      {problem && <Note kind="problem">{problem}</Note>}
      {comments.length > 0 && (
        <ul className="talk-list">
          {comments.map((one) => (
            <OneComment key={one.id} comment={one} talk={talk} withPlace />
          ))}
        </ul>
      )}
      {open && (
        <div ref={field}>
          <CommentForm
            key={round}
            label="Comment on the whole result"
            hint={
              alone
                ? `${agent} gets it only when you send the result back.`
                : `Everyone who can see this ticket can read it. ${agent} gets it only when someone sends the result back.`
            }
            draft="whole"
            talk={talk}
            onDone={() => {
              flushSync(() => setRound((n) => n + 1));
              field.current?.querySelector("textarea")?.focus();
            }}
          />
        </div>
      )}
      {left.map(([key, text]) => (
        <div key={key} className="talk-form">
          <LongField
            label="Your comment that wasn't added"
            hint={
              talk.readOnly
                ? "The project's channel is archived. You can still copy your text."
                : "Someone has decided about this result or let the agent go on meanwhile, so nobody can comment on it any more. Copy your text if you still need it, for example into the ticket's thread."
            }
            rows={3}
            value={text}
            readOnly
          />
          <Buttons>
            <Button
              onClick={() => {
                talk.drafts.delete(key);
                talk.sent.delete(key);
                flushSync(() => setRound((n) => n + 1));
                focusOn(heading.current);
              }}
            >
              Discard my text
            </Button>
          </Buttons>
        </div>
      ))}
    </section>
  );
}

/** Goes to the heading when the address names it. The browser can't, because the heading comes later. */
function useLinkedHere(
  heading: RefObject<HTMLElement | null>,
  isThere: boolean,
  loaded: boolean,
) {
  const { hash, key: visit } = useLocation();
  const arrived = useRef<string>(undefined);
  // biome-ignore lint/correctness/useExhaustiveDependencies: again when the comments are loaded
  useEffect(() => {
    if (!isThere || hash !== `#${commentsAnchor}`) return;
    // Without the comments, the page can be too short. But whoever is elsewhere by then stays there.
    if (arrived.current === visit && document.activeElement !== heading.current)
      return;
    arrived.current = visit;
    focusOn(heading.current);
    heading.current?.scrollIntoView();
  }, [heading, hash, visit, isThere, loaded]);
}

/** Writes about one line, or the whole result without a place. */
export function CommentForm(props: {
  label: string;
  hint?: string;
  draft: string; // under which name the text is kept
  place?: Place;
  talk: Talk;
  onDone: () => void;
  onCancel?: () => void;
}) {
  const { talk, draft, place, onDone } = props;
  // The first answer may get lost. The same text then goes with the same ID, so it's there only once.
  const [before] = useState(() => talk.sent.get(draft)); // from before a reload
  const last = useRef({
    id: before ?? "",
    text: before ? (talk.drafts.get(draft) ?? "") : "",
  });
  const [round, setRound] = useState(0);
  function forget() {
    talk.drafts.delete(draft);
    talk.sent.delete(draft);
  }
  const arrived =
    before !== undefined &&
    talk.sent.get(draft) === before &&
    hasArrived(talk, draft);
  // biome-ignore lint/correctness/useExhaustiveDependencies: only once, when it's in the list
  useEffect(() => {
    if (!arrived) return;
    forget();
    setRound(1); // an empty field
    talk.write(draft, false);
  }, [arrived]);
  return (
    <TextForm
      key={round}
      label={props.label}
      hint={props.hint}
      first={talk.drafts.get(draft) ?? ""}
      onType={(text) => {
        talk.sent.delete(draft); // another text is another comment
        if (text) talk.drafts.set(draft, text);
        else talk.drafts.delete(draft);
      }}
      send={async (text) => {
        if (last.current.text !== text) last.current = { id: newId(), text };
        talk.sent.set(draft, last.current.id);
        const result = await talk.api.add(
          talk.runId,
          last.current.id,
          text,
          place,
        );
        // The writer may have left the page or started another comment.
        if (result.ok && talk.drafts.get(draft) === text) forget();
        return result;
      }}
      onDone={() => {
        talk.reload();
        onDone();
      }}
      onCancel={
        props.onCancel &&
        (() => {
          forget();
          props.onCancel?.();
        })
      }
    >
      Add comment
    </TextForm>
  );
}

function TextForm(props: {
  label: string;
  hint?: string;
  first: string;
  onType?: (text: string) => void;
  send: (text: string) => Promise<CommentResult>;
  onDone: () => void;
  onCancel?: () => void;
  children: ReactNode;
}) {
  const [text, setText] = useState(props.first);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const open = useOpen();
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    if (!text.trim()) {
      setProblem("Write a comment.");
      return;
    }
    const tooLong = excess(text, "A comment", 10_000);
    if (tooLong) {
      setProblem(tooLong);
      return;
    }
    setProblem("");
    setBusy(true);
    const result = await props.send(text);
    if (!open.current) return;
    setBusy(false);
    if (result.ok) props.onDone();
    else setProblem(result.message);
  }
  return (
    <form className="talk-form" onSubmit={submit}>
      <LongField
        label={props.label}
        hint={props.hint}
        rows={3}
        value={text}
        readOnly={busy}
        onChange={(event) => {
          setText(event.target.value);
          props.onType?.(event.target.value);
        }}
        problem={problem}
      />
      <Buttons>
        <Button type="submit" aria-disabled={busy}>
          {props.children}
        </Button>
        {props.onCancel && <Button onClick={props.onCancel}>Cancel</Button>}
      </Buttons>
    </form>
  );
}

/** One comment. Its writer can edit it until the agent gets it, and delete it at any time. */
export function OneComment(props: {
  comment: RunComment;
  talk: Talk;
  withPlace?: boolean;
}) {
  const { comment, talk, withPlace } = props;
  const { id, author, text, sentWith } = comment;
  // A comment on a line stands there twice. Only the one that was being changed opens again.
  const edit = `${withPlace ? "below" : "beside"} ${id}`;
  const kept = talk.edits.get(edit);
  const unsaved = kept === text ? undefined : kept; // perhaps it was saved just before a reload
  const isSaved = kept === text;
  // biome-ignore lint/correctness/useExhaustiveDependencies: only once, when it's saved
  useEffect(() => {
    if (isSaved) talk.edits.delete(edit);
  }, [isSaved]);
  const [doing, setDoing] = useState<"edit" | "delete" | undefined>(
    unsaved === undefined ? undefined : "edit",
  );
  const top = useRef<HTMLLIElement>(null);
  const mine = !talk.readOnly && author.id === talk.accountId;
  function close() {
    flushSync(() => setDoing(undefined));
    top.current?.focus(); // the button that was pressed is gone meanwhile
  }
  /** Reading goes on at the line, or at the heading of all comments. */
  function deleted() {
    const own = top.current;
    if (own?.contains(document.activeElement)) {
      const line = own.closest("tr")?.previousElementSibling;
      focusOn(
        line?.querySelector<HTMLElement>(
          `button[data-place$=" ${comment.side} ${comment.line}"]`,
        ) ??
          line?.querySelector<HTMLElement>("button[data-place], td") ??
          own.closest(".talk")?.querySelector("h2"),
      );
    }
    talk.edits.delete(edit);
    talk.reload();
  }
  function done() {
    close();
    talk.reload();
  }
  return (
    <li className="talk-one" ref={top} tabIndex={-1}>
      <Head
        comment={comment}
        more={sentWith !== undefined && `, sent back with run ${sentWith}`}
      />
      {withPlace && <About comment={comment} />}
      {!talk.readOnly && doing === "edit" ? (
        <TextForm
          label="Your comment"
          first={unsaved ?? text}
          onType={(next) => {
            if (next === text) talk.edits.delete(edit);
            else talk.edits.set(edit, next);
          }}
          send={async (next) => {
            const result = await talk.api.change(talk.runId, id, next);
            // The writer may have left the page.
            if (result.ok && talk.edits.get(edit) === next)
              talk.edits.delete(edit);
            return result;
          }}
          onDone={done}
          onCancel={() => {
            talk.edits.delete(edit);
            close();
          }}
        >
          Save comment
        </TextForm>
      ) : (
        <p className="talk-text">{showHidden(text)}</p>
      )}
      {!talk.readOnly && doing === "delete" && (
        <Question
          text={
            sentWith === undefined
              ? "Remove this comment for everyone? You can't undo this."
              : "Remove this comment for everyone? You can't undo this. An agent that has read it still knows it."
          }
          keep="Keep comment"
          onKeep={close}
        >
          <SendButton
            kind="danger"
            send={() => talk.api.remove(talk.runId, id)}
            onDone={deleted}
          >
            Remove comment
          </SendButton>
        </Question>
      )}
      {mine && !doing && (
        <Buttons>
          {sentWith === undefined && (
            <Button kind="quiet" onClick={() => setDoing("edit")}>
              Edit<span className="w-hidden-text"> your comment</span>
            </Button>
          )}
          <Button kind="quiet" onClick={() => setDoing("delete")}>
            Remove<span className="w-hidden-text"> your comment</span>
          </Button>
        </Buttons>
      )}
    </li>
  );
}

function Head(props: { comment: RunComment; more?: ReactNode }) {
  useLocalDay();
  const { author, createdAt, changed } = props.comment;
  return (
    <div className="talk-head">
      <PersonSign name={author.name} small />
      <span className="talk-author">{author.name}</span>
      <span className="talk-quiet">
        <time dateTime={createdAt}>{sentWhen(new Date(createdAt))}</time>
        {changed && " (edited)"}
        {props.more}
      </span>
    </div>
  );
}

/** The line that a comment is about. Nothing if it's about the whole result. */
function About({
  comment,
  previous = false,
  checked,
}: {
  comment: RunComment;
  previous?: boolean;
  checked?: Map<number, PiecesResult>;
}) {
  const navigation = useContext(ReviewLines);
  const place = placeWords(comment);
  if (!place) return null;
  const file = navigation?.files.find(
    (one) => commentsIn([comment], one).length,
  );
  const result = file && checked?.get(file.number);
  const available =
    !previous ||
    (result?.ok && reviewLine(result.pieces, comment, true) !== undefined);
  return (
    <div className="talk-place">
      <Plain text={place} />
      {navigation &&
        (file && !file.missing && available ? (
          <a
            href={`#file-${file.number}`}
            onClick={(event) => {
              event.preventDefault();
              navigation.go({
                file: file.number,
                comment,
                previous,
                origin: event.currentTarget,
              });
            }}
          >
            Go to line
          </a>
        ) : (
          <span>
            {file && !file.missing && previous && !result
              ? "Checking this line…"
              : result && !result.ok
                ? result.message
                : "This line is no longer shown here or can't be matched."}
          </span>
        ))}
      {comment.quote && (
        <code>
          <Plain text={comment.quote.trim()} />
        </code>
      )}
    </div>
  );
}

/** What people asked for before this run, so that readers can check it. "from" is the run they had read. */
export function SentBack(props: {
  from: Run;
  run: Run;
  api: Comments;
  live: Live;
  home: string;
}) {
  const { from, run, api, live, home } = props;
  const navigation = useContext(ReviewLines);
  const [expanded, setExpanded] = useState(false);
  const [checked, setChecked] = useState(new Map<number, PiecesResult>());
  const [result, , reload] = useAnswer<CommentList>(
    useCallback(() => api.list(from.id), [api, from.id]),
    isProblem,
  );
  useTicketNews(live, home, reload);
  // A previous file number may now belong to a different file.
  const got = result?.ok
    ? result.comments.filter((one) => one.sentWith === run.number)
    : [];
  const files = navigation?.files.filter(
    (file) => !file.missing && commentsIn(got, file).length,
  );
  const numbers = files?.map((file) => file.number).join(",");
  const load = navigation?.load;
  useEffect(() => {
    if (!expanded || !load || !numbers) return;
    let active = true;
    for (const number of numbers.split(",").map(Number)) {
      load(number).then((answer) => {
        if (active) setChecked((old) => new Map(old).set(number, answer));
      });
    }
    return () => {
      active = false;
    };
  }, [expanded, load, numbers]);
  if (!result) return null;
  if (!result.ok)
    return (
      <Note kind="problem">
        The comments that {run.agent.name} got can't be shown. {result.message}
      </Note>
    );
  if (got.length === 0) return null;
  return (
    <Disclosure
      name={`Sent back with ${count(got.length, "comment")}`}
      onToggle={(event) => setExpanded(event.currentTarget.open)}
    >
      <ul className="talk-list">
        {got.map((one) => (
          <li className="talk-one" key={one.id}>
            <Head comment={one} />
            <About comment={one} previous checked={checked} />
            <p className="talk-text">{showHidden(one.text)}</p>
          </li>
        ))}
      </ul>
    </Disclosure>
  );
}

/** Names and lines come from an agent, so characters that nobody would see are marked. */
function Plain({ text }: { text: string }) {
  return withMarks(text)
    .map((part) => part.text)
    .join("");
}
