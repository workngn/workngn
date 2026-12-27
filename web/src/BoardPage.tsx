import {
  Fragment,
  memo,
  type ReactNode,
  type RefObject,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { useOutletContext } from "react-router";
import { AddTicket } from "./AddTicket";
import { usableAgents } from "./agents";
import {
  boardTickets,
  type Columns,
  cardContent,
  cardOrder,
  findCard,
  firstFilled,
  hiddenByFilter,
  inColumns,
  putTicket,
  returnCard,
  type Spot,
  spotAt,
  statuses,
  withMove,
} from "./board";
import { TicketCopy } from "./CopyLink";
import type { Channel } from "./channels";
import {
  AgentSign,
  Blocked,
  Board,
  BoardCard,
  BoardColumn,
  Button,
  type CardState,
  ChoiceField,
  DropLine,
  MoveMenu,
  nameInList,
  PersonSign,
  Priority,
  SidePanel,
} from "./design";
import { focusOn } from "./focus";
import type { TicketLabel } from "./labels";
import { ticketAddress } from "./links";
import { CantShow, Loading } from "./NotLoaded";
import { columnForm, type NewTickets } from "./newTickets";
import { offlineCard } from "./offlineAgent";
import { FindProject } from "./ProjectPages";
import type { Project } from "./projects";
import { SafetyNet } from "./SafetyNet";
import { TicketQuestion, useTicketQuestion } from "./StartQuestion";
import { hint } from "./shortcuts";
import { TicketFilters, ticketsAtOnce, useFilter } from "./TicketFilters";
import { LabelTags, useLabels } from "./TicketLabels";
import {
  nameOf,
  OlderTickets,
  OpenTicket,
  type TicketPageProps,
  useProjectTickets,
} from "./TicketPages";
import { useAgentList, useComputerList } from "./TicketRuns";
import { isFiltered, matches } from "./ticketFilter";
import type { Status, Ticket } from "./tickets";
import { assigneeWords, statusWords, titleOf } from "./ticketWords";
import { useDragging } from "./useDragging";
import { useKeyboardMoves } from "./useKeyboardMoves";
import { useMoves } from "./useMoves";
import { CardLink, cardOf, useOpenCard } from "./useOpenCard";
import { useRowFocus } from "./useRowFocus";
import "./board.css";

type Props = TicketPageProps & { forms: NewTickets };

/** The tickets of a project as cards, in one column for each status. */
export function BoardPage(props: Props) {
  const { base, channels, projects } = props;
  return (
    <FindProject base={base} channels={channels} result={projects}>
      {(project, home) => (
        // The key starts every project afresh.
        <OpenBoard key={project.id} project={project} home={home} {...props} />
      )}
    </FindProject>
  );
}

type OpenProps = Props & { project: Project; home: Channel | undefined };

function OpenBoard({ project, home, forms, projects, ...rest }: OpenProps) {
  const { base, api, live, computerApi } = rest;
  const { agents, agentProblem } = useAgentList(rest.agentApi, live);
  const { computers, computerProblem } = useComputerList(computerApi, live);
  const heading = useOutletContext<RefObject<HTMLHeadingElement | null>>();
  const open = useOpenCard(`${base}/p/${project.id}/board`, rest, heading);
  const { result, setResult, reload, moreTickets, runMark, runProblem } =
    useProjectTickets(api, project, live);
  const show = (ticket: Ticket, add = false) =>
    setResult((old) =>
      old?.ok ? { ...old, tickets: putTicket(old.tickets, ticket, add) } : old,
    );
  const tickets = result?.ok ? result.tickets : [];
  const [change, asked] = useTicketQuestion(
    api,
    (id) => tickets.find((one) => one.id === id),
    show,
  );
  const shown = tickets.find((one) => one.id === open.id);
  const nameOfId = (id: string) => {
    const ticket = tickets.find((one) => one.id === id);
    return ticket ? nameOf(project, ticket) : "this ticket";
  };
  const { labels, labelProblem } = useLabels(api, live, project.id);
  const [chosen, setFilter] = useFilter(labels);
  // The columns say the status already. It stays in the address, for the list.
  const filter = { ...chosen, status: "" as const };
  // Whoever adds a ticket sees it, also if it doesn't fit the filter.
  const [added, setAdded] = useState(() => new Set<string>());
  const [menu, setMenu] = useState<CardPosition & { id: string }>();
  const [pressed, setPressed] = useState<CardsProps["menu"]>();
  const [picked, setPicked] = useState<string>();
  const visible = boardTickets(
    tickets,
    filter,
    added,
    menu?.id ?? picked ?? pressed?.id,
  );
  const chosenFilter = JSON.stringify(filter);
  const previous = useRef({ filter: chosenFilter, visible });
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  useLayoutEffect(() => {
    const last = previous.current;
    previous.current = { filter: chosenFilter, visible };
    // Whoever has just chosen a filter knows why cards go.
    if (last.filter !== chosenFilter) return;
    const gone = hiddenByFilter(last.visible, visible, tickets);
    if (gone.length) setHidden(new Set(gone.map((one) => one.id)));
  });
  const showing = new Set(visible);
  const missing = tickets.filter(
    (one) => hidden.has(one.id) && !showing.has(one),
  );
  const readOnly = home?.archived === true;
  return (
    <>
      <section className="board-main" aria-label="Board">
        {runProblem}
        {labelProblem}
        {agentProblem}
        {computerProblem}
        {!result && <Loading />}
        {result && !result.ok && (
          <CantShow title="The board can't be shown" message={result.message} />
        )}
        {asked && (
          <TicketQuestion
            asked={asked}
            name={nameOfId(asked.ticketId)}
            agents={usableAgents(agents, rest.accountId)}
            computers={computers}
          />
        )}
        {result?.ok && (
          <Cards
            filters={
              tickets.length > 0 && (
                <TicketFilters
                  filter={filter}
                  onChange={(next) => {
                    setAdded(new Set());
                    setHidden(new Set());
                    setFilter(
                      isFiltered(next)
                        ? { ...next, status: chosen.status }
                        : next,
                    );
                  }}
                  tickets={tickets}
                  shown={tickets.filter((one) => matches(one, filter)).length}
                  labels={labels}
                />
              )
            }
            // Of a ticket that a filter hides, "hidden" tells everybody.
            leftBoard={(id) =>
              tickets.some((one) => one.id === id)
                ? ""
                : "The ticket is no longer on this board."
            }
            hidden={
              missing.length === 1 && missing[0]
                ? `Your filters hide ${nameOf(project, missing[0])}.`
                : missing.length
                  ? `Your filters hide ${missing.length} more tickets.`
                  : ""
            }
            pressed={pressed}
            setPressed={setPressed}
            setPicked={setPicked}
            menu={menu}
            setMenu={setMenu}
            tickets={visible}
            runMark={runMark}
            offline={(ticket) => offlineCard(ticket, agents)}
            labels={labels}
            older={result.older}
            moreTickets={moreTickets}
            project={project}
            forms={forms}
            change={change}
            show={(ticket, add) => {
              if (add) setAdded((old) => new Set(old).add(ticket.id));
              show(ticket, add);
            }}
            reload={reload}
            open={open}
            readOnly={readOnly}
          />
        )}
      </section>
      {open.id && (
        <TicketPanel
          title={shown ? nameOf(project, shown) : "Ticket"}
          actions={
            shown && (
              <TicketCopy
                key={shown.id}
                number={nameOf(project, shown)}
                title={shown.title}
                link={ticketAddress(base, project.id, shown.id)}
              />
            )
          }
          opened={open.opened}
          bodyRef={open.panelBody}
          onClose={open.close}
        >
          <OpenTicket
            key={open.id}
            id={open.id}
            project={project}
            projects={projects?.ok ? projects.projects : [project]}
            inPanel
            {...rest}
          />
        </TicketPanel>
      )}
    </>
  );
}

/** The ticket beside the board. On a narrow screen it covers the board. */
function TicketPanel(props: {
  title: string;
  /** Changes whenever somebody opens a card, also if it is open already. */
  opened: string;
  bodyRef: ReturnType<typeof useOpenCard>["panelBody"];
  onClose: () => void;
  actions: ReactNode;
  children: ReactNode;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: opening it again counts too
  useEffect(() => heading.current?.focus(), [props.opened]);
  return (
    <SidePanel
      className="board-ticket"
      bodyRef={props.bodyRef}
      title={props.title}
      onClose={props.onClose}
      titleRef={heading}
      actions={props.actions}
    >
      <SafetyNet name="a ticket beside the board" place={props.opened}>
        {props.children}
      </SafetyNet>
    </SidePanel>
  );
}

type CardsProps = {
  hidden: string;
  pressed: CardsProps["menu"];
  setPressed: CardsProps["setMenu"];
  setPicked: (id: string | undefined) => void;
  leftBoard: (id: string) => string;
  menu: (CardPosition & { id: string }) | undefined;
  setMenu: (menu: CardsProps["menu"]) => void;
  runMark: ReturnType<typeof useProjectTickets>["runMark"];
  offline: (ticket: Ticket) => string; // about the computer of its agent
  filters: ReactNode;
  tickets: Ticket[];
  labels: TicketLabel[] | undefined;
  /** How many more there are in each column, from long ago. */
  older: Partial<Record<Status, number>> | undefined;
  moreTickets: ReturnType<typeof useProjectTickets>["moreTickets"];
  project: Project;
  forms: NewTickets;
  change: ReturnType<typeof useTicketQuestion>[0];
  show: (ticket: Ticket, add?: boolean) => void;
  reload: () => void;
  open: ReturnType<typeof useOpenCard>;
  readOnly: boolean;
};

/** Such as "Todo, 2 of 5". */
function whereIs(columns: Columns, id: string) {
  const at = findCard(columns, id);
  if (!at) return "";
  const { status, index } = at;
  return `${statusWords[status]}, ${index + 1} of ${columns[status].length}`;
}

type CardPosition = { status: Status; index: number };

function Cards(props: CardsProps) {
  const { tickets, project, forms, open, readOnly } = props;
  const [speech, setSpeech] = useState<{ line: string; move?: string }>({
    line: "",
  });
  const setSaid = (line: string, move?: string) => setSpeech({ line, move });
  const byId = new Map(tickets.map((ticket) => [ticket.id, ticket]));
  const moves = useMoves(
    byId,
    async (ticket, spot) => {
      const result = await props.change(ticket, spot);
      // After Cancel, there is nothing to explain, but the card goes back.
      if (!result.ok && !result.message)
        setSaid(`${nameById(ticket.id)} stays where it was.`);
      return result;
    },
    props.show,
    props.reload,
  );
  const pinned = props.menu ?? props.pressed;
  const columns = inColumns(tickets, moves.spots, pinned);
  // Menus use the full columns, before a keyboard move previews a different order.
  const positions = new Map<string, CardPosition>();
  for (const status of statuses) {
    columns[status].forEach(({ id }, index) => {
      positions.set(id, { status, index });
    });
  }
  const [column, setColumn] = useState(() => firstFilled(columns)); // the one on a narrow screen
  const [limits, setLimits] = useState<Partial<Record<Status, number>>>({});
  const formOf = (status: Status) => forms.read(columnForm(project.id, status));
  const [adding, setAdding] = useState<ReadonlySet<Status>>(
    // Open from the start if something in there isn't saved.
    () => new Set(statuses.filter((one) => formOf(one).draft.title !== "")),
  );
  const [current, setCurrent] = useState(""); // the card that Tab goes to
  const page = useRef<HTMLDivElement>(null);

  const lastMove = speech.move && byId.get(speech.move);
  const feedback = lastMove ? moves.feedback(lastMove) : undefined;
  const said =
    lastMove && (feedback?.problem || feedback?.notice)
      ? `${nameOf(project, lastMove)}. ${feedback.problem ?? feedback.notice}`
      : feedback?.over
        ? "" // it may be somewhere else by now
        : speech.line;
  const nameById = (id: string) => {
    const ticket = byId.get(id);
    return ticket ? nameOf(project, ticket) : "The ticket";
  };

  const focusNext = useRef<string>(undefined);
  useLayoutEffect(() => {
    const id = focusNext.current;
    if (!id) return;
    focusNext.current = undefined;
    const card = cardOf(id);
    if (card?.checkVisibility()) return card.focus();
    // On a narrow screen the card went to a column that isn't shown.
    const chooser = page.current?.querySelector<HTMLElement>(
      ".board-chooser select",
    );
    if (chooser?.checkVisibility()) chooser.focus();
    else focusOn(page.current);
  });
  const [, redraw] = useState(0);
  function focus(id: string, destination?: Status) {
    if (destination) setColumn(destination);
    focusNext.current = id;
    setCurrent(id);
    redraw((n) => n + 1);
  }

  // The last card can be past Show more or in a different column on a phone.
  useLayoutEffect(() => {
    open.restore.current = (id, order) => {
      const target = returnCard(columns, id, order);
      const at = target && positions.get(target);
      if (target !== id) setSaid(props.leftBoard(id));
      if (!at) return false;
      if (at.index >= (limits[at.status] ?? ticketsAtOnce))
        setLimits({ ...limits, [at.status]: at.index + 1 });
      focus(target, at.status);
      return true;
    };
    return () => {
      open.restore.current = undefined;
    };
  });

  const menuMove = useRef<string>(undefined);
  function afterRefusal(card: HTMLElement) {
    if (
      menuMove.current === card.dataset.ticket &&
      card.matches(".w-ticket-back")
    )
      return card.querySelector<HTMLButtonElement>(".w-move-button");
  }
  // Within a column there is no replacement row to pass focus on.
  useLayoutEffect(() => {
    const id = menuMove.current;
    if (!id || moves.spots.some(([moving]) => moving === id)) return;
    const card = cardOf(id);
    if (card && card === document.activeElement) afterRefusal(card)?.focus();
    if (document.activeElement !== document.body) menuMove.current = undefined;
  });

  function drop(id: string, spot: Spot) {
    const ticket = byId.get(id);
    if (!ticket) return;
    menuMove.current = props.menu?.id;
    props.setMenu(undefined);
    props.setPressed(undefined);
    const next = withMove(columns, id, spot);
    const where = whereIs(next, id);
    focus(id);
    // A card held in place can have a different position on the server.
    const before = pinned ? inColumns(tickets, moves.spots) : columns;
    if (where === whereIs(before, id)) {
      setSaid(`${nameById(id)} stays in ${where}.`);
      return;
    }
    setSaid(`${nameById(id)} is now in ${where}.`, id);
    moves.move(ticket, spot);
  }

  const limited = (all: Columns, keep?: string) => {
    const kept = keep ? findCard(all, keep) : undefined;
    return Object.fromEntries(
      statuses.map((status) => {
        const limit = limits[status] ?? ticketsAtOnce;
        const least = kept?.status === status ? kept.index + 1 : 0;
        return [status, all[status].slice(0, Math.max(limit, least))];
      }),
    ) as Columns;
  };
  const showCard = (id: string) => open.show(cardOrder(columns, id));
  const keyboard = useKeyboardMoves({
    columns,
    visible: limited,
    say: setSaid,
    nameOf: nameById,
    whereIs,
    drop,
    focus,
    open: showCard,
    readOnly,
  });
  const { setPicked } = props;
  useLayoutEffect(
    () => setPicked(keyboard.heldId),
    [keyboard.heldId, setPicked],
  );
  const all = keyboard.shown;
  const visible = limited(all, keyboard.heldId);
  const ids = statuses.flatMap((status) =>
    visible[status].map((ticket) => ticket.id),
  );
  const { rowRef } = useRowFocus(
    ids,
    (row) => (afterRefusal(row) ?? row).focus({ preventScroll: true }),
    (id, next) => {
      const at = positions.get(id);
      if (next === id && at) {
        setColumn(at.status);
        // A move that didn't work says more than the place where the card is back.
        if (!(speech.move === id && (feedback?.problem || feedback?.notice)))
          setSaid(`${nameById(id)} is in ${whereIs(columns, id)}.`);
      } else {
        setSaid(props.leftBoard(id));
        if (!next) focusOn(page.current);
      }
      if (next && !cardOf(next)?.checkVisibility())
        focus(next, positions.get(next)?.status);
    },
  );
  const dragging = useDragging(visible, drop, props.setPressed);
  const { drag } = dragging;
  const landing =
    drag?.spot && findCard(withMove(visible, drag.id, drag.spot), drag.id);

  function toggleAdding(status: Status, on: boolean) {
    setAdding((old) => {
      const next = new Set(old);
      if (on) next.add(status);
      else next.delete(status);
      return next;
    });
  }

  // A card can keep its drawing, but its next action needs today's neighbours.
  const actions = {
    showCard,
    drop,
    columns,
    positions,
    onKeyDown: keyboard.onKeyDown,
  };
  const latest = useRef(actions);
  useLayoutEffect(() => {
    latest.current = actions;
  });

  function card(ticket: Ticket, isTabStop: boolean) {
    const { id, assignee } = ticket;
    const mark = props.runMark(ticket);
    const away = props.offline(ticket);
    const title = titleOf(ticket);
    const name = nameOf(project, ticket);
    const at = positions.get(id);
    const { problem, notice } = moves.feedback(byId.get(id) ?? ticket);
    const state: CardState | undefined =
      drag?.id === id
        ? "moving"
        : keyboard.heldId === id
          ? "picked"
          : problem
            ? "back"
            : moves.isSlow(id)
              ? "saving"
              : undefined;
    return (
      <CardDrawing
        content={cardContent(ticket, props.labels)}
        details={JSON.stringify([
          name,
          open.addressOf(id),
          readOnly,
          !!mark,
          away,
          state,
          problem,
          notice,
          !!notice && speech.move === id,
          isTabStop,
          at?.status,
          at?.index === 0,
          at && at.index === columns[at.status].length - 1,
          // The focused row needs the latest neighbours if it disappears.
          current === id && ids,
        ])}
        draw={() => (
          <BoardCard
            ref={rowRef(id)}
            number={name}
            title={title}
            href={open.addressOf(id)}
            link={CardLink}
            onClick={(event) => {
              if (
                event.defaultPrevented ||
                event.button !== 0 ||
                event.ctrlKey ||
                event.metaKey ||
                event.altKey ||
                event.shiftKey
              )
                return;
              if (
                !(event.target instanceof Element) ||
                !event.target.closest("a.w-ticket-title")
              )
                return;
              event.preventDefault();
              latest.current.showCard(id);
            }}
            priority={<Priority level={ticket.priority} />}
            assignee={
              assignee && (
                <>
                  {assignee.kind === "agent" ? (
                    <AgentSign name={assignee.name} small hiddenWord />
                  ) : (
                    <PersonSign name={assignee.name} small />
                  )}
                  {assigneeWords(ticket)}
                </>
              )
            }
            menu={
              !readOnly &&
              at && (
                <MoveMenu
                  card={name}
                  groups={choices(columns, at)}
                  onOpenChange={(open) => {
                    const here = latest.current.positions.get(id);
                    props.setMenu(open && here ? { id, ...here } : undefined);
                  }}
                  onMove={(choice) => {
                    const { positions, drop, columns } = latest.current;
                    const here = positions.get(id);
                    if (here) drop(id, spotOf(columns, id, here, choice));
                  }}
                />
              )
            }
            marks={
              (mark || away || notice || ticket.blocked || ticket.labelIds) && (
                <>
                  {mark}
                  {away && <span className="quiet">{away}</span>}
                  {notice && (
                    <span role={speech.move === id ? undefined : "status"}>
                      {notice}
                    </span>
                  )}
                  {ticket.blocked && <Blocked />}
                  <LabelTags
                    ticket={ticket}
                    labels={props.labels}
                    short={mark || away ? "marked" : true}
                  />
                </>
              )
            }
            state={state}
            problem={problem}
            data-ticket={id}
            tabIndex={isTabStop ? 0 : -1}
            aria-describedby="board-keys"
            onFocus={() => setCurrent(id)}
            onKeyDown={(event) => latest.current.onKeyDown(event, id)}
            onPointerDown={() => {
              const here = latest.current.positions.get(id);
              if (here && !readOnly) props.setPressed({ id, ...here });
            }}
            {...(!readOnly && dragging.card(id, `${name} ${title}`))}
          />
        )}
      />
    );
  }

  /** The button above the board. New work starts in the same column as from the list. */
  function create() {
    const status = "todo";
    flushSync(() => {
      setColumn(status);
      toggleAdding(status, true);
    });
    const column = document
      .getElementById(`board-add-${status}`)
      ?.closest(".w-column");
    column?.querySelector<HTMLElement>(".board-add input")?.focus(); // also if it was open already
  }

  return (
    <>
      <div className="ticket-tools">
        {!readOnly && (
          <Button kind="main" {...hint("create")} onClick={create}>
            Create ticket
          </Button>
        )}
        {props.filters}
        {props.hidden && (
          <span className="ticket-filters-count" role="status">
            {props.hidden}
          </span>
        )}
      </div>
      <div className="board-cards" ref={page} {...dragging.board}>
        <div className="board-chooser">
          <ChoiceField
            label="Column"
            value={column}
            onChange={(event) => setColumn(event.target.value as Status)}
          >
            {statuses.map((status) => (
              <option key={status} value={status}>
                {statusWords[status]} ({columns[status].length})
              </option>
            ))}
          </ChoiceField>
        </div>
        <p className="board-said" aria-live="assertive">
          {said}
        </p>
        <p className="w-hidden-text" id="board-keys">
          {readOnly
            ? "Use the arrows to move between tickets. Enter opens a ticket."
            : "Use the arrows to move between tickets. Enter opens a ticket. Space picks it up."}
        </p>
        <Board name={`Board of ${nameInList(project.name)}`}>
          {statuses.map((status) => {
            const cards = visible[status];
            const more = all[status].length - cards.length;
            const word = statusWords[status];
            const line = landing?.status === status ? landing.index : -1;
            const others = cards.filter((one) => one.id !== drag?.id);
            const tabStop = cards.some((one) => one.id === current)
              ? current
              : cards[0]?.id;
            const isAdding = adding.has(status) && !readOnly;
            return (
              <BoardColumn
                level={2}
                key={status}
                name={word}
                count={all[status].length}
                shown={status === column}
                target={line >= 0}
                action={
                  !readOnly && (
                    <Button
                      kind="quiet"
                      aria-expanded={isAdding}
                      onClick={() => toggleAdding(status, !isAdding)}
                      id={`board-add-${status}`}
                    >
                      Add
                      <span className="w-hidden-text"> a ticket to {word}</span>
                    </Button>
                  )
                }
                older={
                  more > 0 ? (
                    <Button
                      onClick={() => {
                        setLimits({
                          ...limits,
                          [status]: cards.length + ticketsAtOnce,
                        });
                        focus(all[status][cards.length]?.id ?? "");
                      }}
                    >
                      Show more
                      <span className="w-hidden-text"> of {word}</span>
                    </Button>
                  ) : (
                    !!props.older?.[status] && (
                      <OlderTickets
                        more={props.moreTickets}
                        column={word}
                        onShow={() => {
                          // This button goes away, so the focus goes to what stands above it.
                          const last = cards.at(-1)?.id;
                          if (last) focus(last);
                          else
                            document
                              .getElementById(`board-add-${status}`)
                              ?.focus();
                        }}
                      />
                    )
                  )
                }
              >
                {(isAdding || cards.length > 0 || line >= 0) && (
                  <>
                    {isAdding && (
                      <li>
                        <AddTicket
                          name={columnForm(project.id, status)}
                          column={word}
                          forms={forms}
                          onCreated={(ticket) => {
                            props.show(ticket, true);
                            setSaid(
                              `${nameOf(project, ticket)} was added to ${word}.`,
                            );
                          }}
                          onClose={() => {
                            toggleAdding(status, false);
                            document
                              .getElementById(`board-add-${status}`)
                              ?.focus();
                          }}
                        />
                      </li>
                    )}
                    {cards.map((ticket) => (
                      <Fragment key={ticket.id}>
                        {line >= 0 && others[line] === ticket && <DropLine />}
                        {card(ticket, ticket.id === tabStop)}
                      </Fragment>
                    ))}
                    {line >= 0 && line === others.length && <DropLine />}
                  </>
                )}
              </BoardColumn>
            );
          })}
        </Board>
      </div>
    </>
  );
}

const CardDrawing = memo(
  ({ draw }: { content: string; details: string; draw: () => ReactNode }) =>
    draw(),
  (before, after) =>
    before.content === after.content && before.details === after.details,
);

/** What the Move menu of a card offers. */
function choices(columns: Columns, at: CardPosition) {
  const isFirst = at.index === 0;
  const isLast = at.index === columns[at.status].length - 1;
  return [
    {
      name: "To another column",
      choices: statuses
        .filter((status) => status !== at.status)
        .map((status) => ({ id: status, name: statusWords[status] })),
    },
    {
      name: "In this column",
      choices: [
        { id: "top", name: "To the top", disabled: isFirst },
        { id: "up", name: "Up", disabled: isFirst },
        { id: "down", name: "Down", disabled: isLast },
        { id: "bottom", name: "To the bottom", disabled: isLast },
      ],
    },
  ];
}

function spotOf(
  columns: Columns,
  id: string,
  at: CardPosition,
  choice: string,
): Spot {
  const index = { top: 0, up: -1, down: 1, bottom: Infinity }[choice];
  if (index === undefined) return { status: choice as Status, place: {} }; // a new column starts at its top
  const isStep = choice === "up" || choice === "down";
  return spotAt(columns, id, at.status, isStep ? at.index + index : index);
}
