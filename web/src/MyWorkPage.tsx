import { useEffect } from "react";
import { Link } from "react-router";
import { Card, EmptyState, ListRow, Priority, RunState, Scene } from "./design";
import type { Live } from "./live";
import { CantShow, Loading } from "./NotLoaded";
import type { ProjectList } from "./projects";
import { RowLink } from "./RowLink";
import type { Owner } from "./remembered";
import { runAnchor } from "./runWords";
import { showHidden } from "./showHidden";
import { addressOf, isProblem, nameOf, StatusLabel } from "./TicketPages";
import type { MyRunList, Status, Ticket, TicketList, Tickets } from "./tickets";
import { titleOf } from "./ticketWords";
import { useAnswer } from "./useAnswer";
import { useReturnToRow, useSavedList } from "./useListPlace";
import { useRowFocus } from "./useRowFocus";
import "./projects.css";
import "./tickets.css";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  projects: ProjectList | undefined; // nothing until the first answer
  api: Tickets;
  live: Live;
};

const noRuns = (answer: MyRunList) => !answer.ok;

/** The server sorts the tickets in this order too, and by priority within each group. */
const groups: { name: string; statuses: Status[] }[] = [
  { name: "Working on now", statuses: ["in_progress", "in_review"] },
  { name: "Todo", statuses: ["todo"] },
  { name: "Backlog", statuses: ["backlog"] },
];

export function MyWorkRoute(props: Props & Owner) {
  const [place, keep] = useSavedList(props);
  return <MyWorkPage {...props} place={place} keep={keep({})} />;
}

/** The agents' runs that wait for this person, and the open tickets that are assigned to them, in every project. */
export function MyWorkPage({
  base,
  projects,
  api,
  live,
  keep,
  place,
}: Props & {
  keep?: React.MouseEventHandler;
  place?: ReturnType<typeof useSavedList>[0];
}) {
  const [result, , reload] = useAnswer<TicketList>(api.mine, isProblem);
  const [waiting, , reloadWaiting] = useAnswer<MyRunList>(api.myRuns, noRuns);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (
          ["tickets", "channels", "agents", "members", "reload"].includes(
            news.kind,
          )
        ) {
          reload();
          reloadWaiting();
        }
      }),
    [live, reload, reloadWaiting],
  );
  useReturnToRow(place ?? null, !!result && !!waiting);
  const tickets = result?.ok ? result.tickets : [];
  const runs = waiting?.ok ? waiting.runs : [];
  const waits = [
    {
      name: "Waiting for your answer",
      runs: runs.filter((run) => run.question !== undefined),
      words: "Asked by",
    },
    {
      name: "Waiting for your decision",
      runs: runs.filter((run) => run.question === undefined),
      words: "Finished by",
    },
  ];
  const sections = groups.map(({ name, statuses }) => ({
    name,
    own: tickets.filter((one) => statuses.includes(one.status)),
  }));
  const { heading, rowRef } = useRowFocus(
    [
      ...waits.flatMap(({ runs }) =>
        runs.map(({ ticket }) => `run-${ticket.id}`),
      ),
      ...sections.flatMap(({ own }) => own.map((ticket) => ticket.id)),
    ],
    (row) => row.querySelector("a")?.focus(),
  );
  return (
    <div className="projects" onClickCapture={keep}>
      <title>My work – Workngn</title>
      <h1 ref={heading}>My work</h1>
      {(!result || !waiting) && <Loading />}
      {result && !result.ok && (
        <CantShow
          title={
            waiting?.ok === false
              ? "Your tickets and waiting runs can't be shown"
              : "Your tickets can't be shown"
          }
          message={result.message}
        />
      )}
      {result?.ok !== false && waiting && !waiting.ok && (
        <CantShow
          title="The runs that wait for you can't be shown"
          message={waiting.message}
        />
      )}
      {result?.ok && waiting?.ok && !tickets.length && !runs.length && (
        <EmptyState
          align="left"
          level={2}
          title="Nothing is assigned to you"
          picture={<Scene name="clear-desk" size="small" />}
          action={
            <Link className="w-button" to={`${base}/projects`}>
              See all projects
            </Link>
          }
        >
          Open tickets that are assigned to you appear here, from every project.
          So do questions of agents, and results that wait for your decision.
        </EmptyState>
      )}
      {waits.map(
        ({ name, runs, words }) =>
          runs.length > 0 && (
            <section key={name}>
              <h2>{name}</h2>
              <Card>
                <ul>
                  {runs.map(({ ticket, number, question, command }) => (
                    <li
                      key={ticket.id}
                      data-list-row={`run-${ticket.id}`}
                      ref={rowRef(`run-${ticket.id}`)}
                    >
                      <TicketRow
                        base={base}
                        ticket={ticket}
                        projects={projects}
                        waits={{
                          number,
                          words: command
                            ? `${ticket.assignee?.name} needs your yes for this`
                            : `${words} ${ticket.assignee?.name}`,
                          question,
                        }}
                      />
                    </li>
                  ))}
                </ul>
              </Card>
            </section>
          ),
      )}
      {sections.map(({ name, own }) => {
        return (
          own.length > 0 && (
            <section key={name}>
              <h2>{name}</h2>
              <Card>
                <ul>
                  {own.map((ticket) => (
                    <li
                      key={ticket.id}
                      data-list-row={ticket.id}
                      ref={rowRef(ticket.id)}
                    >
                      <TicketRow
                        base={base}
                        ticket={ticket}
                        projects={projects}
                      />
                    </li>
                  ))}
                </ul>
              </Card>
            </section>
          )
        );
      })}
    </div>
  );
}

type RowProps = Pick<Props, "base" | "projects"> & {
  ticket: Ticket;
  /** An agent's run that waits for the person. Its heading then says more than the status. */
  waits?: { number: number; words: string; question: string | undefined };
};

function TicketRow({ base, ticket, projects, waits }: RowProps) {
  const project =
    projects?.ok &&
    projects.projects.find((one) => one.id === ticket.projectId);
  return (
    <ListRow
      // On a phone, the run is far below the top of its ticket.
      href={`${addressOf(base, ticket)}${waits ? `#${runAnchor(waits.number)}` : ""}`}
      link={RowLink}
      end={
        <>
          <Priority level={ticket.priority} />
          {waits?.question && <RunState state="needs-you" />}
          {!waits && <StatusLabel status={ticket.status} />}
        </>
      }
    >
      <span>
        {project && (
          <span className="ticket-number">{nameOf(project, ticket)}</span>
        )}{" "}
        {titleOf(ticket)}
        {waits?.question && (
          <span className="ticket-asks">{showHidden(waits.question)}</span>
        )}
        {waits && <span className="ticket-by">{waits.words}</span>}
      </span>
    </ListRow>
  );
}
