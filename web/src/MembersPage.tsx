import { useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { useNavigate } from "react-router";
import { removeMember } from "./confirmationWords";
import {
  Button,
  Card,
  Label,
  Note,
  PersonSign,
  Question,
  SendButton,
} from "./design";
import { InvitePeople } from "./InvitePeople";
import type { Live } from "./live";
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
import { goneWords } from "./secrets";
import { useAnswer } from "./useAnswer";
import type { Workspace } from "./workspaces";

type Props = {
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

const isProblem = (result: MemberList) => !result.ok;
const dayFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });

/** Shows who is in the workspace, and lets everyone leave. Owners can invite people, change roles and remove people. */
export function MembersPage(props: Props) {
  const { workspace, accountId, live, onSessionEnded, onStale } = props;
  const navigate = useNavigate();
  const heading = useRef<HTMLHeadingElement>(null);
  const [message, setMessage] = useState("");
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
  const update = (change: (old: Person[]) => Person[]) =>
    setResult((old) =>
      old?.ok ? { ok: true, members: change(old.members) } : old,
    );

  function roleChanged(person: Person, role: Role) {
    update((old) =>
      old.map((one) => (one.id === person.id ? { ...one, role } : one)),
    );
    reload(); // someone else may have changed the same role in the meantime
    const me = person.id === accountId;
    if (me) {
      onStale();
      heading.current?.focus(); // the button that had the focus is gone
    }
    const what = role === "owner" ? "an owner" : "a member";
    setMessage(
      me ? `You are now ${what}.` : `You made ${person.name} ${what}.`,
    );
  }

  function removed(person: Person) {
    // The answer can come so late that this is someone else's page.
    if (!props.isHere()) return;
    if (person.id === accountId) {
      navigate("/");
      onStale();
      return;
    }
    update((old) => old.filter((one) => one.id !== person.id));
    reload();
    setMessage(`You removed ${person.name}.`);
    heading.current?.focus(); // here too
  }

  return (
    <div className="stack">
      <title>Members – Workngn</title>
      <h1 ref={heading} tabIndex={-1}>
        Members
      </h1>
      {workspace.role === "owner" && (
        <Card>
          <InvitePeople
            workspaceId={workspace.id}
            accountId={accountId}
            live={live}
            onSessionEnded={onSessionEnded}
          />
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
          <ul className="rows members">
            {members.map((person) => (
              <PersonRow
                key={person.id}
                person={person}
                chatWithPerson={props.chatWithPerson}
                me={person.id === accountId}
                canChange={workspace.role === "owner"}
                mustStay={onlyOwner(members, person)}
                workspaceName={workspace.name}
                secretsGone={goneWords(
                  workspace,
                  person.id === accountId ? "Your agents'" : "Their agents'",
                )}
                api={api}
                onRole={(role) => roleChanged(person, role)}
                onRemoved={() => removed(person)}
              />
            ))}
          </ul>
        </Card>
      )}
      <div aria-live="polite">
        {message && <Note kind="good">{message}</Note>}
      </div>
    </div>
  );
}

type RowProps = {
  chatWithPerson: PersonChat;
  person: Person;
  me: boolean;
  canChange: boolean; // whether the person looking at the page is an owner
  mustStay: boolean;
  workspaceName: string;
  secretsGone: string; // what to say about their agents before removing them
  api: Members;
  onRole: (role: Role) => void;
  onRemoved: () => void;
};

function PersonRow(props: RowProps) {
  const { person, me, api, workspaceName } = props;
  const [asking, setAsking] = useState<"step down" | "remove">();
  const stepDown = useRef<HTMLButtonElement>(null);
  const remove = useRef<HTMLButtonElement>(null);

  /** Closes the question, and puts the focus back on the button that opened it. */
  function stop() {
    const opener = asking === "remove" ? remove : stepDown;
    flushSync(() => setAsking(undefined));
    opener.current?.focus();
  }

  const canRemove = (props.canChange || me) && !props.mustStay;
  const other = person.role === "owner" ? "member" : "owner";
  const name = <span className="for-readers"> {person.name}</span>;
  return (
    <li>
      <div className="member">
        <PersonSign name={person.name} />
        <div>
          <strong>{person.name}</strong>
          {me && " (you)"} {person.role === "owner" && <Label>Owner</Label>}
          <p className="quiet">
            {person.role === "owner" ? "Joined" : "Member, joined"}{" "}
            {dayFormat.format(new Date(person.joinedAt))}
          </p>
        </div>
      </div>
      {props.canChange && props.mustStay && (
        <p className="quiet only-owner">
          The only owner. To step down or leave, make someone else an owner
          first.
        </p>
      )}
      {(!me || canRemove) && !asking && (
        <div className="actions">
          {!me && <MessagePerson person={person} chat={props.chatWithPerson} />}
          {props.canChange && me && (
            <Button ref={stepDown} onClick={() => setAsking("step down")}>
              Step down
            </Button>
          )}
          {props.canChange && !me && (
            <SendButton
              send={() => api.changeRole(person.id, other)}
              onDone={() => props.onRole(other)}
            >
              Make {other}
              {name}
            </SendButton>
          )}
          {canRemove && (
            <Button ref={remove} onClick={() => setAsking("remove")}>
              {me ? "Leave workspace" : <>Remove{name}</>}
            </Button>
          )}
        </div>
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
              setAsking(undefined);
              props.onRole("member");
            }}
          >
            Step down
          </SendButton>
        </Question>
      )}
      {canRemove && asking === "remove" && (
        <Question
          text={removeMember(workspaceName, person.name, me)}
          detail={`${me ? "Your" : "Their"} messages stay. Coming back takes a new invite link.${props.secretsGone}`}
          keep={me ? `Stay in ${workspaceName}` : `Keep ${person.name}`}
          onKeep={stop}
        >
          <SendButton
            kind="danger"
            send={() => api.remove(person.id)}
            onDone={props.onRemoved}
          >
            {me ? "Leave workspace" : `Remove ${person.name}`}
          </SendButton>
        </Question>
      )}
    </li>
  );
}
