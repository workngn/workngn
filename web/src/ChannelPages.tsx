import {
  type ComponentProps,
  type ReactNode,
  useEffect,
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
import { Card, Disclosure, LongField, SendButton } from "./design";
import { focusOn, onFocusLost } from "./focus";
import type { Live } from "./live";
import { backToWriter } from "./MessageList";
import type { PersonChat } from "./MessagePerson";
import type { Messages, Thread } from "./messages";
import { NameForm } from "./NameForm";
import { NewChannel } from "./NewChannel";
import { channelNameProblem } from "./nameProblem";
import type { Outbox } from "./outbox";
import { createChannelPeople } from "./people";
import { ThreadMessages } from "./Thread";
import { ThreadPanel } from "./ThreadPanel";
import {
  type SummaryHelp,
  useNewSummary,
  useThreadSummary,
} from "./ThreadSummary";
import { type TicketHelp, useThreadTicket } from "./ThreadTicket";
import type { Unread } from "./unread";
import { useAddress } from "./useAddress";
import type { GoTo } from "./useGoTo";
import { useOpen } from "./useOpen";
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

const nameHint =
  "Letters, numbers, - and _. Capitals become lowercase, and spaces become -.";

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
        <title>
          {lost
            ? "Channel unavailable – Workngn"
            : "Channel not found – Workngn"}
        </title>
        <h1>
          {lost
            ? "You can't see this channel any more"
            : "This channel doesn't exist"}
        </h1>
        {lost && (
          <UnfinishedMessage
            text={chat.outbox.draft({ channelId })?.text}
            leaving
          />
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
  const [fresh, setFresh] = useState<Fresh>();
  const [shown, setShown] = useState<GoTo | undefined>(
    threadId ? undefined : goTo,
  );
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
      <title>{`${threadId ? "Thread in " : people ? "People in " : ""}#${name} – Workngn`}</title>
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
        linkToThread={(first) => linkTo(`t/${first}`)}
      >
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
            label={`Message #${name}`}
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
        goTo={goTo}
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
  /** The message to start with, if a search found it. */
  goTo: { messageId: string } | undefined;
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
  const place = useMemo(
    () => ({ channelId: id, messageId: threadId }),
    [id, threadId],
  );
  const { button, ticket, start } = useThreadTicket({
    base: props.base,
    thread: place,
    loaded: thread,
    live: list.live,
    ...props.ticketHelp,
  });
  const summary = useThreadSummary({
    help,
    channel,
    thread,
    threadId,
    onJump: (messageId) => setGoTo({ messageId }),
  });
  return (
    <ThreadPanel
      title={`Thread in #${name}`}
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
        <ThreadMessages
          {...list}
          threadId={threadId}
          box={box}
          followPlace={followPlace}
          onThread={setThread}
          goTo={goTo}
          onTicket={start}
        >
          {channel.archived ? (
            <CannotReply place={{ channelId: id, threadId }} outbox={outbox}>
              <p>This channel is archived, so nobody can reply.</p>
            </CannotReply>
          ) : channel.joined ? (
            <WriteBox
              place={{ channelId: id, threadId }}
              label="Reply"
              outbox={outbox}
              alsoLabel={`Also send to #${name}`}
            />
          ) : (
            <CannotReply place={{ channelId: id, threadId }} outbox={outbox}>
              <p>Join this channel to reply.</p>
              {props.join}
            </CannotReply>
          )}
        </ThreadMessages>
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
              text={`Leave #${name}? You lose it at once. Only someone in it can add you again.`}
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
                text={`Archive #${name}? The channel becomes read-only. Any waiting, working or paused runs in its projects will stop.`}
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
          hint={nameHint}
          checkName={channelNameProblem}
          startName={name}
          send={(newName, from) => api.rename(id, newName, from)}
          onDone={save}
        />
      )}
    </Disclosure>
  );
}

type BrowseProps = Props &
  Pick<Chat, "workspaceId" | "accountId" | "onSessionEnded">;

export function BrowseChannels(props: BrowseProps) {
  const { base, channels, api, onSaved } = props;
  const { workspaceId, accountId, onSessionEnded } = props;
  const people = useMemo(
    () =>
      createChannelPeople(
        window.location.origin,
        workspaceId,
        accountId,
        onSessionEnded,
      ),
    [workspaceId, accountId, onSessionEnded],
  );
  const navigate = useNavigate();
  const here = useOpen();
  const active = channels.filter((channel) => !channel.archived);
  const archived = channels.filter((channel) => channel.archived);
  const save = (result: Saved) => onSaved(result.channel);
  return (
    <div className="stack">
      <title>All channels – Workngn</title>
      <CreateHead title="All channels" button="Create channel">
        {(close) => (
          <NewChannel
            hint={nameHint}
            create={(name, hidden, requestId) =>
              hidden
                ? people.createPrivate(name, requestId)
                : api.create(name, requestId)
            }
            onDone={(result) => {
              save(result);
              // Creating can be slow. Whoever went elsewhere meanwhile stays there.
              if (here.current) navigate(`${base}/c/${result.channel.id}`);
            }}
            onCancel={close}
          />
        )}
      </CreateHead>
      <Card>
        <ul className="rows">
          {active.map((channel) => (
            <li key={channel.id}>
              <Link to={`${base}/c/${channel.id}`}>
                <ChannelName channel={channel} />
              </Link>
              {channel.joined ? (
                <span className="quiet">Joined</span>
              ) : (
                <ActionButton send={() => api.join(channel.id)} onDone={save}>
                  Join <span className="for-readers"># {channel.name}</span>
                </ActionButton>
              )}
            </li>
          ))}
        </ul>
      </Card>
      {archived.length > 0 && (
        <>
          <h2>Archived</h2>
          <Card>
            <ul className="rows">
              {archived.map((channel) => (
                <li key={channel.id}>
                  <Link to={`${base}/c/${channel.id}`}>
                    <ChannelName channel={channel} />
                  </Link>
                </li>
              ))}
            </ul>
          </Card>
        </>
      )}
    </div>
  );
}
