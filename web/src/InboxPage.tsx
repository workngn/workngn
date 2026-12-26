import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import type { Channel } from "./channels";
import {
  AgentSign,
  Button,
  EmptyState,
  Icon,
  NeedsYouCount,
  PersonSign,
  InboxRow as Row,
  InboxList as Rows,
  Scene,
  SendButton,
} from "./design";
import type { Conversation } from "./direct";
import { FormattedText } from "./FormattedText";
import { focusOn } from "./focus";
import {
  addEarlier,
  createInbox,
  fileNames,
  firstOf,
  type Inbox,
  type InboxRow,
  type InboxView,
  inboxPreview,
  keepRows,
  listDownTo,
  markAllDone,
  markDone,
  mergeInbox,
  messageStart,
  newItems,
  placeOf,
  recheckRow,
  refreshCompletions,
  showNew,
  updateMessage,
} from "./inbox";
import { inboxEntries, inboxRuns } from "./inboxOrder";
import { howMany, whatHappened, whereIs } from "./inboxWords";
import type { Live } from "./live";
import { speakerOf } from "./messages";
import { CantShow, Loading } from "./NotLoaded";
import { RunFacts } from "./RunFacts";
import { placeOfRun } from "./runWords";
import { SideLink } from "./SideLink";
import { sentWhen } from "./sentWhen";
import { showHidden } from "./showHidden";
import type { MyRun, MyRunList, Tickets } from "./tickets";
import { titleOf } from "./ticketWords";
import { useAnswer } from "./useAnswer";
import { useLocalDay } from "./useCalendar";
import { useListPlace, useReturnToRow, useSavedList } from "./useListPlace";
import { useRowFocus } from "./useRowFocus";
import { useNothingWaits, WorkspaceTitle } from "./WorkspaceTitle";
import "./inbox.css";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  workspaceId: string;
  accountId: string;
  channels: Channel[];
  conversations: Conversation[];
  /** Changes whenever the list of open items does. */
  mark: string | undefined;
  live: Live;
  onSessionEnded: () => void;
};

const isProblem = (view: InboxView) => !view.ok;

type Who = Pick<Props, "workspaceId" | "accountId" | "onSessionEnded">;
export const useInbox = ({ workspaceId, accountId, onSessionEnded }: Who) =>
  useMemo(
    () =>
      createInbox(
        window.location.origin,
        workspaceId,
        accountId,
        onSessionEnded,
      ),
    [workspaceId, accountId, onSessionEnded],
  );

// The open list already reloads on changes. Rows kept for Undo and the Done
// page need their own check because the open list can't say whether they still exist.
function useCompletionUpdates(
  live: Live,
  api: Inbox,
  view: InboxView | undefined,
  change: ReturnType<typeof useAnswer<InboxView>>[1],
  done: boolean,
  source: "tickets" | "messages" = "tickets",
) {
  let last: string | undefined;
  if (view?.ok) {
    for (const row of view.rows) {
      if (row.done !== done || !recheckRow(row, source)) continue;
      const oldest = row.group?.oldest ?? row.id;
      if (!last || oldest < last) last = oldest;
    }
  }
  useEffect(() => {
    if (!last) return;
    let round = 0;
    const unsubscribe = live.subscribe((news) => {
      const kinds =
        source === "messages"
          ? ["reload", "deleted", "channels"]
          : ["reload", "tickets", "channels", "agents", "members"];
      if (!kinds.includes(news.kind)) return;
      const current = ++round;
      void listDownTo((before) => api.list(before, done), last).then((next) => {
        if (current === round && next.ok)
          change((old) => old && refreshCompletions(old, next, done, source));
      });
    });
    return () => {
      round++;
      unsubscribe();
    };
  }, [api, live, last, change, done, source]);
}

const noRuns = (answer: MyRunList) => !answer.ok;

/** What waits for the person: mentions, replies, direct messages and tickets. */
export function InboxPage(props: Props & Pick<Tickets, "myRuns">) {
  const [mine, , refresh, failed] = useAnswer(props.myRuns, noRuns);
  const runs = mine?.ok && !failed ? mine.runs : [];
  const { mark, live } = props;
  const api = useInbox(props);
  const [place, keep] = useSavedList(props);
  const last = useRef<string>(undefined); // the lowest item on the page
  const list = useCallback(
    (): Promise<InboxView> =>
      listDownTo(api.list, last.current ?? place?.last, !last.current),
    [api, place],
  );
  const [view, change, reload] = useAnswer(list, isProblem, mergeInbox);
  useReturnToRow(place, view?.ok === true && !!mine);
  useEffect(() => {
    last.current = view?.ok ? view.rows.at(-1)?.id : undefined;
  }, [view]);
  useCompletionUpdates(live, api, view, change, true);
  useCompletionUpdates(live, api, view, change, true, "messages");
  const loaded = useRef(mark);
  useEffect(() => {
    if (loaded.current === mark) return;
    loaded.current = mark;
    if (mark !== undefined) reload();
  }, [mark, reload]);
  useEffect(
    () =>
      live.subscribe((news) => {
        // Keep the rows in place, but drop the old “Show … new” count.
        if (news.kind === "stale")
          change((old) => (old?.ok ? { ...old, latest: undefined } : old));
        // Ticket titles and departure counts can change.
        if (
          ["reload", "tickets", "channels", "agents", "members"].includes(
            news.kind,
          )
        ) {
          refresh();
          reload();
        } else if (news.kind === "computers") refresh();
        if (news.kind === "changed")
          change((old) => old && updateMessage(old, news.message));
      }),
    [live, reload, change, refresh],
  );

  return (
    <InboxList
      runs={runs}
      base={props.base}
      channels={props.channels}
      conversations={props.conversations}
      view={mine ? view : undefined}
      api={api}
      onChange={(make) => change((old) => old && make(old))}
      onUndone={reload}
      keep={keep}
    />
  );
}

const allDone = (api: Inbox, before?: string) => api.list(before, true);

/** What the person finished in the last 30 days. They can take it back here. */
export function DoneInboxPage(props: Omit<Props, "mark">) {
  const api = useInbox(props);
  const [place, keep] = useListPlace(props);
  const list = useCallback(
    (): Promise<InboxView> =>
      listDownTo((before) => allDone(api, before), place?.last, true),
    [api, place],
  );
  // What was taken back stays in its place, so a mistake is one press away.
  const [view, change] = useAnswer(list, isProblem, keepRows);
  useCompletionUpdates(props.live, api, view, change, true);
  useCompletionUpdates(props.live, api, view, change, false);
  useCompletionUpdates(props.live, api, view, change, true, "messages");
  useCompletionUpdates(props.live, api, view, change, false, "messages");
  useEffect(
    () =>
      props.live.subscribe((news) => {
        if (news.kind === "changed")
          change((old) => old && updateMessage(old, news.message));
      }),
    [props.live, change],
  );
  return (
    <div
      className="inbox"
      onClickCapture={keep({
        last: view?.ok ? view.rows.at(-1)?.id : undefined,
      })}
    >
      <WorkspaceTitle>Done</WorkspaceTitle>
      <header>
        <h1>Done</h1>
        <Link to={`${props.base}/inbox`}>Back to the inbox</Link>
      </header>
      {!view ? (
        <Loading />
      ) : !view.ok ? (
        <CantShow
          title="Your done items can't be shown"
          message={view.message}
        />
      ) : view.rows.length === 0 ? (
        <EmptyState level={2} align="left" title="Nothing is done yet">
          What you mark as done stays here for 30 days, so you can take it back.
        </EmptyState>
      ) : (
        <>
          <p className="quiet">
            Items stay here for 30 days. Take one back to see it in your inbox
            again.
          </p>
          <Items
            name="Done"
            base={props.base}
            channels={props.channels}
            conversations={props.conversations}
            view={view}
            api={api}
            load={(before) => allDone(api, before)}
            onChange={(make) => change((old) => old && make(old))}
          />
        </>
      )}
    </div>
  );
}

/** Leads to the inbox, with the number of open items. */
export function InboxLink(props: { base: string; open: number | undefined }) {
  return (
    <SideLink
      to={`${props.base}/inbox`}
      count={<NeedsYouCount count={props.open ?? 0} />}
    >
      Inbox
    </SideLink>
  );
}

export type ListProps = {
  runs?: MyRun[];
  base: string;
  channels: Channel[];
  conversations: Conversation[];
  view: Extract<InboxView, { ok: true }>;
  api: Inbox;
  onChange: (make: (old: InboxView) => InboxView) => void;
};

/** Draws the items, with what the person can do about them. */
export function InboxList(
  props: Omit<ListProps, "view"> & {
    view: InboxView | undefined;
    onUndone: () => void;
    keep?: ReturnType<typeof useSavedList>[1];
  },
) {
  useLocalDay();
  const nothingWaits = useNothingWaits();
  const { base, view, api, onChange, onUndone } = props;
  const rows = view?.ok ? view.rows : [];
  const [cleared, setCleared] = useState<string>(); // the moment, until it's taken back
  // One that only waits for its turn needs nobody. My work shows it.
  const queued =
    props.runs?.filter((run) => run.waiting && run.waiting !== "turn") ?? [];
  const displayed = inboxRuns(rows, props.runs ?? []);
  const { heading, rowRef } = useRowFocus(displayed.map(({ row }) => row.id));
  const toHeading = () => focusOn(heading.current);
  const count = view ? newItems(view) : 0;
  const newest = rows[0];
  const clearing = newest && {
    send: () => api.clear(newest.id),
    onDone: ({ doneAt }: { doneAt: string }) => {
      onChange((old) => markAllDone(old, rows));
      setCleared(doneAt);
      toHeading();
    },
  };
  return (
    <div
      className="inbox"
      onClickCapture={props.keep?.({
        entries: inboxEntries(displayed.map(({ row }) => row)),
        last: rows.at(-1)?.id,
      })}
    >
      <WorkspaceTitle>Inbox</WorkspaceTitle>
      <header>
        <h1 ref={heading}>Inbox</h1>
        <div aria-live="polite">
          {count > 0 && (
            <Button
              onClick={() => {
                onChange(showNew);
                toHeading();
                window.scrollTo({ top: 0 });
              }}
            >
              <Icon name="new" size={12} />
              {`Show ${count} new`}
            </Button>
          )}
        </div>
        {clearing && rows.some((row) => !row.done) && (
          <SendButton {...clearing}>Mark all as done</SendButton>
        )}
        {/* It stays until the person leaves, so nobody has to be quick. */}
        <div className="inbox-cleared" role="status">
          {cleared && (
            <>
              <span>Everything is marked as done.</span>
              <SendButton
                send={() => api.unclear(cleared)}
                onDone={() => {
                  setCleared(undefined);
                  onUndone();
                  toHeading();
                }}
              >
                Undo
              </SendButton>
            </>
          )}
        </div>
      </header>
      {!view ? (
        <Loading />
      ) : !view.ok ? (
        <CantShow title="Your inbox can't be shown" message={view.message} />
      ) : (
        <>
          {queued.length > 0 && (
            <section className="w-inbox-text">
              <h2>Can't start yet</h2>
              {queued.map((run) => (
                <p key={run.ticket.id}>
                  <Link
                    to={`${base}/${placeOfRun({ projectId: run.ticket.projectId, ticketId: run.ticket.id, number: run.number })}`}
                  >
                    {titleOf(run.ticket)}
                  </Link>
                  <RunFacts run={run} />
                </p>
              ))}
            </section>
          )}
          {rows.length === 0 && !queued.length && (
            <EmptyState
              level={2}
              align="left"
              title={nothingWaits}
              picture={<Scene name="empty-shelf" size="small" />}
            >
              When someone mentions you, replies in a thread you follow, writes
              to you directly or gives you a ticket, you find it here.
            </EmptyState>
          )}
          <Items
            {...props}
            view={view}
            name="Your inbox"
            displayed={displayed}
            rowRef={rowRef}
            load={(before) => api.list(before)}
          />
          <p className="inbox-more">
            <Link to={`${base}/inbox/done`}>Done items</Link>
            <Link to={`${base}/notifications`}>Notification settings</Link>
          </p>
        </>
      )}
    </div>
  );
}

type ItemsProps = ListProps & {
  displayed?: ReturnType<typeof inboxRuns>;
  rowRef?: ReturnType<typeof useRowFocus>["rowRef"];
  name: string;
  /** Gets the items below the last one. */
  load: (before?: string) => ReturnType<Inbox["list"]>;
};

/** The rows, and the button for the ones below. */
function Items(props: ItemsProps) {
  useLocalDay();
  const { base, view, api, onChange } = props;
  const [said, setSaid] = useState<{ id: string; text: string }>();
  return (
    <>
      <Rows name={props.name}>
        {(
          props.displayed ?? view.rows.map((row) => ({ row, run: undefined }))
        ).map(({ row, run }) => (
          <Item
            key={row.id}
            ref={props.rowRef?.(row.id)}
            row={row}
            run={run}
            base={base}
            where={whereIs(row, props.channels, props.conversations)}
            send={() => api.setDone(row.id, !row.done)}
            onDone={() => {
              onChange((old) => markDone(old, row, !row.done));
              setSaid({
                id: row.id,
                text: row.done ? "Taken back." : "Marked as done.",
              });
            }}
          />
        ))}
      </Rows>
      <p className="w-hidden-text" role="status">
        {/* A new child announces the same words for the next item. */}
        {said && <span key={said.id}>{said.text}</span>}
      </p>
      {view.earlier && <Earlier {...props} />}
    </>
  );
}

type ItemProps = {
  run?: MyRun;
  ref?: React.Ref<HTMLLIElement>;
  row: InboxRow;
  base: string;
  where: string | undefined;
  send: () => ReturnType<Inbox["setDone"]>;
  onDone: () => void;
};

function Item({ ref, row, run, base, where, send, onDone }: ItemProps) {
  const { message, done, group } = row;
  const place = placeOf(row);
  const who = message && speakerOf(message).name;
  const Sign = message?.answer ? AgentSign : PersonSign;
  const doneWords = done ? "Take back" : "Mark as done";
  const what = whatHappened(row);
  const action = row.kind === "reply" && row.text ? ` ${what}` : "";
  const about = message
    ? `, ${who}${action}: ${messageStart(message)}`
    : `: ${what}`;
  return (
    <Row
      ref={ref}
      sign={who ? <Sign name={who} /> : <Icon name="about" size={20} />}
      who={who ?? ""}
      what={what}
      where={message && where}
      when={
        <>
          {group && `${howMany(row)}, `}
          {!run && (
            <time dateTime={row.createdAt}>
              {sentWhen(new Date(row.createdAt))}
            </time>
          )}
        </>
      }
      done={done}
      action={
        <>
          {place && (
            <Link
              className="w-button w-button-quiet"
              data-list-row={row.id}
              to={`${base}/${place}`}
              state={{ goTo: firstOf(row) }}
            >
              <span>
                {row.kind === "member_left"
                  ? "Open tickets"
                  : row.kind === "ticket_assigned" ||
                      row.kind === "ticket_finished"
                    ? "Open ticket"
                    : row.kind === "run_ended" ||
                        row.kind === "run_accepted" ||
                        row.kind === "run_answered"
                      ? "Open run"
                      : row.kind === "run_asks"
                        ? "Open question"
                        : row.kind === "ai_needs_owner"
                          ? "Open AI help"
                          : row.kind === "tool_needs_owner"
                            ? "Open Connected tools"
                            : row.kind === "agent_sharing"
                              ? "Open agent"
                              : message?.threadId &&
                                  !(row.kind === "direct" && group)
                                ? "Open thread"
                                : row.kind === "direct"
                                  ? "Open conversation"
                                  : row.kind === "message"
                                    ? "Open channel"
                                    : "Open message"}
                {who && <span className="w-hidden-text"> from {who}</span>}
              </span>
            </Link>
          )}
          {/* The same button, so the keyboard keeps its place. */}
          <SendButton
            kind="quiet"
            send={send}
            onDone={onDone}
            label={`${doneWords}${about}`}
          >
            {doneWords}
          </SendButton>
        </>
      }
    >
      {run && (
        <>
          {run.question && (
            <span className="ticket-asks">{showHidden(run.question)}</span>
          )}
          <RunFacts run={run} />
        </>
      )}
      {message && (
        <div className="message">
          {message.text ? (
            <FormattedText {...inboxPreview(message)} />
          ) : (
            <p>{fileNames(message)}</p>
          )}
        </div>
      )}
    </Row>
  );
}

/** Loads the items below. */
function Earlier({ view, load, onChange }: ItemsProps) {
  const [last] = view.rows.slice(-1);
  const place = useRef<HTMLDivElement>(null);
  return (
    <div ref={place}>
      <SendButton
        send={async () => {
          const page = await load(last?.id);
          return page.ok ? { ok: true as const, page } : page;
        }}
        onDone={({ page }) => {
          // The keyboard goes on with the first item that was added, because this may go away.
          const above = place.current?.parentElement?.querySelector(
            ".w-inbox > :last-child",
          );
          flushSync(() => onChange((old) => addEarlier(old, page)));
          const next = above?.nextElementSibling;
          if (next instanceof HTMLElement) focusOn(next);
        }}
      >
        Show earlier
      </SendButton>
    </div>
  );
}
