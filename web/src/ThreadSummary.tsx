import {
  type ReactNode,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { flushSync } from "react-dom";
import { useLocalDay } from "./useCalendar";
import "./ThreadSummary.css";
import type { AIPoint, AISummary, ChosenService } from "./ai";
import type { Fresh } from "./ChannelMessages";
import type { Channel } from "./channels";
import { Button, Buttons, Note, Question } from "./design";
import type { Thread } from "./messages";
import { sentWhen } from "./sentWhen";
import {
  type Asked,
  countOf,
  hasReplies,
  messagesWord,
  newMessages,
  partOf,
  type Summaries,
  type SummaryView,
} from "./summaries";
import { nameOf } from "./threadDrafts";

/** What a thread or a channel needs to offer a summary. */
export type SummaryHelp = {
  summaries: Summaries;
  service: ChosenService | undefined; // missing if summaries are off, also only in this private channel
  /** Asks again which service it is. */
  onStale: () => void;
};

type Place = {
  help: SummaryHelp;
  channel: Channel;
  thread: Thread | undefined;
  threadId: string;
  /** Shows a message of the thread. */
  onJump: (messageId: string) => void;
};

/** The button and the summary for the top of a thread. Nothing, if there is nothing to offer. */
export function useThreadSummary(place: Place): ReactNode {
  const { help, channel, thread, threadId } = place;
  const { summaries, service } = help;
  const view = useSyncExternalStore(summaries.subscribe, () =>
    summaries.of(threadId),
  );
  if (!thread) return undefined;
  const canSend = hasReplies(thread);
  const isThere = view.summary ?? view.waiting ?? service;
  // Why there is no summary stays, also if that took away what somebody could ask about.
  if (!view.problem && !(canSend && isThere)) return undefined;
  const count = countOf(thread);
  return (
    <SummaryBox
      help={help}
      view={view}
      id={threadId}
      what={
        canSend
          ? {
              id: threadId,
              channelId: channel.id,
              messages: [thread.first, ...thread.messages],
              count,
            }
          : undefined
      }
      words={{
        offer: "Summarize",
        question: (to) =>
          `Send this thread to ${to}? It gets the text of ${count}, and the names of their writers and of attached files. Your yes also counts for other threads in this workspace, until you reload the page.`,
        yes: "Send thread",
        old: "The thread has changed since, so this summary is out of date.",
        things: "replies",
      }}
      onJump={place.onJump}
    />
  );
}

type NewPlace = {
  help: SummaryHelp;
  channel: Channel;
  fresh: Fresh | undefined;
  /** Shows a message of the channel. */
  onJump: (messageId: string) => void;
};

/**
 * The same for what is new in a channel. A summary that is there stays, also when nothing is new any
 * more, because reading ends that.
 */
export function useNewSummary(place: NewPlace): ReactNode {
  const { help, channel, fresh } = place;
  const { id, name } = channel;
  const { summaries, service } = help;
  const view = useSyncExternalStore(summaries.subscribe, () =>
    summaries.of(id),
  );
  const now = fresh && newMessages(fresh);
  const isThere = view.summary ?? view.waiting ?? view.problem;
  if (!(isThere || (service && now?.isMuch))) return undefined;
  return (
    <SummaryBox
      help={help}
      view={view}
      id={id}
      what={
        fresh &&
        now && {
          id,
          channelId: id,
          after: fresh.from - 1,
          messages: now.messages,
          count: now.count,
        }
      }
      words={{
        offer: "Summarize new messages",
        question: (to) =>
          `Send what is new in #${name} to ${to}? It gets the text of ${now?.count}, and the names of their writers and of attached files. Replies that only their threads show aren't sent. Your yes also counts for new messages in other channels of this workspace, until you reload the page.`,
        yes: "Send messages",
        old: "The messages have changed since, or there are newer ones.",
        things: "new messages",
      }}
      onJump={place.onJump}
      quiet
    />
  );
}

type Props = {
  help: SummaryHelp;
  view: SummaryView;
  id: string;
  /** What to send. Missing if there is nothing new to send. */
  what: Asked | undefined;
  words: {
    offer: string;
    question: (service: string) => string;
    yes: string;
    old: string;
    things: string;
  };
  onJump: (messageId: string) => void;
  /** In a channel: a quiet button, and Escape only counts inside. */
  quiet?: boolean;
};

function SummaryBox({ help, view, id, what, words, onJump, quiet }: Props) {
  const { summaries, service, onStale } = help;
  const { summary, waiting, problem } = view;
  const button = useRef<HTMLButtonElement>(null);
  const lostFocus = useRef(false); // whether the question was there, and may have had it
  // The question belongs to one service. A click must never count as a yes to another one, whose
  // name appeared at the last moment. So the question closes then.
  const [wanted, setWanted] = useState<ChosenService>();
  const stillThere =
    wanted && what && service && nameOf(wanted) === nameOf(service) && !waiting;
  if (wanted && !stillThere) setWanted(undefined);
  const asking = wanted !== undefined && stillThere === true;
  useEffect(() => {
    if (
      !asking &&
      document.activeElement === document.body &&
      lostFocus.current
    )
      button.current?.focus();
    lostFocus.current = asking;
  }, [asking]);
  const open = summary !== undefined && !view.hidden;
  const canAsk = service !== undefined && what !== undefined;

  // The company may have changed, and this page not have heard of it.
  useEffect(() => {
    if (problem) onStale();
  }, [problem, onStale]);

  /** Does something that takes away the part with the focus. */
  function leave(change: () => void) {
    flushSync(change);
    button.current?.focus();
  }
  function start() {
    if (!service || !what || waiting) return;
    if (summaries.mayAsk(service)) summaries.ask(what, service);
    else setWanted(service);
  }

  // Escape first closes what is open here, and only then the thread. An edit below comes first.
  const canClose = open || asking || problem !== undefined;
  useEffect(() => {
    if (!canClose) return;
    const close = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (event.isComposing || event.keyCode === 229) return;
      const inside = button.current
        ?.closest(".thread-summary")
        ?.contains(document.activeElement);
      if (quiet && !inside) return;
      event.preventDefault();
      flushSync(() => {
        if (asking) setWanted(undefined);
        else if (problem) summaries.closeProblem(id);
        else summaries.hide(id, true);
      });
      if (inside) button.current?.focus();
    };
    document.addEventListener("keydown", close);
    return () => document.removeEventListener("keydown", close);
  }, [canClose, asking, problem, summaries, id, quiet]);

  return (
    <div className="thread-summary">
      <Buttons>
        <Button
          ref={button}
          kind={quiet && !waiting && !open ? "quiet" : undefined}
          aria-disabled={waiting !== undefined || asking}
          aria-expanded={summary && !waiting ? open : undefined}
          onClick={() => {
            if (waiting || asking) return;
            if (summary) summaries.hide(id, open);
            else if (problem && !canAsk) summaries.closeProblem(id);
            else start();
          }}
        >
          {waiting
            ? "Summarizing…"
            : summary
              ? open
                ? "Hide summary"
                : "Show summary"
              : problem
                ? canAsk
                  ? "Try again"
                  : "Hide problem"
                : `${words.offer} with ${service?.service}`}
        </Button>
      </Buttons>
      <p role="status" className={waiting ? undefined : "for-readers"}>
        {waiting
          ? `${waiting.service} is reading ${waiting.messages}. This can take up to 2 minutes.`
          : summary && !problem && "The summary is ready."}
      </p>
      {problem && (
        <Note kind="problem">
          {problem}
          {summary && " You still have the summary from before."}
        </Note>
      )}
      {asking && (
        <EscapeStaysHere>
          <Question
            text={words.question(wanted.service)}
            keep="Cancel"
            onKeep={() => leave(() => setWanted(undefined))}
          >
            <Button
              onClick={() =>
                leave(() => {
                  setWanted(undefined);
                  summaries.ask(what, wanted);
                })
              }
            >
              {words.yes}
            </Button>
          </Question>
        </EscapeStaysHere>
      )}
      {open && (
        <section aria-label="Summary" className="thread-summary-text">
          <p className="w-quiet w-small">
            Written by AI ({summary.service}, {summary.model}). It can be wrong.
            Only you can see it.
          </p>
          {view.outdated && !waiting && (
            <div className="thread-summary-old">
              <Note>{words.old}</Note>
              {service && what && !asking && (
                <Button onClick={start}>Summarize again</Button>
              )}
            </div>
          )}
          <Points
            title="What it's about"
            points={summary.about}
            onJump={onJump}
          />
          <Points title="Decided" points={summary.decided} onJump={onJump} />
          <Points title="Still open" points={summary.open} onJump={onJump} />
          <p className="w-quiet w-small">{sentWords(summary, words.things)}</p>
        </section>
      )}
    </div>
  );
}

/** The question answers Escape itself, but doesn't say so. Without this, the thread closes too. */
export function EscapeStaysHere({ children }: { children: ReactNode }) {
  return (
    // biome-ignore lint/a11y/noStaticElementInteractions: it only marks a key that a part inside has used
    <div
      onKeyDown={(event) => {
        if (event.key === "Escape") event.preventDefault();
      }}
    >
      {children}
    </div>
  );
}

function sentWords(summary: AISummary, things: string): string {
  const count = summary.messageIds.length;
  const sent = `${messagesWord(count)} ${count === 1 ? "was" : "were"} sent to ${summary.service}.`;
  return `${partOf(summary, things)} ${sent}`.trim();
}

type PointsProps = {
  title: string;
  points: AIPoint[];
  onJump: (messageId: string) => void;
};

/** The text comes from a stranger, so it is never a link and has no formatting. */
function Points({ title, points, onJump }: PointsProps) {
  useLocalDay();
  return (
    <div>
      <h3>{title}</h3>
      {points.length === 0 && <p className="w-quiet">The AI found nothing.</p>}
      <ul>
        {points.map((point, index) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: two points can say the same, and a line keeps nothing
          <li key={index}>
            <span dir="auto">{point.text}</span>
            <span className="thread-summary-sources">
              {point.sources.map((source) => (
                <Button
                  key={source.messageId}
                  kind="quiet"
                  onClick={() => onJump(source.messageId)}
                >
                  <span>
                    <span className="for-readers">Go to the message of </span>
                    <bdi>{source.author}</bdi>{" "}
                    <time dateTime={source.sentAt}>
                      {sentWhen(new Date(source.sentAt))}
                    </time>
                  </span>
                </Button>
              ))}
            </span>
          </li>
        ))}
      </ul>
    </div>
  );
}
