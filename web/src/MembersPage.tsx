import { useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { Link, useNavigate } from "react-router";
import { createAgents } from "./agents";
import { createComputers } from "./computers";
import { changeRole, departureCounts, removeMember } from "./confirmationWords";
import {
  Button,
  Card,
  ChoiceField,
  FindRows,
  Icon,
  Label,
  Note,
  nameInList,
  PersonSign,
  Question,
  rowsToSearch,
  SendButton,
} from "./design";
import { InvitePeople, OnlyHere } from "./InvitePeople";
import { createInvitations } from "./invitations";
import type { Live } from "./live";
import { localFormat } from "./localTime";
import { MessagePerson, type PersonChat } from "./MessagePerson";
import {
  createMembers,
  inviteHint,
  type MemberList,
  type Members,
  onlyOwner,
  type Person,
  type Role,
} from "./members";
import { CantShow, Loading } from "./NotLoaded";
import {
  matchingPeople,
  type Order,
  orderedMembers,
  personWords,
} from "./personList";
import { goneWords } from "./secrets";
import type { SettingsDrafts } from "./settingsDrafts";
import { createTickets, type Tickets } from "./tickets";
import { useAnswer } from "./useAnswer";
import { leftPath, useLeftOpen } from "./useLeftOpen";
import { useRowFocus } from "./useRowFocus";
import { WorkspaceTitle } from "./WorkspaceTitle";
import type { Workspace } from "./workspaces";

type Props = {
  welcome?: SettingsDrafts["welcome"];
  /** Without one, the server is only for the app on this computer. */
  hasPassword?: boolean;
  chatWithPerson: PersonChat;
  workspace: Workspace;
  accountId: string;
  live: Live;
  onSessionEnded: () => void;
  /** Loads the workspaces again, because the person changed their own role or left. */
  onStale: () => void;
  /** Whether this person's pages are still open. */
  isHere: () => boolean;
};

type Action = "remove" | "step down" | Role;
type Place = { person: Person; index: number };
type Notice = Place & { text: React.ReactNode };

/** Ask only while the question is open. A missing list isn't a zero. */
function DepartureCounts({ page, person }: { page: Props; person: string }) {
  const { workspace, accountId, onSessionEnded, live } = page;
  const [text, setText] = useState("");
  useEffect(() => {
    const origin = window.location.origin;
    const args = [origin, workspace.id, accountId, onSessionEnded] as const;
    const computers = createComputers(...args);
    const agents = createAgents(...args);
    const invites = createInvitations(origin, accountId, onSessionEnded);
    let latest = 0;
    async function load() {
      const request = ++latest;
      const [machines, workers, links, mine] = await Promise.all([
        computers.list(),
        agents.list(),
        workspace.role === "owner" ? invites.list(workspace.id) : undefined,
        person === accountId ? createTickets(...args).mine() : undefined,
      ]);
      if (request !== latest) return;
      setText(
        departureCounts(
          person,
          machines.ok ? machines.computers : undefined,
          workers.ok ? workers.agents : undefined,
          links?.ok ? links.invitations.length : undefined,
          mine?.ok ? mine.tickets.length : undefined,
        ),
      );
    }
    load();
    const stop = live.subscribe(({ kind }) => {
      if (
        [
          "computers",
          "agents",
          "members",
          "tickets",
          "channels",
          "reload",
        ].includes(kind)
      )
        load();
    });
    return () => {
      latest++;
      stop();
    };
  }, [workspace.id, workspace.role, accountId, onSessionEnded, live, person]);
  return <span aria-live="polite">{text && `${text} `}</span>;
}

function Removal({
  workspaceId,
  name,
  person,
  api,
  live,
}: {
  workspaceId: string;
  name: string;
  person: string;
  api: Tickets;
  live: Live;
}) {
  const result = useLeftOpen(api, live, person);
  const count = result?.ok ? result.tickets.length : 0;
  return (
    <>
      You removed <bdi>{name}</bdi>.
      {count > 0 && (
        <>
          {" "}
          <Link to={`/w/${workspaceId}/${leftPath(person)}`}>
            {count === 1
              ? "1 open ticket needs somebody else"
              : `${count} open tickets need somebody else`}
          </Link>
        </>
      )}
    </>
  );
}

function focusMember(row: HTMLElement, fallback: HTMLElement | null) {
  const button = Array.from(row.querySelectorAll("button")).find(
    (one) => one.getClientRects().length,
  );
  (button ?? fallback)?.focus();
}

const isProblem = (result: MemberList) => !result.ok;

/** Shows who is in the workspace, and lets everyone leave. Owners can invite people, change roles and remove people. */
export function MembersPage(props: Props) {
  const { workspace, accountId, live, onSessionEnded, onStale } = props;
  const navigate = useNavigate();
  const [typed, setTyped] = useState("");
  const [owners, setOwners] = useState(false);
  const [order, setOrder] = useState<Order>("name");
  const [active, setActive] = useState<Place & { asking?: Action }>();
  const [focused, setFocused] = useState<Place>();
  const [sending, setSending] = useState<string>();
  const [notice, setNotice] = useState<Notice>();
  function reset() {
    setActive(undefined);
    setNotice(undefined);
  }
  const api = useMemo(
    () =>
      createMembers(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const [result, setResult, reload] = useAnswer<MemberList>(
    api.list,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        if (news.kind === "members" || news.kind === "reload") reload();
      }),
    [live, reload],
  );
  const members = result?.ok ? result.members : [];
  const visible = orderedMembers(members, accountId, typed, owners, order);
  // A name or role can change while the safe answer has focus.
  const pinned = active?.asking ? active : (focused ?? active);
  if (pinned) {
    const index = visible.findIndex((one) => one.id === pinned.person.id);
    const person = members.find((one) => one.id === pinned.person.id);
    if (person && (index >= 0 || active?.asking)) {
      if (index >= 0) visible.splice(index, 1);
      visible.splice(pinned.index, 0, person);
    }
  }
  const { heading, rowRef } = useRowFocus(
    visible.map((one) => one.id),
    (row) => focusMember(row, heading.current),
  );
  const current = members.find((one) => one.id === active?.person.id);
  // The news of a change can arrive before the reply to our own request.
  if (active && !current && sending !== active.person.id) {
    setActive(undefined);
    if (active.asking)
      setNotice({
        ...active,
        text: `${nameInList(active.person.name)} is no longer in this workspace.`,
      });
  }
  if (current && active?.asking) {
    const leaving = active.asking === "remove" && current.id === accountId;
    if ((!leaving && workspace.role !== "owner") || onlyOwner(members, current))
      setActive(undefined);
    else if (current.role === active.asking && sending !== current.id) {
      // Another owner was faster, so there's nothing left to ask.
      const what = current.role === "owner" ? "an owner" : "a member";
      setActive(undefined);
      setNotice({
        ...active,
        text: `${nameInList(current.name)} is already ${what}.`,
      });
    }
  }
  const here = visible.findIndex((one) => one.id === notice?.person.id);
  // Show the result in the gap before the next person, or below the last one.
  const position =
    here < 0 ? Math.min(notice?.index ?? -1, visible.length - 1) : here;
  const update = (change: (old: Person[]) => Person[]) =>
    setResult((old) =>
      old?.ok ? { ok: true, members: change(old.members) } : old,
    );

  function roleChanged(place: Place, role: Role) {
    const { person } = place;
    setSending(undefined);
    setActive(undefined);
    update((old) =>
      old.map((one) => (one.id === person.id ? { ...one, role } : one)),
    );
    reload(); // someone else may have changed the same role in the meantime
    const me = person.id === accountId;
    if (me) onStale();
    const what = role === "owner" ? "an owner" : "a member";
    setNotice({
      ...place,
      text: me
        ? `You are now ${what}.`
        : `You made ${nameInList(person.name)} ${what}.`,
    });
  }

  function removed(place: Place) {
    setSending(undefined);
    const { person } = place;
    // The answer can come so late that this is someone else's page.
    if (!props.isHere()) return;
    if (person.id === accountId) {
      navigate("/");
      onStale();
      return;
    }
    update((old) => old.filter((one) => one.id !== person.id));
    reload();
    setActive(undefined);
    const tickets = createTickets(
      window.location.origin,
      workspace.id,
      accountId,
      onSessionEnded,
    );
    setNotice({
      ...place,
      text: (
        <Removal
          workspaceId={workspace.id}
          key={person.id}
          name={person.name}
          person={person.id}
          api={tickets}
          live={live}
        />
      ),
    });
  }

  const named = matchingPeople(members, typed);
  return (
    <div className="stack">
      <WorkspaceTitle>Members</WorkspaceTitle>
      <h1 ref={heading} tabIndex={-1}>
        Members
      </h1>
      {workspace.role === "owner" && (
        <Card>
          {props.hasPassword === false ? (
            <section className="invite">
              <h2>Invite people</h2>
              <OnlyHere />
            </section>
          ) : (
            <InvitePeople
              welcome={props.welcome}
              workspaceId={workspace.id}
              accountId={accountId}
              live={live}
              onSessionEnded={onSessionEnded}
            />
          )}
        </Card>
      )}
      {!result && <Loading />}
      {result && !result.ok && (
        <CantShow title="The members can't be shown" message={result.message} />
      )}
      {members.length > 0 && (
        <Card>
          {workspace.role === "member" && (
            <p className="quiet">{inviteHint(members)}</p>
          )}
          {(members.length >= rowsToSearch ||
            typed ||
            owners ||
            order === "latest") && (
            <FindRows
              label="Find a person"
              value={typed}
              onType={(value) => {
                reset();
                setTyped(value);
              }}
              count={visible.length}
              all={members.length}
              words={personWords}
              onClear={
                typed || owners
                  ? () => {
                      reset();
                      setTyped("");
                      setOwners(false);
                    }
                  : undefined
              }
            >
              <ChoiceField
                label="Show"
                value={owners ? "owners" : "all"}
                onChange={(e) => {
                  reset();
                  setOwners(e.target.value === "owners");
                }}
              >
                <option value="all">Everyone ({named.length})</option>
                <option value="owners">
                  Owners ({named.filter((one) => one.role === "owner").length})
                </option>
              </ChoiceField>
              <ChoiceField
                label="Sort by"
                value={order}
                onChange={(e) => {
                  reset();
                  setOrder(e.target.value === "latest" ? "latest" : "name");
                }}
              >
                <option value="name">Name</option>
                <option value="latest">Joined last</option>
              </ChoiceField>
            </FindRows>
          )}
          <ul className="rows members workspace-members">
            {visible.map((person, index) => {
              const place = { person, index };
              const open = active?.person.id === person.id;
              return (
                <PersonRow
                  key={person.id}
                  rowRef={rowRef(person.id)}
                  onFocus={() => setFocused(place)}
                  onBlur={() => setFocused(undefined)}
                  open={open}
                  asking={open ? active.asking : undefined}
                  toggle={() => {
                    reset();
                    if (!open) setActive(place);
                  }}
                  ask={(asking) => {
                    setNotice(undefined);
                    setActive({ ...place, asking });
                  }}
                  feedback={position === index ? notice?.text : undefined}
                  before={here < 0 && notice?.index === index}
                  sendRemoval={async () => {
                    setSending(person.id);
                    const result = await api.remove(person.id);
                    if (!result.ok) setSending(undefined);
                    return result;
                  }}
                  sendRole={async (role) => {
                    setSending(person.id);
                    const result = await api.changeRole(person.id, role);
                    if (!result.ok) setSending(undefined);
                    return result;
                  }}
                  person={person}
                  chatWithPerson={props.chatWithPerson}
                  me={person.id === accountId}
                  canChange={workspace.role === "owner"}
                  alone={members.length === 1}
                  mustStay={onlyOwner(members, person)}
                  workspaceName={workspace.name}
                  counts={
                    open &&
                    active.asking === "remove" && (
                      <DepartureCounts page={props} person={person.id} />
                    )
                  }
                  secretsGone={goneWords(
                    workspace,
                    person.id === accountId ? "Your agents'" : "Their agents'",
                  )}
                  api={api}
                  onRole={(role) => roleChanged(place, role)}
                  onRemoved={() => removed(place)}
                />
              );
            })}
          </ul>
          <Feedback text={visible.length === 0 ? notice?.text : undefined} />
        </Card>
      )}
    </div>
  );
}

function Feedback({
  text,
  before,
}: {
  text?: React.ReactNode;
  before?: boolean;
}) {
  return (
    <div className="member-feedback" data-before={before} aria-live="polite">
      {text && <Note kind="good">{text}</Note>}
    </div>
  );
}

type RowProps = {
  rowRef: React.Ref<HTMLLIElement>;
  onFocus: () => void;
  onBlur: () => void;
  open: boolean;
  asking?: Action;
  toggle: () => void;
  ask: (action?: Action) => void;
  feedback?: React.ReactNode;
  before: boolean;
  sendRemoval: () => ReturnType<Members["remove"]>;
  sendRole: (role: Role) => ReturnType<Members["changeRole"]>;
  chatWithPerson: PersonChat;
  person: Person;
  me: boolean;
  canChange: boolean; // whether the person looking at the page is an owner
  alone: boolean;
  mustStay: boolean;
  workspaceName: string;
  counts: React.ReactNode;
  secretsGone: string; // what to say about their agents before removing them
  api: Members;
  onRole: (role: Role) => void;
  onRemoved: () => void;
};

function PersonRow(props: RowProps) {
  const { person, me, api, workspaceName } = props;
  const { asking, ask } = props;
  const more = useRef<HTMLButtonElement>(null);
  const roleButton = useRef<HTMLButtonElement>(null);
  const stepDown = useRef<HTMLButtonElement>(null);
  const remove = useRef<HTMLButtonElement>(null);

  /** Closes the question, and puts the focus back on the button that opened it. */
  function stop() {
    const opener = asking === "remove" ? remove : me ? stepDown : roleButton;
    flushSync(() => ask());
    opener.current?.focus();
  }

  const canRemove = (props.canChange || me) && !props.mustStay;
  const other = person.role === "owner" ? "member" : "owner";
  const name = <span className="for-readers"> {nameInList(person.name)}</span>;
  return (
    <li
      ref={props.rowRef}
      onFocus={props.onFocus}
      onBlur={props.onBlur}
      data-open={props.open}
    >
      <div className="member">
        <PersonSign name={person.name} />
        <div>
          <strong dir="auto">{person.name}</strong>
          {me && " (you)"} {person.role === "owner" && <Label>Owner</Label>}
          <p className="quiet">
            {person.role === "member" && "Member"}
            <span className="joined">
              {person.role === "owner" ? "Joined" : ", joined"}{" "}
              {localFormat("long").format(new Date(person.joinedAt))}
            </span>
          </p>
        </div>
      </div>
      {!props.alone && (
        <Button
          ref={more}
          className="member-more"
          aria-label={`${props.canChange || me ? "Change" : "Actions for"} ${nameInList(person.name)}`}
          aria-expanded={props.open}
          onClick={props.toggle}
        >
          <Icon name="more" />
        </Button>
      )}
      {props.canChange && props.mustStay && !props.alone && (
        <p className="quiet only-owner">
          The only owner. To step down or leave, make someone else an owner
          first.
        </p>
      )}
      {(!me || canRemove) && !asking && (
        <div className="actions">
          {!me && <MessagePerson person={person} chat={props.chatWithPerson} />}
          {props.canChange && me && (
            <Button ref={stepDown} onClick={() => ask("step down")}>
              Step down
            </Button>
          )}
          {props.canChange && !me && (
            <Button ref={roleButton} onClick={() => ask(other)}>
              Make {other}
              {name}
            </Button>
          )}
          {canRemove && (
            <Button ref={remove} onClick={() => ask("remove")}>
              {me ? "Leave workspace" : <>Remove{name}</>}
            </Button>
          )}
        </div>
      )}
      {props.canChange &&
        !me &&
        (asking === "owner" || asking === "member") && (
          <Question
            text={changeRole(person.name, asking)}
            keep={`Keep ${nameInList(person.name)} as ${asking === "owner" ? "a member" : "an owner"}`}
            onKeep={stop}
          >
            <SendButton
              send={() => props.sendRole(asking)}
              onDone={() => {
                flushSync(() => props.onRole(asking));
                if (more.current?.getClientRects().length) more.current.focus();
                else roleButton.current?.focus();
              }}
            >
              Make {asking}
              {name}
            </SendButton>
          </Question>
        )}
      {props.canChange && !props.mustStay && asking === "step down" && (
        <Question
          text="Become a member? Only another owner can make you an owner again."
          keep="Stay an owner"
          onKeep={stop}
        >
          <SendButton
            send={() => api.changeRole(person.id, "member")}
            onDone={() => {
              flushSync(() => props.onRole("member"));
              if (more.current?.getClientRects().length) more.current.focus();
              else remove.current?.focus();
            }}
          >
            Step down
          </SendButton>
        </Question>
      )}
      {canRemove && asking === "remove" && (
        <Question
          text={removeMember(
            workspaceName,
            person.name,
            me,
            person.role === "owner",
          )}
          detail={
            <>
              {props.counts}
              {me ? "Your" : "Their"} messages stay. Coming back takes a new
              invite link.{props.secretsGone}
            </>
          }
          keep={
            me
              ? `Stay in ${nameInList(workspaceName)}`
              : `Keep ${nameInList(person.name)}`
          }
          onKeep={stop}
        >
          <SendButton
            kind="danger"
            send={props.sendRemoval}
            onDone={props.onRemoved}
          >
            {me ? "Leave workspace" : `Remove ${nameInList(person.name)}`}
          </SendButton>
        </Question>
      )}
      <Feedback text={props.feedback} before={props.before} />
    </li>
  );
}
