import {
  Fragment,
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useLocation, useNavigate } from "react-router";
import { Button, Icon, Note, SendButton } from "./design";
import { useInbox } from "./InboxLink";
import { checkInbox, type InboxOrder, isInboxPlace } from "./inboxOrder";
import type { Live } from "./live";
import { focusOnTitle } from "./newPage";
import { type Owner, remembered } from "./remembered";
import { useAnswer } from "./useAnswer";
import { useNothingWaits } from "./WorkspaceTitle";

type Props = Owner & {
  base: string;
  live: Live;
  mark: string | undefined;
  onSessionEnded: () => void;
  children: ReactNode;
};

export function InboxStrip(props: Props) {
  const { state, pathname, search, hash } = useLocation();
  const id = state?.inboxOrder;
  const [visit, setVisit] = useState("");
  const { accountId, workspaceId } = props;
  const order = useMemo(
    () =>
      state?.inboxOrder
        ? (remembered.page(
            { accountId, workspaceId },
            state.inboxOrder,
          ) as InboxOrder | null)
        : null,
    [accountId, workspaceId, state],
  );
  const current = order?.entries?.find((entry) => entry.id === order.row);
  const here =
    order &&
    current &&
    isInboxPlace(`${props.base}/${current.place}`, pathname, hash, search);
  // Every entry starts afresh, even two messages in the same channel. Whoever goes on from there,
  // for example to a thread, keeps the page and their place in it.
  const now = here ? `${id} ${order.row}` : visit;
  if (now !== visit) setVisit(now);
  return (
    <>
      {here && <Controls {...props} order={order} pageId={id} key={now} />}
      <Fragment key={`${now} page`}>{props.children}</Fragment>
    </>
  );
}

const failed = (result: Awaited<ReturnType<typeof checkInbox>>) => !result.ok;
function Controls(props: Props & { order: InboxOrder; pageId: string }) {
  const { order, live, mark, base, pageId } = props;
  const api = useInbox(props);
  const navigate = useNavigate();
  const nothingWaits = useNothingWaits();
  const ask = useCallback(() => checkInbox(api, order), [api, order]);
  const [answer, change, reload] = useAnswer(ask, failed);
  const loaded = useRef(mark);
  useEffect(() => {
    if (loaded.current !== mark) {
      loaded.current = mark;
      reload();
    }
  }, [mark, reload]);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["tickets", "channels", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  const end = useRef<HTMLButtonElement>(null);
  const { state, hash } = useLocation();
  useEffect(() => {
    // Message links with goTo and run anchors already focus their destination.
    const stop = !state?.goTo && !hash ? focusOnTitle() : undefined;
    function back(event: KeyboardEvent) {
      if (
        event.key === "Tab" &&
        event.shiftKey &&
        end.current &&
        event.target instanceof Element &&
        event.target.matches("main h1, main .message, main .ticket-runs > li")
      ) {
        event.preventDefault();
        end.current.focus();
      }
    }
    document.addEventListener("keydown", back);
    return () => {
      stop?.();
      document.removeEventListener("keydown", back);
    };
  }, [state, hash]);

  // A live update about a removal may still be on its way.
  const moving = useRef(false);
  const [problem, setProblem] = useState("");
  async function go(direction: "previous" | "next") {
    if (moving.current) return;
    moving.current = true;
    setProblem("");
    const latest = await ask();
    moving.current = false;
    if (!end.current) return; // left the page while waiting
    if (!latest.ok) {
      setProblem(latest.message);
      return;
    }
    const entry = latest.position[direction];
    if (!entry) {
      reload();
      return;
    }
    remembered.savePage(
      props,
      { ...order, row: entry.id, index: order.entries.indexOf(entry) },
      pageId,
    );
    navigate(`${base}/${entry.place}`, {
      replace: true,
      state: { inboxOrder: pageId, goTo: entry.goTo },
    });
  }
  const position = answer?.ok ? answer.position : undefined;
  const { previous, next, done } = position ?? {};
  const label = next ? "Next" : "Back to the inbox";
  return (
    <div className="inbox-strip">
      <span role="status">
        {position?.number ? (
          <>
            <span className="inbox-prefix">Inbox, </span>
            {position.number} of {position.total}
          </>
        ) : position ? (
          "Not in your inbox any more"
        ) : null}
      </span>
      {answer && !answer.ok && <Note kind="problem">{answer.message}</Note>}
      {problem && <Note kind="problem">{problem}</Note>}
      {position && (
        <>
          {position.number > 0 && (
            <>
              {position.fresh > 0 && <span>· {position.fresh} new</span>}
              <SendButton
                kind="quiet"
                send={() => api.setDone(order.row, !done)}
                onDone={() => {
                  change((old) =>
                    old?.ok
                      ? {
                          ...old,
                          position: { ...old.position, done: !done },
                          empty: false,
                        }
                      : old,
                  );
                  reload();
                }}
              >
                {done ? "Take back" : "Mark as done"}
              </SendButton>
            </>
          )}
          <Button
            kind="quiet"
            disabled={!previous}
            onClick={() => go("previous")}
            aria-label="Previous"
          >
            <span className="inbox-wide">Previous</span>
            <span className="inbox-small">
              <Icon name="opens" />
            </span>
          </Button>
          <Button
            ref={end}
            kind="quiet"
            aria-label={label}
            onClick={() => (next ? go("next") : navigate(-1))}
          >
            <span className="inbox-wide">{label}</span>
            <span className="inbox-small">
              {next ? <Icon name="opens" /> : "Inbox"}
            </span>
          </Button>
          {answer?.ok && answer.empty && position.number > 0 && (
            <span className="inbox-empty">{nothingWaits}.</span>
          )}
        </>
      )}
    </div>
  );
}
