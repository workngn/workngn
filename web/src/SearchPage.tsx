import {
  Fragment,
  type Ref,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { flushSync } from "react-dom";
import { Link, useLocation, useNavigate } from "react-router";
import type { Channel } from "./channels";
import {
  AgentSign,
  Button,
  Card,
  ChoiceField,
  EmptyState,
  Field,
  InboxList,
  InboxRow,
  ListRow,
  Note,
  PersonSign,
  SendButton,
} from "./design";
import { type Conversation, type Direct, freshState, namesOf } from "./direct";
import { limitInput } from "./excess";
import { focusOn, neighborOf } from "./focus";
import { fileNames } from "./inbox";
import type { Live } from "./live";
import type { MemberList, Members, Person } from "./members";
import { CantShow } from "./NotLoaded";
import { skipToPage } from "./newPage";
import type { Project } from "./projects";
import { Sign } from "./QuickSwitcher";
import { findPlaces, type Jump, lastPlaces, placesOf } from "./quickSwitch";
import { RowLink } from "./RowLink";
import { type Owner, remembered } from "./remembered";
import { formSave } from "./SaveFeedback";
import {
  addFound,
  addTickets,
  aroundMatch,
  createSearch,
  daysReversed,
  emptyTitle,
  excerpt,
  type Found,
  filterSentence,
  isEmpty,
  type MessageSearch,
  markMatches,
  mergeFound,
  mergeTickets,
  mostSigns,
  onlySigns,
  type Piece,
  readSearch,
  refreshMessages,
  type Search,
  type SearchView,
  type TicketsView,
  updateFound,
} from "./search";
import { sentWhen } from "./sentWhen";
import { hint } from "./shortcuts";
import { FilterControls } from "./TicketFilters";
import { addressOf, nameOf, StatusLabel } from "./TicketPages";
import type { Ticket } from "./tickets";
import { titleOf } from "./ticketWords";
import { useAnswer } from "./useAnswer";
import { useLocalDay } from "./useCalendar";
import { useReturnToRow, useSavedList } from "./useListPlace";
import { useOpen } from "./useOpen";
import { WorkspaceTitle } from "./WorkspaceTitle";
import { personChoices } from "./whoToName";
import "./search.css";

/** The field at the top of the menu. It opens the page of the search. */
export function SearchField(props: Owner & { base: string }) {
  const [search, open] = useSearch(props);
  const [form] = useFields(search);
  return (
    <search>
      <form
        ref={form}
        className="side-search"
        onSubmit={(event) => {
          event.preventDefault();
          open(readForm(event.currentTarget));
        }}
      >
        <Field
          label="Search"
          {...hint("search")}
          type="search"
          name="words"
          enterKeyHint="search"
          autoComplete="off"
          onChange={({ currentTarget }) => limitInput(currentTarget, mostSigns)}
          defaultValue={search.words}
        />
      </form>
    </search>
  );
}

/**
 * The search of the open page, and what opens another one. Going back brings it back, and so does a
 * reload. The address and the state of the page only have an ID, because the browser keeps those in
 * its history, where the next person could read them.
 */
function useSearch({ base, accountId, workspaceId }: Owner & { base: string }) {
  const { state, pathname } = useLocation();
  const navigate = useNavigate();
  const id = state?.search;
  const search = useMemo<Search>(
    () => readSearch(remembered.page({ accountId, workspaceId }, id)),
    [accountId, workspaceId, id],
  );
  const open = (next: Search) =>
    navigate(`${base}/search`, {
      replace: pathname === `${base}/search` && next.words === search.words,
      state: { search: remembered.savePage({ accountId, workspaceId }, next) },
    });
  return [search, open] as const;
}

/**
 * Shows another search in the fields of a form, for example after going back. The fields stay the
 * same ones, so the keyboard keeps its place when somebody searches.
 */
function useFields(search: Search) {
  const form = useRef<HTMLFormElement>(null);
  const sent = useRef<Search>(undefined);
  useEffect(() => {
    // This form sent it, so its choices are there already. By now somebody may type the next day.
    const own = JSON.stringify(sent.current) === JSON.stringify(search);
    if (!own) sent.current = undefined;
    for (const [name, value] of Object.entries(search)) {
      if (own && name !== "words") continue;
      const field = form.current?.elements.namedItem(name);
      if (
        field instanceof HTMLInputElement ||
        field instanceof HTMLSelectElement
      )
        field.value = value;
    }
  }, [search]);
  return [form, sent] as const;
}

function readForm(form: HTMLFormElement): Search {
  return readSearch(Object.fromEntries(new FormData(form)));
}

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  workspaceId: string;
  accountId: string;
  channels: Channel[];
  conversations: Conversation[];
  members: Members;
  direct: Direct;
  projects: Project[];
  live: Live;
  onSessionEnded: () => void;
};

const isMemberProblem = (result: MemberList) => !result.ok;

/** Finds tickets and messages by words, person, channel and date, and places by their names. */
export function SearchPage(props: Props) {
  const { workspaceId, accountId, channels, conversations } = props;
  const { onSessionEnded } = props;
  const [search, open] = useSearch(props);
  const { key } = useLocation();
  const [form, sent] = useFields(search);
  const first = useRef<HTMLSelectElement>(null);
  // A date may be complete before the person leaves the field.
  const [draft, setDraft] = useState<{ key: string; fields: Search }>();
  if (draft && draft.key !== key) setDraft(undefined);
  // What was typed while the last choice was still on its way counts for the new one.
  // biome-ignore lint/correctness/useExhaustiveDependencies: only after another search
  useEffect(() => {
    if (sent.current && form.current)
      setDraft({ key, fields: readForm(form.current) });
  }, [key, search]);
  const fields = draft?.key === key ? draft.fields : search;
  const count = [
    fields.person,
    fields.channel,
    fields.from,
    fields.until,
  ].filter(Boolean).length;
  const reversed = daysReversed(fields);
  function submit(node: HTMLFormElement) {
    const next = readForm(node);
    setDraft({ key, fields: next });
    if (!node.checkValidity() || daysReversed(next)) return;
    sent.current = next;
    open(next);
  }
  function clear() {
    sent.current = undefined;
    if (form.current) open(readSearch({ words: readForm(form.current).words }));
  }
  const [people, , reloadPeople] = useAnswer<MemberList>(
    props.members.list,
    isMemberProblem,
  );
  const { live } = props;
  useEffect(
    () =>
      live.subscribe(({ kind }) => {
        if (kind === "members" || kind === "reload") reloadPeople();
      }),
    [live, reloadPeople],
  );
  const api = useMemo(
    () =>
      createSearch(
        window.location.origin,
        workspaceId,
        accountId,
        onSessionEnded,
      ),
    [workspaceId, accountId, onSessionEnded],
  );
  const places = [
    ...channels.map(({ id, name }) => ({ id, name: `#${name}` })),
    ...conversations.map((one) => ({ id: one.id, name: namesOf(one) })),
  ];
  return (
    <div className="stack">
      <WorkspaceTitle>Search</WorkspaceTitle>
      <h1>Search</h1>
      <form
        ref={form}
        className="search-form"
        onSubmit={(event) => {
          event.preventDefault();
          submit(event.currentTarget);
        }}
      >
        <Field
          label="Words"
          hint="Whole words or their beginnings, and all of them must fit. Or a ticket's number, such as APP-12."
          type="search"
          name="words"
          enterKeyHint="search"
          autoComplete="off"
          onChange={({ currentTarget }) => limitInput(currentTarget, mostSigns)}
          defaultValue={search.words}
        />
        <div className="search-more">
          <FilterControls
            first={first}
            count={count}
            className="search-more"
            onClear={clear}
          >
            <Choice
              ref={first}
              label="Written by"
              name="person"
              all="Anyone"
              chosen={fields.person}
              choices={people?.ok ? personChoices(people.members) : []}
            />
            <Choice
              label="Where"
              name="channel"
              all="Everywhere"
              chosen={fields.channel}
              choices={places}
            />
            {(["from", "until"] as const).map((name) => (
              <Field
                key={name}
                label={name === "from" ? "First day" : "Last day"}
                type="date"
                name={name}
                defaultValue={fields[name]}
                problem={
                  name === "until" && reversed
                    ? "First day must be on or before Last day."
                    : undefined
                }
                onChange={({ currentTarget }) => {
                  if (currentTarget.form)
                    setDraft({ key, fields: readForm(currentTarget.form) });
                }}
                onBlur={({ currentTarget }) => {
                  if (
                    currentTarget.form &&
                    currentTarget.value !== search[name]
                  )
                    submit(currentTarget.form);
                }}
                onKeyDown={(event) => {
                  if (event.key === "Enter" && event.currentTarget.form) {
                    event.preventDefault();
                    submit(event.currentTarget.form);
                  }
                }}
              />
            ))}
          </FilterControls>
        </div>
        <Button kind="main" type="submit">
          Search
        </Button>
      </form>
      {!isEmpty(search) && !daysReversed(search) && (
        <Results
          key={key}
          {...props}
          reversed={reversed}
          filters={filterSentence(
            search,
            people?.ok ? people.members : [],
            places,
          )}
          onClear={() => {
            clear();
            form.current?.querySelector("input")?.focus();
          }}
          api={api}
          search={search}
          people={people && (people.ok ? people.members : [])}
        />
      )}
    </div>
  );
}

function Choice(props: {
  ref?: Ref<HTMLSelectElement>;
  label: string;
  name: string;
  all: string;
  chosen: string;
  choices: { id: string; name: string; note?: string }[];
}) {
  const { chosen, choices } = props;
  // The list may still be loading, or no longer have what the address says.
  const known = !chosen || choices.some(({ id }) => id === chosen);
  return (
    <ChoiceField
      ref={props.ref}
      label={props.label}
      name={props.name}
      value={chosen}
      onChange={(event) => event.currentTarget.form?.requestSubmit()}
    >
      <option value="">{props.all}</option>
      {!known && (
        <option key={chosen} value={chosen}>
          Not in this list
        </option>
      )}
      {choices.map(({ id, name, note }) => (
        <option key={id} value={id}>
          {[name, note].filter(Boolean).join(", ")}
        </option>
      ))}
    </ChoiceField>
  );
}

const isProblem = (view: SearchView | TicketsView) => !view.ok;

type ResultProps = Props & { api: MessageSearch; search: Search };

/** Groups, because places, tickets and messages look different. It waits for all, so nothing moves later. */
function Results(
  props: ResultProps & {
    people: Person[] | undefined;
    reversed: boolean;
    filters: string;
    onClear: () => void;
  },
) {
  const { api, search, live } = props;
  const [place, keep] = useSavedList(props);
  const messageCountToLoad = useRef(place?.messages);
  const ticketCountToLoad = useRef(place?.tickets);
  const find = useCallback(
    () => api.find(search, undefined, messageCountToLoad.current),
    [api, search],
  );
  const findTickets = useCallback(
    () => api.findTickets(search, undefined, ticketCountToLoad.current),
    [api, search],
  );
  const [found, change, reload] = useAnswer(
    find,
    isProblem,
    search.words ? undefined : mergeFound,
  );
  useEffect(() => {
    // An edit can change which rows belong on any of the pages already open.
    if (found?.ok)
      messageCountToLoad.current = search.words
        ? found.results.length
        : undefined;
  }, [found, search.words]);
  const [tickets, changeTickets, reloadTickets] = useAnswer(
    findTickets,
    isProblem,
    mergeTickets,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        const everything = news.kind === "reload" || news.kind === "channels";
        // Any row may belong to a channel that the person has lost, so all pages are asked for again.
        if ((everything || news.kind === "members") && found?.ok)
          messageCountToLoad.current = found.results.length;
        if (everything && tickets?.ok)
          ticketCountToLoad.current = tickets.tickets.length;
        if (everything || refreshMessages(search, news, found)) reload();
        if (everything || news.kind === "tickets") reloadTickets();
        if (news.kind === "deleted") leaveResult(news.messageId);
        if (news.kind === "changed" || news.kind === "deleted")
          change((old) => old && updateFound(old, news));
      }),
    [live, reload, reloadTickets, change, search, found, tickets],
  );
  useEffect(() => {
    if (tickets?.ok) ticketCountToLoad.current = undefined;
  }, [tickets]);
  const { people } = props;
  const ready = found && tickets && people;
  useReturnToRow(place, !!ready);
  // A place has no writer and no day. Everything here came from the server for this person.
  const { words, ...others } = search;
  const [last] = useState(() =>
    lastPlaces.of(props.accountId, props.workspaceId),
  );
  if (props.reversed) return null;
  const places =
    people && Object.values(others).every((text) => text === "")
      ? findPlaces(placesOf({ ...props, people, workspaces: [] }), words, last)
      : [];
  const placeCount = countOf(places, false, "place");
  const ticketCount =
    tickets?.ok && countOf(tickets.tickets, tickets.earlier, "ticket");
  const messageCount =
    found?.ok && countOf(found.results, found.earlier, "message");
  const empty =
    found?.ok && tickets?.ok && !placeCount && !ticketCount && !messageCount;
  function jump(id: string) {
    const heading = document.getElementById(id);
    focusOn(heading);
    heading?.scrollIntoView({ block: "start" });
  }
  return (
    <section
      aria-label="Results"
      className="search-results"
      onClickCapture={keep({
        messages: found?.ok ? found.results.length : 0,
        tickets: tickets?.ok ? tickets.tickets.length : 0,
      })}
    >
      <p role="status" className="quiet">
        {ready && empty ? (
          <span className="w-hidden-text">{emptyTitle(words)}</span>
        ) : ready ? (
          ticketCount && messageCount ? (
            <>
              {placeCount && `${placeCount}, `}
              <Button kind="quiet" onClick={() => jump("search-tickets")}>
                {ticketCount}
              </Button>{" "}
              <Button kind="quiet" onClick={() => jump("search-messages")}>
                {messageCount}
              </Button>
            </>
          ) : (
            [placeCount, ticketCount, messageCount].filter(Boolean).join(", ")
          )
        ) : (
          "Searching…"
        )}
      </p>
      {ready && (
        <>
          <PlaceGroup {...props} places={places} />
          <TicketGroup
            {...props}
            view={tickets}
            onEarlier={(page) =>
              changeTickets((old) => (old ? addTickets(old, page) : page))
            }
          />
          <MessageGroup
            {...props}
            view={found}
            onEarlier={(page) =>
              change((old) => (old ? addFound(old, page) : page))
            }
          />
          {empty && (
            <EmptyState
              title={emptyTitle(words)}
              level={2}
              align="left"
              action={
                props.filters &&
                !onlySigns(words) && (
                  <Button onClick={props.onClear}>
                    Search without filters
                  </Button>
                )
              }
            >
              {onlySigns(words)
                ? "The search looks for words, and ignores other signs."
                : props.filters ||
                  "Try fewer words, only the beginning of a word, or more days. You only find what you can see."}
            </EmptyState>
          )}
        </>
      )}
    </section>
  );
}

/** The keyboard may be on the link or on the row after "Show earlier". */
function leaveResult(id: string) {
  const row = document.activeElement?.closest(".w-inbox-row");
  const link = row?.querySelector<HTMLAnchorElement>("[data-result-id]");
  if (!link || link.dataset.resultId !== id) return;
  const links = row
    ?.closest("ul")
    ?.querySelectorAll<HTMLAnchorElement>("[data-result-id]");
  const next = neighborOf([...(links ?? [])], link);
  if (next) next.focus({ preventScroll: true });
  else skipToPage();
}

/** Such as "3 messages", or nothing if there are none. */
function countOf(list: unknown[], earlier: boolean, one: string) {
  if (list.length === 0) return "";
  const newest = earlier ? " newest" : "";
  return `${list.length}${newest} ${one}${list.length === 1 ? "" : "s"}`;
}

/** Channels, projects and people whose name fits, as in "Jump to…". */
function PlaceGroup(props: Props & { places: Jump[] }) {
  const { base, direct, places } = props;
  const navigate = useNavigate();
  const [problem, setProblem] = useState("");
  const open = useOpen();
  const [starting, setStarting] = useState(false);
  if (places.length === 0) return null;
  /** Nobody else sees the conversation before its first message. */
  async function start(person: string) {
    if (starting) return;
    setStarting(true);
    setProblem("");
    const result = await direct.start([person]);
    if (!open.current) return;
    setStarting(false);
    if (!result.ok) return setProblem(result.message);
    const { conversation } = result;
    navigate(`${base}/c/${conversation.id}`, {
      state: freshState(
        { accountId: props.accountId, workspaceId: props.workspaceId },
        conversation,
      ),
    });
  }
  return (
    <div className="search-group">
      <h2>Channels, projects and people</h2>
      <Card>
        <ul aria-label="Places">
          {places.map((place) => {
            const { key, name, note, to, start: person } = place;
            const inside = (
              <>
                <Sign place={place} />
                <span className="search-place">{name}</span>
              </>
            );
            return (
              <li key={key}>
                {to ? (
                  <ListRow href={to} link={RowLink} end={note}>
                    {inside}
                  </ListRow>
                ) : (
                  <button
                    type="button"
                    className="w-row"
                    aria-disabled={starting}
                    onClick={() => person && start(person)}
                  >
                    {inside}
                    <span className="w-row-end">{note}</span>
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      </Card>
      {formSave(starting).status}
      {problem && <Note kind="problem">{problem}</Note>}
    </div>
  );
}

function TicketGroup(
  props: ResultProps & {
    view: TicketsView;
    onEarlier: (page: Extract<TicketsView, { ok: true }>) => void;
  },
) {
  const { view, api, search } = props;
  if (!view.ok)
    return (
      <CantShow title="Tickets can't be searched" message={view.message} />
    );
  if (view.tickets.length === 0) return null;
  return (
    <div className="search-group">
      <h2 id="search-tickets">Tickets</h2>
      <Card>
        <ul aria-label="Tickets">
          {view.tickets.map((ticket) => (
            <TicketRow key={ticket.id} {...props} ticket={ticket} />
          ))}
        </ul>
      </Card>
      {view.earlier && (
        <Earlier
          name="Show more tickets"
          send={() => api.findTickets(search, view.tickets.at(-1)?.id)}
          onDone={props.onEarlier}
        />
      )}
    </div>
  );
}

function TicketRow(props: Props & { ticket: Ticket; search: Search }) {
  const { ticket, search, base } = props;
  const project = props.projects.find(({ id }) => id === ticket.projectId);
  const around = aroundMatch(ticket.description ?? "", search.words);
  return (
    <li data-list-row={ticket.id}>
      <ListRow
        href={addressOf(base, ticket)}
        link={RowLink}
        end={<StatusLabel status={ticket.status} />}
      >
        <span className="search-ticket">
          <span>
            {project && (
              <span className="ticket-number">{nameOf(project, ticket)}</span>
            )}{" "}
            <bdi>
              <Marked pieces={markMatches(titleOf(ticket), search.words)} />
            </bdi>
          </span>
          {around.length > 0 && (
            <span className="quiet">
              <Marked pieces={around} />
            </span>
          )}
        </span>
      </ListRow>
    </li>
  );
}

function MessageGroup(
  props: ResultProps & {
    view: SearchView;
    onEarlier: (page: Extract<SearchView, { ok: true }>) => void;
  },
) {
  const { view, api, search } = props;
  if (!view.ok)
    return (
      <CantShow title="Messages can't be searched" message={view.message} />
    );
  if (view.results.length === 0) return null;
  return (
    <div className="search-group">
      <h2 id="search-messages">Messages</h2>
      <InboxList name="Messages">
        {view.results.map((one) => (
          <Row key={one.message.id} {...props} found={one} />
        ))}
      </InboxList>
      {view.earlier && (
        <Earlier
          name="Show earlier"
          send={() => api.find(search, view.results.at(-1)?.message.number)}
          onDone={props.onEarlier}
        />
      )}
    </div>
  );
}

/** A text in which the words of the search stand out. */
function Marked({ pieces }: { pieces: Piece[] }) {
  return pieces.map(({ text, match }, place) => (
    // biome-ignore lint/suspicious/noArrayIndexKey: the pieces never move
    <Fragment key={place}>{match ? <strong>{text}</strong> : text}</Fragment>
  ));
}

function Row(props: Props & { found: Found; search: Search }) {
  useLocalDay();
  const { message, channelId } = props.found;
  const { answer, author, sentAt } = message;
  // An answer is kept under the name of the person who asked, but the agent wrote it.
  const name = answer?.agent.name ?? author.name;
  const isMine = !answer && author.id === props.accountId;
  const thread = message.threadId ?? message.id;
  const pieces = excerpt(message, props.search.words);
  return (
    <InboxRow
      sign={
        answer || message.byAgent ? (
          <AgentSign name={name} />
        ) : (
          <PersonSign name={name} />
        )
      }
      who={isMine ? "You" : name}
      what={message.threadId ? "replied in a thread" : "wrote"}
      where={whereIs(channelId, props.channels, props.conversations)}
      when={<time dateTime={sentAt}>{sentWhen(new Date(sentAt))}</time>}
      action={
        <Link
          data-list-row={message.id}
          data-result-id={message.id}
          className="w-button w-button-quiet"
          to={`${props.base}/c/${channelId}/t/${thread}`}
          state={{ goTo: message.id }}
        >
          <span>
            Open message
            <span className="w-hidden-text"> from {name}</span>
          </span>
        </Link>
      }
    >
      {pieces.length > 0 && (
        <p className="search-text">
          <Marked pieces={pieces} />
        </p>
      )}
      {(message.files ?? []).length > 0 && (
        <p className="search-text">{fileNames(message)}</p>
      )}
    </InboxRow>
  );
}

function whereIs(
  channelId: string,
  channels: Channel[],
  conversations: Conversation[],
): string {
  const channel = channels.find(({ id }) => id === channelId);
  if (channel) return `#${channel.name}`;
  const direct = conversations.find(({ id }) => id === channelId);
  if (!direct) return "a direct message";
  return direct.people.length > 1
    ? `your group with ${namesOf(direct)}`
    : `your conversation with ${namesOf(direct)}`;
}

/** Loads the results below. */
function Earlier<Page extends { ok: true }>(props: {
  name: string;
  send: () => Promise<Page | { ok: false; message: string }>;
  onDone: (page: Page) => void;
}) {
  const place = useRef<HTMLDivElement>(null);
  return (
    <div ref={place}>
      <SendButton
        send={props.send}
        onDone={(page) => {
          // The keyboard goes on with the first result that was added, because this may go away.
          const above =
            place.current?.parentElement?.querySelector("ul > :last-child");
          flushSync(() => props.onDone(page));
          const next = above?.nextElementSibling;
          if (next instanceof HTMLElement) focusOn(next);
        }}
      >
        {props.name}
      </SendButton>
    </div>
  );
}
