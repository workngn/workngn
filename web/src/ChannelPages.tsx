import {
  type ComponentProps,
  type ReactNode,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState,
} from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router";
import { ActionButton } from "./ActionButton";
import { AskFirst } from "./AskFirst";
import type { AI } from "./ai";
import { CannotReply } from "./CannotReply";
import {
  ChannelAIMark,
  ChannelAISwitch,
  useChannelAIHelp,
  useHelpHere,
} from "./ChannelAIHelp";
import { ChannelMessages, type Fresh } from "./ChannelMessages";
import { ChannelName } from "./ChannelName";
import { ChannelNotify } from "./ChannelNotify";
import { ChannelPeople } from "./ChannelPeople";
import { CreateHead } from "./CreateHead";
import type { Channel, ChannelResult, Channels } from "./channels";
import {
  Button,
  Card,
  ChoiceField,
  Disclosure,
  FindRows,
  LongField,
  nameInList,
  rowsToSearch,
  SendButton,
} from "./design";
import { focusOn, onFocusLost } from "./focus";
import { KeepListRow } from "./KeepListRow";
import type { Live } from "./live";
import { backToWriter } from "./MessageList";
import type { PersonChat } from "./MessagePerson";
import type { Messages, Thread } from "./messages";
import { NameForm } from "./NameForm";
import { type CreateChannel, channelNameHint, NewChannel } from "./NewChannel";
import { channelNameProblem } from "./nameProblem";
import type { Outbox } from "./outbox";
import type { Owner } from "./remembered";
import { ThreadMessages } from "./Thread";
import { ThreadRunsContext, useRunsOfThread } from "./ThreadAnswers";
import { ThreadPanel } from "./ThreadPanel";
import {
  type SummaryHelp,
  useNewSummary,
  useThreadSummary,
} from "./ThreadSummary";
import { type TicketHelp, useThreadTicket } from "./ThreadTicket";
import type { Unread } from "./unread";
import { useAddress } from "./useAddress";
import { useAnswer } from "./useAnswer";
import type { GoTo } from "./useGoTo";
import { useLinkedMessage } from "./useLinkedMessage";
import { sectionPlace, useReturnToRow, useSavedList } from "./useListPlace";
import { useOpen } from "./useOpen";
import { WorkspaceTitle } from "./WorkspaceTitle";
import { WriteBox } from "./WriteBox";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  channels: Channel[];
  api: Channels;
  onSaved: (channel: Channel) => void;
};
/** What the messages of a channel need. */
export type Chat = {
  accountId: string;
  accountName: string;
  owner: boolean;
  messages: Messages;
  outbox: Outbox;
  live: Live;
  unread: Unread;
  workspaceId: string;
  onSessionEnded: () => void;
};
/** Summaries and tickets are only for channels. Direct messages never reach an AI service. */
type ChannelChat = Chat & {
  chatWithPerson: PersonChat;
  ai: AI;
  help: SummaryHelp;
  newHelp: SummaryHelp; // for what is new in a channel
  ticketHelp: TicketHelp;
};
type Saved = Extract<ChannelResult, { ok: true }>;

export function ChannelPage(props: Props & ChannelChat) {
  const { base, channels, api, onSaved, ...chat } = props;
  const { channelId } = useParams();
  const channel = channels.find((one) => one.id === channelId);
  // Only this visit can tell a lost channel from an unknown address.
  const { key } = useLocation();
  const [opened, setOpened] = useState<string>();
  useEffect(() => {
    setOpened((last) => (channel || last === key ? key : undefined));
  }, [channel, key]);
  if (!channel) {
    const lost = channelId && opened === key;
    return (
      <>
        <WorkspaceTitle>
          {lost ? "Channel unavailable" : "Channel not found"}
        </WorkspaceTitle>
        <h1>
          {lost
            ? "You can't see this channel any more"
            : "This channel doesn't exist"}
        </h1>
        {lost ? (
          <>
            <p>
              It's private, and you aren't in it. Anyone in the channel can add
              you.
            </p>
            <UnfinishedMessage
              text={chat.outbox.draft({ channelId })?.text}
              leaving
            />
          </>
        ) : (
          <p>
            The address may be wrong. If somebody sent you the link, ask them: a
            private channel opens only for the people in it.
          </p>
        )}
        <p>
          <Link to={`${base}/channels`}>See all channels</Link>
        </p>
      </>
    );
  }
  // The key starts every channel afresh, without the messages of the last one.
  return (
    <OpenChannel
      key={channel.id}
      base={base}
      channel={channel}
      api={api}
      onSaved={onSaved}
      {...chat}
    />
  );
}

function UnfinishedMessage({
  text,
  leaving,
}: {
  text?: string;
  leaving?: boolean;
}) {
  if (!text?.trim()) return null;
  return (
    <LongField
      label="Your unfinished message"
      hint={
        leaving ? "Copy your message before you leave this page." : undefined
      }
      readOnly
      value={text}
    />
  );
}

type Alone = { ok: true; alone: boolean } | { ok: false; message: string };
const isProblem = (result: Alone) => !result.ok;

/**
 * Whether this person is the only one in a private channel, as right after creating it, although there
 * are others to add. Undefined until it's known.
 */
function useAlone(
  { id, private: hidden, joined, archived }: Channel,
  { inside, members }: Pick<TicketHelp, "inside" | "members">,
  live: Live,
) {
  const wanted = hidden && joined && !archived;
  const ask = useCallback(async (): Promise<Alone> => {
    if (!wanted) return { ok: true, alone: false };
    const here = await inside(id);
    if (!here.ok) return here;
    if (here.people.length > 1) return { ok: true, alone: false };
    const all = await members.list();
    return all.ok ? { ok: true, alone: all.members.length > 1 } : all;
  }, [wanted, inside, members, id]);
  const [result, , reload] = useAnswer<Alone>(ask, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["channels", "members", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  if (!wanted) return false;
  return result && (result.ok ? result.alone : false);
}

type OpenProps = Omit<Props, "channels"> & ChannelChat & { channel: Channel };

function OpenChannel({ base, channel, api, onSaved, ...chat }: OpenProps) {
  const { id, name } = channel;
  const save = (result: Saved) => onSaved(result.channel);
  const address = `${base}/c/${id}`;
  const { threadId, people, opened, goTo, linkTo, close } = useAddress(address);
  const list = {
    channelId: id,
    accountId: chat.accountId,
    accountName: chat.accountName,
    owner: chat.owner,
    readOnly: channel.archived,
    canWrite: channel.joined && !channel.archived,
    api: chat.messages,
    outbox: chat.outbox,
    live: chat.live,
    unread: chat.unread,
  };
  const aiHere = useChannelAIHelp(chat.ai, channel, chat.live);
  const help = useHelpHere(chat.help, "summaries", channel, aiHere);
  const newHelp = useHelpHere(chat.newHelp, "summaries", channel, aiHere);
  const ticketHelp = useHelpHere(chat.ticketHelp, "drafts", channel, aiHere);
  const alone = useAlone(channel, chat.ticketHelp, chat.live);
  const [fresh, setFresh] = useState<Fresh>();
  const [shown, setShown] = useState<GoTo | undefined>(
    threadId ? undefined : goTo,
  );
  const { reply, note } = useLinkedMessage({
    channelId: id,
    threadId,
    api: chat.messages,
    onChannel: setShown,
  });
  const summary = useNewSummary({
    help: newHelp,
    channel,
    fresh,
    onJump: (messageId) => setShown({ messageId }),
  });
  const join = (
    <SendButton
      kind="main"
      buttonRef={backToWriter}
      send={() => api.join(id)}
      onDone={save}
    >
      Join channel
    </SendButton>
  );
  const page = (
    <div className="channel">
      <WorkspaceTitle>{`${threadId ? "Thread in " : people ? "People in " : ""}#${nameInList(name)}`}</WorkspaceTitle>
      <header>
        {/* On a phone the menu is closed, so the way back to the channels stands here too. */}
        <Link className="narrow" to={`${base}/channels`}>
          All channels
        </Link>
        <h1 id="channel-name">
          <ChannelName channel={channel} />
        </h1>
        {channel.private && <ChannelAIMark here={aiHere.here} />}
        <div className="channel-top">
          <Link
            id="channel-people"
            className="w-button w-button-quiet"
            {...linkTo("people")}
          >
            Show people
          </Link>
          {summary}
        </div>
        <ChannelSettings
          base={base}
          channel={channel}
          api={api}
          onSaved={onSaved}
          aiSwitch={
            <ChannelAISwitch channel={channel} ai={chat.ai} state={aiHere} />
          }
        />
      </header>
      <ChannelMessages
        {...list}
        onNew={setFresh}
        goTo={shown}
        openThread={threadId}
        peopleUnknown={alone === undefined}
        addPeople={
          alone && (
            <Link className="w-button" {...linkTo("people")}>
              Add people
            </Link>
          )
        }
        linkToThread={(first) => linkTo(`t/${first}`)}
      >
        {!threadId && note}
        {channel.archived ? (
          <div className="write">
            <p>This channel is archived, so nobody can write in it.</p>
            <ActionButton primary send={() => api.restore(id)} onDone={save}>
              Restore channel
            </ActionButton>
            <UnfinishedMessage
              text={chat.outbox.draft({ channelId: id })?.text}
            />
          </div>
        ) : channel.joined ? (
          <WriteBox
            place={{ channelId: id }}
            label={`Message #${nameInList(name)}`}
            outbox={chat.outbox}
          />
        ) : (
          <div className="write">
            <p>Join this channel to write in it.</p>
            {join}
          </div>
        )}
      </ChannelMessages>
    </div>
  );
  if (!threadId)
    return (
      <div className="beside">
        {page}
        {people && (
          <ChannelPeople
            chatWithPerson={chat.chatWithPerson}
            workspaceId={chat.workspaceId}
            channel={channel}
            accountId={chat.accountId}
            owner={chat.owner}
            live={chat.live}
            onSessionEnded={chat.onSessionEnded}
            onPrivate={onSaved}
            onClose={close}
          />
        )}
      </div>
    );
  return (
    <div className="beside">
      {page}
      <OpenThread
        key={threadId}
        base={base}
        list={list}
        channel={channel}
        threadId={threadId}
        opened={opened}
        goTo={reply ?? goTo}
        note={note}
        onClose={close}
        ticketHelp={ticketHelp}
        help={help}
        join={join}
      />
    </div>
  );
}

type ThreadProps = {
  base: string;
  list: Omit<ComponentProps<typeof ThreadMessages>, "threadId" | "children">;
  channel: Channel;
  threadId: string;
  opened: string;
  /** The message to show, if a search or a link led to it. */
  goTo: GoTo | undefined;
  note: ReactNode; // why a link has nothing to show
  onClose: () => void;
  ticketHelp: TicketHelp;
  help: SummaryHelp;
  join: ReactNode; // the button for someone who isn't in the channel
};

function OpenThread({ list, channel, threadId, help, ...props }: ThreadProps) {
  const { id, name } = channel;
  const { outbox } = list;
  const [thread, setThread] = useState<Thread>();
  const [goTo, setGoTo] = useState(props.goTo);
  const [given, setGiven] = useState(props.goTo);
  if (given !== props.goTo) {
    setGiven(props.goTo);
    if (props.goTo) setGoTo(props.goTo); // another link, while the thread is open
  }
  const place = useMemo(
    () => ({ channelId: id, messageId: threadId }),
    [id, threadId],
  );
  const { button, ticket, start, ticketId } = useThreadTicket({
    base: props.base,
    thread: place,
    loaded: thread,
    live: list.live,
    ...props.ticketHelp,
  });
  const runs = useRunsOfThread(
    props.ticketHelp.api,
    list.live,
    thread,
    ticketId,
  );
  const summary = useThreadSummary({
    help,
    channel,
    thread,
    threadId,
    onJump: (messageId) => setGoTo({ messageId }),
  });
  return (
    <ThreadPanel
      title={`Thread in #${nameInList(name)}`}
      opened={props.opened}
      onClose={props.onClose}
      actions={button}
      top={
        (ticket || summary) && (
          <div className="thread-top">
            {ticket}
            {summary}
          </div>
        )
      }
    >
      {(box, followPlace) => (
        <ThreadRunsContext value={runs}>
          <ThreadMessages
            {...list}
            threadId={threadId}
            box={box}
            followPlace={followPlace}
            onThread={setThread}
            goTo={goTo}
            onTicket={start}
          >
            {props.note}
            {channel.archived ? (
              <CannotReply place={{ channelId: id, threadId }} outbox={outbox}>
                <p>This channel is archived, so nobody can reply.</p>
              </CannotReply>
            ) : channel.joined ? (
              <WriteBox
                place={{ channelId: id, threadId }}
                label="Reply"
                outbox={outbox}
                alsoLabel={`Also send to #${nameInList(name)}`}
              />
            ) : (
              <CannotReply place={{ channelId: id, threadId }} outbox={outbox}>
                <p>Join this channel to reply.</p>
                {props.join}
              </CannotReply>
            )}
          </ThreadMessages>
        </ThreadRunsContext>
      )}
    </ThreadPanel>
  );
}

type SettingsProps = Pick<OpenProps, "base" | "channel" | "api" | "onSaved"> & {
  aiSwitch: ReactNode;
};

/** Whoever had the keyboard on something that goes away goes on from the channel's name. */
function thenToHeading(element: HTMLElement | null) {
  const heading = element?.closest("header")?.querySelector("h1");
  return onFocusLost(element, () => focusOn(heading));
}

function ChannelSettings(props: SettingsProps) {
  const { base, channel, api, onSaved } = props;
  const { id, name } = channel;
  const navigate = useNavigate();
  const save = (result: Saved) => onSaved(result.channel);
  if (channel.archived && !channel.joined) return null; // nothing to change
  return (
    <Disclosure name="Channel settings">
      {channel.joined && !channel.archived && (
        <ChannelNotify
          channel={channel}
          send={(notify) => api.notify(id, notify)}
          onSaved={onSaved}
        />
      )}
      {props.aiSwitch}
      {!channel.general && (
        <div className="actions">
          {channel.joined && !channel.private && (
            <SendButton
              buttonRef={thenToHeading}
              send={() => api.leave(id)}
              onDone={save}
            >
              Leave channel
            </SendButton>
          )}
          {channel.joined && channel.private && (
            <AskFirst
              button="Leave channel"
              text={`Leave #${nameInList(name)}? You lose it at once. Only someone in it can add you again.`}
              yes="Leave channel"
              keep="Stay in channel"
              send={() => api.leave(id)}
              onDone={(result) => {
                // The live update can be faster, and then this page is gone already. Whoever went
                // elsewhere meanwhile stays there.
                const { pathname } = window.location;
                if (pathname.startsWith(`${base}/c/${id}`))
                  navigate(`${base}/channels`);
                save(result);
              }}
            />
          )}
          {!channel.archived && (
            <div ref={thenToHeading} style={{ display: "contents" }}>
              <AskFirst
                button="Archive channel"
                text={`Archive #${nameInList(name)}? The channel, its projects and their tickets become read-only for everyone. The tickets leave My work, and runs that wait, work or are paused stop. You can restore the channel later: it stays under "Archived" in "All channels".`}
                yes="Archive channel"
                keep="Keep channel open"
                send={() => api.archive(id)}
                onDone={save}
              />
            </div>
          )}
        </div>
      )}
      {!channel.archived && !channel.general && (
        <NameForm
          title="Rename this channel"
          button="Rename"
          hint={`${channelNameHint} ${channel.private ? "Only people in this channel see the new name." : "Everyone in this workspace can see the new name."}`}
          checkName={channelNameProblem}
          startName={name}
          send={(newName, from) => api.rename(id, newName, from)}
          onDone={save}
        />
      )}
    </Disclosure>
  );
}

const withoutSign = (text: string) => text.trim().replace(/^#/, "").trim();
const plain = (text: string) =>
  text
    .normalize("NFD")
    .replace(/[\p{M}_-]/gu, "")
    .toLowerCase();

export function matchingChannels(channels: Channel[], search: string) {
  const part = plain(withoutSign(search));
  return channels.filter((channel) => plain(channel.name).includes(part));
}

export function BrowseChannels(
  props: Props & Owner & { createChannel: CreateChannel },
) {
  const { base, channels, api, onSaved, createChannel } = props;
  const navigate = useNavigate();
  const here = useOpen();
  const [place, keep] = useSavedList(props);
  const [search, setSearch] = useState(place?.channelSearch ?? "");
  const [membership, setMembership] = useState(place?.membership ?? "all");
  // A live update can arrive before the answer to Join.
  const [keepJoined, setKeepJoined] = useState<string[]>(
    place ? [place.row] : [],
  );
  const [wanted, setWanted] = useState<{ id: number; name: string }>();
  // Keep the field under the keyboard if the list shrinks.
  const [many, setMany] = useState(
    channels.length >= rowsToSearch || !!search || membership !== "all",
  );
  if (!many && channels.length >= rowsToSearch) setMany(true);
  const matches = matchingChannels(channels, search);
  const joined = matches.filter((channel) => channel.joined).length;
  const rows = matches.filter(
    (channel) =>
      membership === "all" ||
      (membership === "joined"
        ? channel.joined
        : !channel.joined || keepJoined.includes(channel.id)),
  );
  const active = rows.filter((channel) => !channel.archived);
  const archived = rows.filter((channel) => channel.archived);
  useReturnToRow(sectionPlace(place, active, archived), true);
  const count = rows.length;
  useLayoutEffect(() => {
    if (wanted)
      document
        .querySelector<HTMLInputElement>(".channel-list input[name=name]")
        ?.focus();
  }, [wanted]);

  function list(items: Channel[], offset: number) {
    if (!items.length) return null;
    return (
      <Card>
        <ul className="rows">
          {items.map((channel, index) => (
            <li
              key={channel.id}
              data-list-row={channel.id}
              data-archived={channel.archived}
              data-index={index + offset}
            >
              <Link to={`${base}/c/${channel.id}`}>
                <ChannelName channel={channel} />
              </Link>
              {!channel.archived &&
                (channel.joined ? (
                  <span className="quiet">Joined</span>
                ) : (
                  <SendButton
                    send={() => {
                      if (membership === "other")
                        setKeepJoined((old) => [...old, channel.id]);
                      return api.join(channel.id);
                    }}
                    onDone={(result) => onSaved(result.channel)}
                  >
                    Join <span className="for-readers"># {channel.name}</span>
                  </SendButton>
                ))}
            </li>
          ))}
        </ul>
      </Card>
    );
  }

  function change(text: string, choice: string) {
    setSearch(text);
    setMembership(choice);
    setKeepJoined([]);
  }

  const name = withoutSign(search);
  return (
    <div
      className="stack channel-list"
      onClickCapture={keep({ channelSearch: search, membership })}
    >
      <KeepListRow items={channels} />
      <WorkspaceTitle>All channels</WorkspaceTitle>
      <CreateHead
        title="All channels"
        button="Create channel"
        wanted={wanted?.id.toString()}
      >
        {(close) => (
          <NewChannel
            key={wanted?.id}
            startName={wanted?.name}
            hint={channelNameHint}
            create={createChannel}
            onDone={(result) => {
              onSaved(result.channel);
              if (here.current) navigate(`${base}/c/${result.channel.id}`);
            }}
            onCancel={close}
          />
        )}
      </CreateHead>
      {many && (
        <FindRows
          label="Find a channel"
          value={search}
          onType={(text) => change(text, membership)}
          count={count}
          all={channels.length}
          words={["channel", "channels"]}
          onClear={
            search || membership !== "all" ? () => change("", "all") : undefined
          }
        >
          <ChoiceField
            label="Show"
            value={membership}
            onChange={(event) => change(search, event.target.value)}
          >
            <option value="all">All ({matches.length})</option>
            <option value="other">
              Not joined ({matches.length - joined})
            </option>
            <option value="joined">Joined ({joined})</option>
          </ChoiceField>
        </FindRows>
      )}
      {/* If the choice only hides a channel, creating it again would fail. */}
      {name && matches.length === 0 && (
        <div className="actions">
          <Button
            onClick={() =>
              setWanted((old) => ({ id: (old?.id ?? 0) + 1, name }))
            }
          >
            <span className="channel-wanted">Create #{name}</span>
          </Button>
        </div>
      )}
      {list(active, 0)}
      {archived.length > 0 && <h2>Archived</h2>}
      {list(archived, active.length)}
    </div>
  );
}
