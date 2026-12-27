import { useCallback, useId, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link } from "react-router";
import { AgentWord, Button, Buttons, Card, Note } from "./design";
import { focusOn, onFocusLost } from "./focus";
import type { Live } from "./live";
import { loadProblem } from "./NotLoaded";
import { placeOfRun } from "./runWords";
import { showHidden } from "./showHidden";
import {
  changeWords,
  decisionWords,
  nextSuggestion,
  outdatedWords,
  type SuggestedChange,
  type Suggestion,
  type SuggestionDecision,
  type SuggestionList,
  stopsAgent,
} from "./suggestions";
import { useTicketNews } from "./TicketPages";
import type { Run, Ticket, TicketResult, Tickets } from "./tickets";
import { useAnswer } from "./useAnswer";
import "./suggestions.css";

const isProblem = (result: SuggestionList) => !result.ok;

type Props = {
  ticketId: string;
  status: Ticket["status"];
  acceptMove: (
    status: Ticket["status"],
    accept: (stop?: string) => Promise<TicketResult>,
  ) => Promise<TicketResult>;
  runs: Run[]; // the ticket's
  base: string; // the workspace's address, such as "/w/123"
  home: string; // the project's home channel, which the news about its tickets belong to
  api: Tickets;
  live: Live;
  /** Gets the ticket as it is after a decision. */
  onTicket: (ticket: Ticket) => void;
  /** The ticket isn't what the page shows. */
  onRefused: () => void;
};

/** What agents would change in this ticket. A person accepts or declines it. Without any, nothing is shown. */
export function TicketSuggestions(props: Props) {
  const { ticketId, base, home, api, live, onTicket, onRefused } = props;
  const ask = useCallback(
    () => api.suggestions.list(ticketId),
    [api, ticketId],
  );
  const [result, setResult, reload] = useAnswer<SuggestionList>(ask, isProblem);
  useTicketNews(live, home, reload);
  const sending = useRef(false); // changes at once, while busy waits for a redraw
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState(""); // it stays when the suggestion goes away
  const [news, setNews] = useState("");
  const place = useRef<HTMLParagraphElement>(null);
  const rows = useRef<HTMLOListElement>(null);
  const id = useId();

  const list = result?.ok ? result.suggestions : [];

  function continueAfter(one: Suggestion) {
    const next = nextSuggestion(list, one.id);
    const remaining = rows.current?.querySelectorAll<HTMLElement>(
      "li[data-suggestion]",
    );
    const target =
      [...(remaining ?? [])].find((row) => row.dataset.suggestion === next) ??
      remaining?.[0] ??
      place.current?.closest(".projects")?.querySelector("h1");
    focusOn(target);
    target?.scrollIntoView({ block: "nearest" });
  }

  async function decide(one: Suggestion, decision: SuggestionDecision) {
    if (sending.current) return;
    sending.current = true;
    setBusy(true);
    setProblem("");
    setNews("");
    const save = (stop?: string) =>
      api.suggestions.decide(ticketId, one.id, decision, stop);
    const status = one.changes.find((change) => change.field === "status")?.to;
    const saved =
      decision === "accept" && status
        ? await props.acceptMove(status as Ticket["status"], save)
        : await save();
    sending.current = false;
    setBusy(false);
    if (!saved.ok && !saved.message) return;
    reload();
    if (!saved.ok) {
      setProblem(saved.message);
      onRefused();
      return;
    }
    flushSync(() => {
      onTicket(saved.ticket);
      setNews(decisionWords(one, decision));
      setResult((old) =>
        old?.ok
          ? {
              ok: true,
              suggestions: old.suggestions.filter(({ id }) => id !== one.id),
            }
          : old,
      );
    });
    // The buttons are gone, so the keyboard needs a new place.
    continueAfter(one);
  }

  return (
    <>
      {/* It must be there before the first decision. Otherwise a screen reader doesn't say it. */}
      <p className="w-hidden-text" role="status" ref={place}>
        {news}
      </p>
      {loadProblem("Suggested changes", result, reload)}
      {(list.length > 0 || problem) && (
        <section aria-labelledby={id}>
          <h2 id={id}>Suggested by agents</h2>
          {problem && <Note kind="problem">{problem}</Note>}
          {list.length > 0 && (
            <ol className="suggestions" ref={rows}>
              {list.map((one) => (
                <li
                  key={one.id}
                  data-suggestion={one.id}
                  ref={(row) => onFocusLost(row, () => continueAfter(one))}
                >
                  <OneSuggestion
                    one={one}
                    stops={stopsAgent(one, props.status, props.runs)}
                    base={base}
                    busy={busy}
                    decide={decide}
                  />
                </li>
              ))}
            </ol>
          )}
        </section>
      )}
    </>
  );
}

export function OneSuggestion(props: {
  one: Suggestion;
  stops: boolean; // accepting it stops the agent that works on this ticket
  base: string;
  busy: boolean;
  decide: (one: Suggestion, decision: SuggestionDecision) => void;
}) {
  const { one, base, busy, decide } = props;
  const { agent, starter, run, ticket } = one;
  const outdated = outdatedWords(one);
  const to = placeOfRun({
    number: run,
    ticketId: ticket.id,
    projectId: ticket.projectId,
  });
  return (
    <Card>
      <p>
        {agent.name} <AgentWord /> suggested this in{" "}
        <Link to={`${base}/${to}`}>
          run {run} of {ticket.name}
        </Link>
        , started by {starter.name}.
      </p>
      {one.changes.map((change, at) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: the parts of a suggestion never move
        <Change key={at} change={change} />
      ))}
      {outdated && (
        <Note>
          {outdated} You can still decline this suggestion or edit the ticket
          yourself.
        </Note>
      )}
      {props.stops && (
        <Note>This also stops the agent that works on this ticket.</Note>
      )}
      <Buttons>
        {!outdated && (
          <Button
            kind="main"
            aria-disabled={busy}
            onClick={() => decide(one, "accept")}
          >
            Accept change
          </Button>
        )}
        <Button aria-disabled={busy} onClick={() => decide(one, "decline")}>
          Decline change
        </Button>
      </Buttons>
    </Card>
  );
}

/** Both texts are shown as they are. Nothing in them can be clicked, and hidden characters are written out. */
function Change({ change }: { change: SuggestedChange }) {
  const { name, now, suggested } = changeWords(change);
  const long = change.field === "title" || change.field === "description";
  const scrollArea = (label: string) =>
    long ? { role: "region", "aria-label": label, tabIndex: 0 } : undefined;
  return (
    <fieldset className={`suggestion ${long ? "suggestion-long" : ""}`}>
      <legend>{name}</legend>
      <div>
        <span className="suggestion-when">Now</span>
        <div className="suggestion-text" {...scrollArea(`${name} now`)}>
          {showHidden(now)}
        </div>
      </div>
      <div>
        <span className="suggestion-when">Suggested</span>
        <div
          className="suggestion-text suggestion-new"
          {...scrollArea(`Suggested ${change.field}`)}
        >
          {showHidden(suggested)}
        </div>
      </div>
    </fieldset>
  );
}
