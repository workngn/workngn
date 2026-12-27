import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router";
import { loadProblem } from "./NotLoaded";
import { useNewMonth } from "./useCalendar";
import "./AIHelpPage.css";
import { monthName } from "./AIUse";
import { createAI, type NoticeAnswer } from "./ai";
import { Button, Note } from "./design";
import type { Live } from "./live";
import { about, dollars } from "./money";
import { useAnswer } from "./useAnswer";

type Props = {
  base: string;
  workspaceId: string;
  accountId: string;
  live: Live;
  onSessionEnded: () => void;
};

const isProblem = (answer: NoticeAnswer) => !answer.ok;

/** Tells an owner on every page that 80% of the monthly limit is used, until they close it. */
export function AINotice(props: Props) {
  const { workspaceId, accountId, live, onSessionEnded } = props;
  const api = useMemo(
    () =>
      createAI(window.location.origin, workspaceId, accountId, onSessionEnded),
    [workspaceId, accountId, onSessionEnded],
  );
  const [notice, change, reload] = useAnswer<NoticeAnswer>(
    api.notice,
    isProblem,
  );
  useNewMonth(reload);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "ai" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  const place = useRef<HTMLDivElement>(null);
  const [problem, setProblem] = useState("");
  const show = notice?.ok && notice.show;

  // Pressing twice does no harm, because closing a closed notice changes nothing.
  async function close() {
    const answer = await api.closeNotice();
    setProblem(answer.ok ? "" : answer.message);
    if (!answer.ok) return;
    change((old) => (old?.ok ? { ...old, show: false } : old));
    place.current?.focus(); // the button is gone
  }
  return (
    <div ref={place} className="ai-notice" tabIndex={-1} aria-live="polite">
      {loadProblem("AI help warnings", notice, reload)}
      {show && (
        <div className="ai-notice-text">
          <Note>
            AI help has used {about(notice.used)} of its {dollars(notice.limit)}{" "}
            for {monthName(notice.month)}.{" "}
            {notice.stopped
              ? "What is left is too little for another request, so it has stopped until the next month. To go on, raise the limit or choose a cheaper model."
              : "At the limit, it stops until the next month."}{" "}
            <Link to={`${props.base}/ai`}>See the use</Link>{" "}
            <Button kind="quiet" onClick={close}>
              Close until next month
            </Button>
          </Note>
          {problem && <Note kind="problem">{problem}</Note>}
        </div>
      )}
    </div>
  );
}
