import { type KeyboardEvent, useRef, useState } from "react";
import { Link } from "react-router";
import { ConversationSign } from "./DirectLinks";
import {
  Button,
  Card,
  ChoiceField,
  EmptyState,
  FindRows,
  Note,
  PersonSign,
  Scene,
} from "./design";
import {
  type Conversation,
  type Direct,
  directName,
  freshState,
  namesOf,
} from "./direct";
import { conversationDay, directMatches, rowOrder } from "./directList";
import { KeepListRow } from "./KeepListRow";
import { localFormat } from "./localTime";
import type { Person } from "./members";
import { NotSent, useUnsentPlaces } from "./NotSent";
import type { Outbox } from "./outbox";
import type { Somebody } from "./people";
import type { Owner } from "./remembered";
import type { UnreadPlace } from "./unread";
import { useLocalDay } from "./useCalendar";
import { useReturnToRow, useSavedList } from "./useListPlace";
import { useSubmit } from "./useSubmit";
import { personNotes } from "./whoToName";

export type DirectListProps = Owner & {
  base: string;
  owner: boolean;
  api: Direct;
  places: UnreadPlace[];
  outbox: Outbox;
  writeToPerson: (to: string, state: object) => void;
  conversations: Conversation[] | undefined;
  members: Somebody[];
  ready: boolean;
};

function LastMessage({ lastAt, now }: { lastAt: string; now: Date }) {
  const at = new Date(lastAt);
  if (Number.isNaN(at.getTime())) return null;
  const full = localFormat("conversation").format(at);
  return (
    <time dateTime={lastAt} title={full} className="quiet">
      <span aria-hidden="true">{conversationDay(at, now)}</span>
      <span className="for-readers">{full}</span>
    </time>
  );
}

function StartRow({
  person,
  note,
  start,
  index,
  open,
}: {
  person: Somebody;
  note: string | undefined;
  start: Direct["start"];
  index: number;
  open: (conversation: Conversation) => void;
}) {
  const { busy, problem, submit } = useSubmit(
    () => start([person.id]),
    ({ conversation }) => open(conversation),
  );
  return (
    <li data-index={index} data-list-row={`person-${person.id}`}>
      <form onSubmit={submit}>
        <Button data-start="" type="submit" kind="quiet" aria-disabled={busy}>
          <PersonSign name={person.name} small />
          <span>{directName(person.name, note)}</span>
        </Button>
        {busy && <span role="status">Opening conversation…</span>}
        {problem && (
          <Note kind="problem">{problem} Try again by choosing the name.</Note>
        )}
      </form>
    </li>
  );
}

// A person can become a conversation while the list is open.
const rowKey = ({ id, people }: Conversation) =>
  people.length === 1 ? `person-${people[0]?.id}` : id;

export function DirectList(props: DirectListProps) {
  const { conversations, members, places, outbox, base, owner, ready } = props;
  const [place, keep, save] = useSavedList(props);
  useReturnToRow(place, ready);
  const field = useRef<HTMLInputElement>(null);
  const [search, setSearch] = useState(place?.directSearch ?? "");
  const [choice, setChoice] = useState(place?.directChoice ?? "all");
  // On return take the latest order, but keep the rows that were just read.
  const [order, setOrder] = useState<string[]>();
  const kept = new Set(order ?? place?.keptNew);
  const unsent = useUnsentPlaces(outbox);
  useLocalDay();
  const now = new Date();
  const unread = new Set(places.map((place) => place.channelId));
  const noteFor = personNotes(
    members.filter((person): person is Person => "joinedAt" in person),
  );
  // Only offer a new conversation once we know which pairs already exist.
  const matches = directMatches(
    conversations ?? [],
    conversations ? members : [],
    search,
  );
  const fresh = matches.conversations.filter((row) => unread.has(row.id));
  const groups = matches.conversations.filter((row) => row.people.length > 1);
  const people = choice === "all" ? matches.people : [];
  const eligible =
    choice === "new"
      ? matches.conversations.filter(
          (row) => unread.has(row.id) || kept.has(row.id),
        )
      : choice === "groups"
        ? groups
        : matches.conversations;
  const rows = rowOrder(eligible, order ?? []);
  const ids = rows.map((row) => row.id);
  if (
    conversations &&
    (!order ||
      ids.length !== order.length ||
      ids.some((id, i) => order[i] !== id))
  )
    setOrder(ids);
  const count = rows.length + people.length;
  const depth = {
    directSearch: search,
    directChoice: choice,
    keptNew: choice === "new" ? ids : undefined,
  };

  function change(text: string, filter: string) {
    setSearch(text);
    setChoice(filter);
    setOrder([]);
  }

  function move(event: KeyboardEvent<HTMLDivElement>) {
    const target = event.target;
    if (
      !(target instanceof HTMLElement) ||
      target instanceof HTMLSelectElement ||
      event.altKey ||
      event.metaKey ||
      event.ctrlKey ||
      event.nativeEvent.isComposing
    )
      return;
    if (event.key === "Escape") {
      event.preventDefault();
      if (target === field.current) change("", choice);
      else field.current?.focus();
      return;
    }
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    const controls = [
      ...event.currentTarget.querySelectorAll<HTMLElement>(
        "[data-list-row] a, [data-start]",
      ),
    ];
    const index = controls.indexOf(target);
    if (index < 0 && target !== field.current) return;
    const next =
      event.key === "ArrowDown"
        ? controls[index + 1]
        : index === 0
          ? field.current
          : controls[index - 1];
    if (next) {
      event.preventDefault();
      next.focus();
    }
  }

  const show =
    !!conversations?.length ||
    members.length > 0 ||
    !!search ||
    choice !== "all";
  return (
    <div
      className="stack direct-list"
      onClickCapture={keep(depth)}
      onKeyDownCapture={move}
    >
      <KeepListRow items={rows} />
      {show && (
        <FindRows
          field={field}
          label="Find a person or conversation"
          value={search}
          onType={(text) => change(text, choice)}
          count={count}
          words={
            // Only a search also finds people without a conversation.
            search.trim()
              ? ["result", "results"]
              : ["conversation", "conversations"]
          }
          onClear={
            search || choice !== "all" ? () => change("", "all") : undefined
          }
        >
          <ChoiceField
            label="Show"
            value={choice}
            onChange={(event) => change(search, event.target.value)}
          >
            <option value="all">
              All ({matches.conversations.length + matches.people.length})
            </option>
            <option value="new">New ({fresh.length})</option>
            <option value="groups">Groups ({groups.length})</option>
          </ChoiceField>
        </FindRows>
      )}
      {ready &&
        !count &&
        (!search.trim() && choice === "all" ? (
          <EmptyState
            title="No conversations yet"
            level={2}
            align="left"
            picture={<Scene name="two-chairs" size="small" />}
            action={
              owner &&
              !members.length && (
                <Link className="w-button" to={`${base}/members`}>
                  Invite people
                </Link>
              )
            }
          >
            {members.length > 0
              ? "Write to one person or a small group."
              : "Nobody else is in this workspace yet. When someone joins, you can write to them here."}
          </EmptyState>
        ) : (
          owner &&
          search.trim() &&
          !matches.people.length &&
          !matches.conversations.length && (
            <p>To invite someone, open Members and choose Invite people.</p>
          )
        ))}
      {rows.length > 0 && (
        <section>
          <h2>Your conversations</h2>
          <Card>
            <ul className="rows">
              {rows.map((one, index) => (
                <li key={one.id} data-index={index} data-list-row={rowKey(one)}>
                  <Link to={`${base}/c/${one.id}`} className="direct-title">
                    <ConversationSign conversation={one} small />
                    <span className="direct-details">
                      {unread.has(one.id) ? (
                        <strong>{namesOf(one, noteFor)} New</strong>
                      ) : (
                        namesOf(one, noteFor)
                      )}
                      {unsent.has(one.id) && (
                        <>
                          {" "}
                          <NotSent />
                        </>
                      )}
                      {one.closed && <span className="quiet"> Closed</span>}
                    </span>
                    {one.lastAt && (
                      <LastMessage lastAt={one.lastAt} now={now} />
                    )}
                  </Link>
                </li>
              ))}
            </ul>
          </Card>
        </section>
      )}
      {people.length > 0 && (
        <section>
          <h2>Other people</h2>
          <Card>
            <ul className="rows">
              {people.map((person, index) => (
                <StartRow
                  key={person.id}
                  index={rows.length + index}
                  person={person}
                  note={noteFor(person)}
                  start={props.api.start}
                  open={(conversation) => {
                    save({
                      ...depth,
                      row: rowKey(conversation),
                      index: rows.length + index,
                    });
                    props.writeToPerson(
                      `${base}/c/${conversation.id}`,
                      freshState(props, conversation),
                    );
                  }}
                />
              ))}
            </ul>
          </Card>
        </section>
      )}
    </div>
  );
}
