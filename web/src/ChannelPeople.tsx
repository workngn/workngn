import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { AskFirst } from "./AskFirst";
import type { Channel } from "./channels";
import {
  ChoiceField,
  type Choosable,
  FindRows,
  Note,
  nameInList,
  PersonSign,
  rowsToSearch,
  SendButton,
  SidePanel,
} from "./design";
import type { Live } from "./live";
import { MessagePerson, type PersonChat } from "./MessagePerson";
import { askOwner, createMembers, type MemberList } from "./members";
import { CantShow, Loading } from "./NotLoaded";
import {
  type ChannelPeopleApi,
  createChannelPeople,
  type PeopleList,
  privateQuestion,
  type Somebody,
  whoCanBeAdded,
} from "./people";
import { matchingPeople, personWords } from "./personList";
import { useAlone } from "./useAlone";
import { useAnswer } from "./useAnswer";
import { personChoices } from "./whoToName";
import "./ChannelPeople.css";

type Props = {
  chatWithPerson: PersonChat;
  workspaceId: string;
  channel: Channel;
  accountId: string;
  /** Whether this person owns the workspace. */
  owner: boolean;
  live: Live;
  onSessionEnded: () => void;
  /** The channel is private now. */
  onPrivate: (channel: Channel) => void;
  onClose: () => void;
};

const isProblem = (result: PeopleList | MemberList) => !result.ok;

/** The place beside a channel that shows who is in it. Give it the channel's ID as its key. */
export function ChannelPeople(props: Props) {
  const { workspaceId, channel, accountId, live, onSessionEnded } = props;
  const [message, setMessage] = useState("");
  const [api, members] = useMemo(() => {
    const { origin } = window.location;
    return [
      createChannelPeople(origin, workspaceId, accountId, onSessionEnded),
      createMembers(origin, workspaceId, accountId, onSessionEnded),
    ];
  }, [workspaceId, accountId, onSessionEnded]);
  const list = useCallback(() => api.list(channel.id), [api, channel.id]);
  const [here, setHere, reloadHere] = useAnswer<PeopleList>(list, isProblem);
  const [all, , reloadAll] = useAnswer<MemberList>(members.list, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["channels", "members", "reload"].includes(news.kind)) reloadHere();
        if (["members", "reload"].includes(news.kind)) reloadAll();
      }),
    [live, reloadHere, reloadAll],
  );

  function changed(make: (old: Somebody[]) => Somebody[], text: string) {
    setHere((old) => (old?.ok ? { ok: true, people: make(old.people) } : old));
    reloadHere(); // someone else may have changed it in the meantime
    setMessage(text);
  }

  const problem = [here, all].find((result) => result && !result.ok);
  if (problem && !problem.ok) {
    return (
      <SidePanel
        title={`People in #${nameInList(channel.name)}`}
        onClose={props.onClose}
      >
        <CantShow title="The people can't be shown" message={problem.message} />
      </SidePanel>
    );
  }
  if (!here?.ok || !all?.ok)
    return (
      <SidePanel
        title={`People in #${nameInList(channel.name)}`}
        onClose={props.onClose}
      >
        <Loading />
      </SidePanel>
    );
  return (
    <PeoplePanel
      chatWithPerson={props.chatWithPerson}
      channel={channel}
      accountId={accountId}
      owner={props.owner}
      people={here.people}
      addable={personChoices(whoCanBeAdded(all.members, here.people))}
      whomToAsk={askOwner(all.members, here.people)}
      message={message}
      api={api}
      onAdded={({ id, name }) =>
        changed(
          (old) => [...old.filter((one) => one.id !== id), { id, name }],
          `You added ${nameInList(name)}.`,
        )
      }
      onRemoved={({ id, name }) =>
        changed(
          (old) => old.filter((one) => one.id !== id),
          `You removed ${nameInList(name)}.`,
        )
      }
      onPrivate={(now) => {
        setMessage(`#${nameInList(now.name)} is private now.`);
        props.onPrivate(now);
      }}
      onClose={props.onClose}
    />
  );
}

export type PanelProps = {
  chatWithPerson: PersonChat;
  channel: Channel;
  accountId: string;
  owner: boolean;
  people: Somebody[];
  addable: Choosable[];
  /** For what only an owner of the workspace can do. */
  whomToAsk: string;
  /** What the person just did. */
  message: string;
  api: ChannelPeopleApi;
  onAdded: (person: Somebody) => void;
  onRemoved: (person: Somebody) => void;
  onPrivate: (channel: Channel) => void;
  onClose: () => void;
};

/** Draws the people of a channel, with what this person may change. */
export function PeoplePanel(props: PanelProps) {
  const { channel, accountId, people, api, onClose } = props;
  const heading = useRef<HTMLHeadingElement>(null);
  const [typed, setTyped] = useState("");
  const visible = matchingPeople(people, typed);
  const canRemove = channel.joined && !channel.general;
  const couldBePrivate = canRemove && !channel.private && !channel.archived;

  const toHeading = useCallback(() => heading.current?.focus(), []);
  useEffect(toHeading, [toHeading]);
  useEffect(() => {
    const close = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (event.isComposing || event.keyCode === 229) return; // picking a Japanese word
      // Escape first answers an open question.
      const place = event.target;
      if (place instanceof Element && place.closest(".w-question")) return;
      onClose();
    };
    window.addEventListener("keydown", close);
    return () => window.removeEventListener("keydown", close);
  }, [onClose]);

  return (
    <SidePanel
      title={`People in #${nameInList(channel.name)}`}
      onClose={onClose}
    >
      <h3 className="people-count" ref={heading} tabIndex={-1}>
        {people.length === 1 ? "1 person" : `${people.length} people`}
      </h3>
      {(people.length >= rowsToSearch || typed) && (
        <FindRows
          label="Find a person"
          value={typed}
          onType={setTyped}
          count={visible.length}
          all={people.length}
          words={personWords}
          onClear={typed ? () => setTyped("") : undefined}
        />
      )}
      <ul className="rows members">
        {visible.map((person) => (
          <li key={person.id}>
            <div className="member">
              <PersonSign name={person.name} />
              <span>
                <strong dir="auto">{person.name}</strong>
                {person.id === accountId && " (you)"}
              </span>
            </div>
            {person.id !== accountId && (
              <div className="actions">
                <MessagePerson person={person} chat={props.chatWithPerson} />
                {canRemove && (
                  <AskFirst
                    button={
                      <span>
                        Remove
                        <span className="w-hidden-text">
                          {" "}
                          {nameInList(person.name)}
                        </span>
                      </span>
                    }
                    text={removeQuestion(person, channel)}
                    yes={`Remove ${nameInList(person.name)}`}
                    keep={`Keep ${nameInList(person.name)}`}
                    send={() => api.remove(channel.id, person.id)}
                    onDone={() => props.onRemoved(person)}
                    onFocusLost={toHeading}
                  />
                )}
              </div>
            )}
          </li>
        ))}
      </ul>
      <AddPerson {...props} onFocusLost={toHeading} />
      {couldBePrivate && !props.owner && (
        <p className="quiet">
          Only an owner of the workspace who is in this channel can make it
          private. {props.whomToAsk}
        </p>
      )}
      {couldBePrivate && props.owner && (
        <div>
          <AskFirst
            button="Make channel private"
            text={privateQuestion(channel.name, people.length)}
            yes="Make channel private"
            keep="Keep channel public"
            send={() => api.makePrivate(channel.id)}
            onDone={(result) => props.onPrivate(result.channel)}
            onFocusLost={toHeading}
          />
        </div>
      )}
      <div aria-live="polite">
        {props.message && <Note kind="good">{props.message}</Note>}
      </div>
    </SidePanel>
  );
}

function removeQuestion(person: Somebody, channel: Channel): string {
  const then = channel.private
    ? "They lose the channel at once, and only someone in it can add them again."
    : "They can still read it and join again.";
  return `Remove ${nameInList(person.name)} from #${nameInList(channel.name)}? ${then}`;
}

type AddProps = PanelProps & { onFocusLost: () => void };

function AddPerson(props: AddProps) {
  const alone = useAlone();
  if (alone) return null;
  const { channel, addable } = props;
  if (channel.general)
    return (
      <p className="quiet">
        Everyone in the workspace is in #{nameInList(channel.name)}.
      </p>
    );
  if (channel.archived)
    return (
      <p className="quiet">This channel is archived, so nobody can be added.</p>
    );
  if (!channel.joined)
    return <p className="quiet">Join this channel to add or remove people.</p>;
  if (addable.length === 0)
    return <p className="quiet">Everyone is already here.</p>;
  return <AddForm {...props} />;
}

function AddForm({ channel, addable, api, onAdded, onFocusLost }: AddProps) {
  const [chosen, setChosen] = useState("");
  // Someone else may have added the chosen person in the meantime.
  const person = addable.find((one) => one.id === chosen);
  // After the last person was added, this is gone together with the focus, as in AskFirst.
  useEffect(
    () => () => {
      if (document.activeElement === document.body) onFocusLost();
    },
    [onFocusLost],
  );
  return (
    <div className="people-add">
      <ChoiceField
        label="Add someone from the workspace"
        hint={
          channel.private
            ? "They can read the earlier messages too."
            : undefined
        }
        value={person?.id ?? ""}
        onChange={(event) => setChosen(event.target.value)}
      >
        <option value="">Choose a person</option>
        {addable.map((one) => (
          <option key={one.id} value={one.id}>
            {[nameInList(one.name), one.note].filter(Boolean).join(", ")}
          </option>
        ))}
      </ChoiceField>
      <SendButton
        send={async () => {
          if (!person)
            return { ok: false as const, message: "Choose a person first." };
          const result = await api.add(channel.id, person.id);
          return result.ok ? { ...result, person } : result;
        }}
        onDone={(result) => {
          setChosen("");
          onAdded(result.person);
        }}
      >
        Add person
      </SendButton>
    </div>
  );
}
