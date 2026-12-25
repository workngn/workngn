import {
  type FormEvent,
  Fragment,
  useCallback,
  useEffect,
  useMemo,
  useRef,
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
  PersonSign,
  SendButton,
} from "./design";
import { type Conversation, namesOf } from "./direct";
import { focusOn } from "./focus";
import { when } from "./InboxPage";
import { fileNames } from "./inbox";
import type { Live } from "./live";
import type { MemberList, Members } from "./members";
import { CantShow } from "./NotLoaded";
import type { Project } from "./projects";
import { RowLink } from "./RowLink";
import {
  addFound,
  addTickets,
  aroundMatch,
  createSearch,
  excerpt,
  type Found,
  isEmpty,
  type MessageSearch,
  markMatches,
  mergeFound,
  mergeTickets,
  mostSigns,
  type Piece,
  readSearch,
  type Search,
  type SearchView,
  type TicketsView,
  updateFound,
} from "./search";
import { addressOf, nameOf, StatusLabel } from "./TicketPages";
import type { Ticket } from "./tickets";
import { titleOf } from "./ticketWords";
import { useAnswer } from "./useAnswer";
import "./search.css";

/** The field at the top of the menu. It opens the page of the search. */
export function SearchField({ base }: { base: string }) {
  const navigate = useNavigate();
  const search = useSearch();
  const form = useFields(search);
  return (
    <search>
      <form
        ref={form}
        className="side-search"
        onSubmit={(event) => {
          event.preventDefault();
          navigate(`${base}/search`, { state: { search: readForm(event) } });
        }}
      >
        <Field
          label="Search"
          type="search"
          name="words"
          enterKeyHint="search"
          autoComplete="off"
          maxLength={mostSigns}
          defaultValue={search.words}
        />
      </form>
    </search>
  );
}

/**
 * The search of the open page. The browser keeps it with the page, so going back brings it back. It
 * isn't in the address, because that stays in the browser's history for others to read.
 */
function useSearch(): Search {
  const { state } = useLocation();
  return useMemo(() => readSearch(state?.search), [state]);
}

/**
 * Shows another search in the fields of a form, for example after going back. The fields stay the
 * same ones, so the keyboard keeps its place when somebody searches.
 */
function useFields(search: Search) {
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => {
    for (const [name, value] of Object.entries(search)) {
      const field = form.current?.elements.namedItem(name);
      if (
        field instanceof HTMLInputElement ||
        field instanceof HTMLSelectElement
      )
        field.value = value;
    }
  }, [search]);
  return form;
}

function readForm(event: FormEvent<HTMLFormElement>): Search {
  return readSearch(Object.fromEntries(new FormData(event.currentTarget)));
}

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  workspaceId: string;
  accountId: string;
  channels: Channel[];
  conversations: Conversation[];
  members: Members;
  projects: Project[];
  live: Live;
  onSessionEnded: () => void;
};

const isMemberProblem = (result: MemberList) => !result.ok;

/** Finds tickets and messages by words, person, channel and date. */
export function SearchPage(props: Props) {
  const { base, workspaceId, accountId, channels, conversations } = props;
  const { onSessionEnded } = props;
  const search = useSearch();
  const form = useFields(search);
  const navigate = useNavigate();
  const [people] = useAnswer<MemberList>(props.members.list, isMemberProblem);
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
      <title>Search – Workngn</title>
      <h1>Search</h1>
      <form
        ref={form}
        className="search-form"
        onSubmit={(event) => {
          event.preventDefault();
          navigate(`${base}/search`, { state: { search: readForm(event) } });
        }}
      >
        <Field
          label="Words"
          hint="Whole words or their beginnings, and all of them must fit. Or a ticket's number, such as APP-12."
          type="search"
          name="words"
          enterKeyHint="search"
          autoComplete="off"
          maxLength={mostSigns}
          defaultValue={search.words}
        />
        <div className="search-more">
          <Choice
            label="Written by"
            name="person"
            all="Anyone"
            chosen={search.person}
            choices={people?.ok ? people.members : []}
          />
          <Choice
            label="Where"
            name="channel"
            all="Everywhere"
            chosen={search.channel}
            choices={places}
          />
          <Field
            label="First day"
            type="date"
            name="from"
            defaultValue={search.from}
          />
          <Field
            label="Last day"
            type="date"
            name="until"
            defaultValue={search.until}
          />
        </div>
        <Button kind="main" type="submit">
          Search
        </Button>
      </form>
      {!isEmpty(search) && (
        <Results
          key={JSON.stringify(search)}
          {...props}
          api={api}
          search={search}
        />
      )}
    </div>
  );
}

function Choice(props: {
  label: string;
  name: string;
  all: string;
  chosen: string;
  choices: { id: string; name: string }[];
}) {
  const { chosen, choices } = props;
  // The list may still be loading, or no longer have what the address says.
  const known = !chosen || choices.some(({ id }) => id === chosen);
  const field = useRef<HTMLSelectElement>(null);
  // Once it has arrived, the option is another one, and the browser forgets what was chosen.
  useEffect(() => {
    if (known && chosen && field.current) field.current.value = chosen;
  }, [known, chosen]);
  return (
    <ChoiceField
      ref={field}
      label={props.label}
      name={props.name}
      defaultValue={chosen}
    >
      <option value="">{props.all}</option>
      {!known && (
        <option key={chosen} value={chosen}>
          Not in this list
        </option>
      )}
      {choices.map(({ id, name }) => (
        <option key={id} value={id}>
          {name}
        </option>
      ))}
    </ChoiceField>
  );
}

const isProblem = (view: SearchView | TicketsView) => !view.ok;

type ResultProps = Props & { api: MessageSearch; search: Search };

/** Two groups, because tickets and messages look different. It waits for both, so nothing moves later. */
function Results(props: ResultProps) {
  const { api, search, live } = props;
  const find = useCallback(() => api.find(search), [api, search]);
  const findTickets = useCallback(() => api.findTickets(search), [api, search]);
  const [found, change, reload] = useAnswer(find, isProblem, mergeFound);
  const [tickets, changeTickets, reloadTickets] = useAnswer(
    findTickets,
    isProblem,
    mergeTickets,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        const everything = news.kind === "reload" || news.kind === "channels";
        if (everything) reload();
        if (everything || news.kind === "tickets") reloadTickets();
        if (news.kind === "changed" || news.kind === "deleted")
          change((old) => old && updateFound(old, news));
      }),
    [live, reload, reloadTickets, change],
  );
  const ready = found && tickets;
  const counts = [
    tickets?.ok && countOf(tickets.tickets, tickets.earlier, "ticket"),
    found?.ok && countOf(found.results, found.earlier, "message"),
  ].filter(Boolean);
  const empty = found?.ok && tickets?.ok && counts.length === 0;
  return (
    <section aria-label="Results" className="search-results">
      <p role="status" className="quiet">
        {empty ? (
          <span className="w-hidden-text">Nothing fits</span>
        ) : ready ? (
          counts.join(", ")
        ) : (
          "Searching…"
        )}
      </p>
      {ready && (
        <>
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
            <EmptyState title="Nothing fits" level={2} align="left">
              Try fewer words, only the beginning of a word, or more days. You
              only find what you can see.
            </EmptyState>
          )}
        </>
      )}
    </section>
  );
}

/** Such as "3 messages", or nothing if there are none. */
function countOf(list: unknown[], earlier: boolean, one: string) {
  if (list.length === 0) return "";
  const newest = earlier ? " newest" : "";
  return `${list.length}${newest} ${one}${list.length === 1 ? "" : "s"}`;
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
      <h2>Tickets</h2>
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
    <li>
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
            <Marked pieces={markMatches(titleOf(ticket), search.words)} />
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
      <h2>Messages</h2>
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
  const { message, channelId } = props.found;
  const { author, sentAt } = message;
  const thread = message.threadId ?? message.id;
  const pieces = excerpt(message, props.search.words);
  return (
    <InboxRow
      sign={
        message.byAgent ? (
          <AgentSign name={author.name} />
        ) : (
          <PersonSign name={author.name} />
        )
      }
      who={author.id === props.accountId ? "You" : author.name}
      what={message.threadId ? "replied in a thread" : "wrote"}
      where={whereIs(channelId, props.channels, props.conversations)}
      when={<time dateTime={sentAt}>{when(new Date(sentAt), new Date())}</time>}
      action={
        <Link
          className="w-button w-button-quiet"
          to={`${props.base}/c/${channelId}/t/${thread}`}
          state={{ goTo: message.id }}
        >
          <span>
            Open message
            <span className="w-hidden-text"> from {author.name}</span>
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
