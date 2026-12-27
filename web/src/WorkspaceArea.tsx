import {
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { Link, Navigate, Route, Routes, useLocation } from "react-router";
import { AINotice } from "./AINotice";
import { createAgents } from "./agents";
import { createAgentsToAsk } from "./agentsToAsk";
import { type AI, type AIKind, createAI } from "./ai";
import { ChannelLinks } from "./ChannelLinks";
import {
  type Channel,
  type ChannelList,
  createChannels,
  putChannel,
} from "./channels";
import { createComputers } from "./computers";
import { DirectLinks } from "./DirectLinks";
import {
  LoadingLines,
  nameInList,
  PictureConnection,
  SideList,
} from "./design";
import {
  type ConversationList,
  createDirect,
  isKnown,
  newestFirst,
} from "./direct";
import { FilesContext, filesAt } from "./files";
import { InboxLink } from "./InboxLink";
import { InboxStrip } from "./InboxStrip";
import { type InboxState, readInbox } from "./inbox";
import { isLocal } from "./invitations";
import { Confirmations } from "./JustArrived";
import { RunTextsContext } from "./keptRunTexts";
import { createLinked, createLinks } from "./links";
import { createLive, type Live } from "./live";
import { loadPage } from "./loadPage";
import { MenuHeading, useMenuGroups } from "./MenuHeading";
import { personChat } from "./MessagePerson";
import { createMembers, type MemberList } from "./members";
import { createMessages } from "./messages";
import { loadProblem, NotLoaded } from "./NotLoaded";
import { createNoticeChoice, type NoticeChoice, readChoice } from "./notices";
import { OnlyOwners } from "./OnlyOwners";
import { openOutbox } from "./openOutbox";
import { PauseLink } from "./PauseLink";
import { LinksContext } from "./PlaceLink";
import { NotFound } from "./pages";
import { createChannelPeople } from "./people";
import { homeOf } from "./projects";
import { useJump, WorkspaceSwitcher } from "./QuickSwitcher";
import { remembered } from "./remembered";
import { SafetyNet } from "./SafetyNet";
import { SearchField } from "./SearchField";
import { SideLink } from "./SideLink";
import { createSkills } from "./skills";
import { createSummaries } from "./summaries";
import type { SummaryHelp } from "./ThreadSummary";
import { TicketCardsContext } from "./TicketText";
import { createTicketCards } from "./ticketCards";
import { createTicketLinks } from "./ticketLinks";
import { createTickets, type Ticket } from "./tickets";
import { addressOf } from "./ticketWords";
import { createMarks, createUnread } from "./unread";
import type { Own } from "./unsaved";
import { Alone } from "./useAlone";
import { useAnswer } from "./useAnswer";
import { useChosen } from "./useChosen";
import { LastSeenContext } from "./useKept";
import { useMissedDrops } from "./useMissedDrops";
import { useNotices } from "./useNotices";
import { useProjects } from "./useProjects";
import { useReturn } from "./useReturn";
import { WorkspaceName, WorkspaceTitle } from "./WorkspaceTitle";
import {
  channelReach,
  createWhoToName,
  personNotes,
  WhoToNameContext,
} from "./whoToName";
import type { Workspace, Workspaces } from "./workspaces";

const CreateAgent = loadPage(() =>
  import("./AgentForm").then((m) => m.CreateAgent),
);
const EditAgent = loadPage(() =>
  import("./AgentForm").then((m) => m.EditAgent),
);
const AgentPage = loadPage(() =>
  import("./AgentPage").then((m) => m.AgentPage),
);
const AgentsPage = loadPage(() =>
  import("./AgentsPage").then((m) => m.AgentsPage),
);
const AIHelpPage = loadPage(() =>
  import("./AIHelpPage").then((m) => m.AIHelpPage),
);
const BoardPage = loadPage(() =>
  import("./BoardPage").then((m) => m.BoardPage),
);
const ChangesPage = loadPage(() =>
  import("./ChangesPage").then((m) => m.ChangesPage),
);
const BrowseChannels = loadPage(() =>
  import("./ChannelPages").then((m) => m.BrowseChannels),
);
const ChannelPage = loadPage(() =>
  import("./ChannelPages").then((m) => m.ChannelPage),
);
const ComputersPage = loadPage(() =>
  import("./ComputersPage").then((m) => m.ComputersPage),
);
const ConnectComputer = loadPage(() =>
  import("./ConnectComputer").then((m) => m.ConnectComputer),
);
const ConnectedToolsPage = loadPage(() =>
  import("./ConnectedToolsPage").then((m) => m.ConnectedToolsPage),
);
const ConversationPage = loadPage(() =>
  import("./DirectPages").then((m) => m.ConversationPage),
);
const DirectPage = loadPage(() =>
  import("./DirectPages").then((m) => m.DirectPage),
);
const ExamplePage = loadPage(() =>
  import("./ExamplePage").then((m) => m.ExamplePage),
);
const DoneInboxPage = loadPage(() =>
  import("./InboxPage").then((m) => m.DoneInboxPage),
);
const InboxPage = loadPage(() =>
  import("./InboxPage").then((m) => m.InboxPage),
);
const InvitePage = loadPage(() =>
  import("./InvitePage").then((m) => m.InvitePage),
);
const MembersPage = loadPage(() =>
  import("./MembersPage").then((m) => m.MembersPage),
);
const MyWorkRoute = loadPage(() =>
  import("./MyWorkPage").then((m) => m.MyWorkRoute),
);
const NoticesPage = loadPage(() =>
  import("./NoticesPage").then((m) => m.NoticesPage),
);
const AllProjects = loadPage(() =>
  import("./ProjectPages").then((m) => m.AllProjects),
);
const ProjectPage = loadPage(() =>
  import("./ProjectPages").then((m) => m.ProjectPage),
);
const SearchPage = loadPage(() =>
  import("./SearchPage").then((m) => m.SearchPage),
);
const CreateSkill = loadPage(() =>
  import("./SkillForm").then((m) => m.CreateSkill),
);
const EditSkill = loadPage(() =>
  import("./SkillForm").then((m) => m.EditSkill),
);
const SkillImport = loadPage(() =>
  import("./SkillImport").then((m) => m.SkillImport),
);
const SkillPage = loadPage(() =>
  import("./SkillPage").then((m) => m.SkillPage),
);
const SkillsPage = loadPage(() =>
  import("./SkillsPage").then((m) => m.SkillsPage),
);
const TicketPage = loadPage(() =>
  import("./TicketPages").then((m) => m.TicketPage),
);
const WorkspaceSettings = loadPage(() =>
  import("./WorkspaceSettings").then((m) => m.WorkspaceSettings),
);

type Props = {
  accountId: string;
  accountName: string;
  /** Someone whose account only the app opens has none. */
  hasPassword: boolean;
  /** Keeps what this person hasn't sent. */
  unsaved: Own;
  workspace: Workspace;
  /** The person's other workspaces. */
  others: Workspace[];
  api: Workspaces;
  onSaved: (workspace: Workspace) => void;
  onSessionEnded: () => void;
  /** Loads the workspaces again, because this one changed or the person lost access. */
  onStale: () => void;
  /** Draws the frame, with these links in the sidebar. "late" says that live updates are. */
  frame: (links: ReactNode, page: ReactNode, late?: boolean) => ReactNode;
};

const isProblem = (result: { ok: boolean }) => !result.ok;

/** Everything inside one workspace. It keeps the list of channels. */
export function WorkspaceArea(props: Props) {
  const { accountId, workspace, onSessionEnded, onStale } = props;
  const group = useMenuGroups({ accountId, workspaceId: workspace.id });
  const base = `/w/${workspace.id}`;
  const channelApi = useMemo(
    () =>
      createChannels(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const directApi = useMemo(
    () =>
      createDirect(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const writeToPerson = useJump(true);
  const chatWithPerson = personChat(
    { direct: directApi, base, accountId, workspaceId: workspace.id },
    useJump(),
  );
  const messages = useMemo(
    () =>
      createMessages(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const [outbox] = useState(() =>
    openOutbox(props.unsaved, workspace, accountId, onSessionEnded),
  );
  const [result, setResult, reload] = useAnswer<ChannelList>(
    channelApi.list,
    isProblem,
  );
  const save = useCallback(
    (channel: Channel) => {
      setResult((old) => ({
        ok: true,
        channels: putChannel(old?.ok ? old.channels : [], channel),
      }));
      // The answer may be late, and someone added or removed this person in the meantime.
      reload();
    },
    [setResult, reload],
  );

  const [direct, changeDirect, reloadDirect] = useAnswer<ConversationList>(
    directApi.list,
    isProblem,
  );
  const seen = useMemo(
    () => remembered.seen.of({ accountId, workspaceId: workspace.id }),
    [accountId, workspace.id],
  );
  useEffect(() => {
    if (result?.ok) seen.sees("channels", result.channels);
  }, [seen, result]);
  useEffect(() => {
    if (direct?.ok) seen.sees("direct", direct.conversations);
  }, [seen, direct]);
  const known = useRef<(place: string) => boolean>(() => true);
  useEffect(() => {
    const channels = result?.ok ? result.channels : [];
    known.current = (place) => isKnown(place, channels, direct);
    if (result?.ok && direct?.ok)
      outbox.clearEdits(({ place }) => !known.current(place.channelId));
  }, [result, direct, outbox]);

  // Someone who lost a channel sends nothing there any more, so its waiting files go.
  const lastChannels = useRef<Channel[]>([]);
  useEffect(() => {
    if (!result?.ok) return;
    const { channels } = result;
    const lost = lastChannels.current.filter(
      ({ id }) => !channels.some((one) => one.id === id),
    );
    lastChannels.current = channels;
    const gone = (channelId: string) => lost.some(({ id }) => id === channelId);
    outbox.uploads?.clear(({ channelId }) => gone(channelId));
    outbox.clearEdits(({ place }) => gone(place.channelId));
  }, [result, outbox]);

  const live = useMemo(
    () =>
      createLive(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const [unread] = useState(() =>
    createUnread(
      createMarks(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
      props.unsaved.isHere,
    ),
  );
  const { ai, summaries, catchUps, drafts } = useAIHelp(props, live);
  const { places } = useSyncExternalStore(unread.subscribe, unread.current);
  const [inbox, setInbox] = useState<InboxState>();
  const [notices, setNotices] = useState<NoticeChoice>();
  const setNoticeChoice = useMemo(
    () =>
      createNoticeChoice(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const workspaceName = props.others.length ? workspace.name : undefined;
  useNotices({
    workspaceName,
    base,
    workspaceId: workspace.id,
    accountId,
    channels: result?.ok ? result.channels : [],
    conversations: direct?.ok ? direct.conversations : [],
    live,
    onSessionEnded,
  });
  const projects = useProjects(workspace.id, accountId, live, onSessionEnded);
  const tickets = useMemo(
    () =>
      createTickets(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const ticketLinks = useMemo(
    () =>
      createTicketLinks(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const cards = useMemo(() => createTicketCards(tickets.named), [tickets]);
  const ticketCards = useMemo(
    () => ({ cards, addressOf: (ticket: Ticket) => addressOf(base, ticket) }),
    [base, cards],
  );
  const linked = useMemo(
    () =>
      createLinks(
        createLinked(
          window.location.origin,
          workspace.id,
          accountId,
          onSessionEnded,
        ),
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const visible = projects.result?.ok ? projects.result.projects : undefined;
  const location = useLocation();
  useEffect(() => {
    if (workspaceName)
      remembered.savePlace(
        { accountId, workspaceId: workspace.id },
        location.pathname + location.search,
        location.state,
      );
  }, [accountId, workspace.id, workspaceName, location]);
  useEffect(() => {
    if (!visible) return;
    cards.setProjects(visible);
    seen.sees("projects", visible);
  }, [cards, visible, seen]);
  useEffect(() => {
    const unsubscribe = live.subscribe((news) => {
      if (news.kind === "tickets") cards.reload(news.home);
      if (["channels", "members", "reload"].includes(news.kind)) cards.reload();
    });
    return () => {
      unsubscribe();
      cards.stop();
    };
  }, [live, cards]);
  useEffect(() => {
    const unsubscribe = live.subscribe((news) => {
      if (news.kind === "tickets" || news.kind === "members")
        linked.reloadTickets();
      if (news.kind === "deleted") linked.reloadMessage(news.messageId);
      if (["channels", "projects", "reload"].includes(news.kind))
        linked.again();
    });
    return () => {
      unsubscribe();
      linked.stop();
    };
  }, [live, linked]);
  const linkPlaces = useMemo(
    () => ({
      links: linked,
      base,
      channels: result?.ok ? result.channels : [],
      conversations: direct?.ok ? direct.conversations : [],
      projects: visible ?? [],
    }),
    [linked, base, result, direct, visible],
  );
  const computers = useMemo(
    () =>
      createComputers(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const agents = useMemo(
    () =>
      createAgents(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const skills = useMemo(
    () =>
      createSkills(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const [skillForms] = useState(() =>
    props.unsaved.skillForms(workspace.id, skills),
  );
  const [newTickets] = useState(() =>
    props.unsaved.newTickets(workspace.id, tickets.create),
  );
  const [agentForms] = useState(() =>
    props.unsaved.agentForms(workspace.id, agents),
  );
  const [ticketEdits] = useState(() =>
    props.unsaved.ticketEdits(workspace.id, tickets.change),
  );
  const members = useMemo(
    () =>
      createMembers(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const [roster, , reloadMembers] = useAnswer<MemberList>(
    members.list,
    isProblem,
  );
  const noteFor = useMemo(
    () => personNotes(roster?.ok ? roster.members : []),
    [roster],
  );
  const alone = roster?.ok && roster.members.length === 1;
  const people = useMemo(
    () =>
      createChannelPeople(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const createChannel = (name: string, hidden: boolean, requestId: string) =>
    hidden
      ? people.createPrivate(name, requestId)
      : channelApi.create(name, requestId);
  const whoToName = useMemo(
    () =>
      createWhoToName({
        me: accountId,
        channels: result?.ok ? result.channels : [],
        members: members.list,
        inside: people.list,
        agents: createAgentsToAsk(
          window.location.origin,
          workspace.id,
          accountId,
          onSessionEnded,
        ),
        allAgents: agents.list,
      }),
    [workspace.id, accountId, onSessionEnded, members, result, people, agents],
  );
  const naming = useMemo(
    () => ({ live, whoToName, reach: channelReach(accountId, people.list) }),
    [live, whoToName, accountId, people],
  );
  const [connection, setConnection] = useState(0);
  const [late, setLate] = useState(false);
  useEffect(() => {
    const unsubscribe = live.subscribe((news) => {
      if (news.kind === "late") setLate(news.late);
      if (news.kind === "stale") {
        setInbox(undefined);
        unread.stale();
      }
      if (news.kind === "back") {
        setConnection((n) => n + 1);
        outbox.wake();
      }
      if (news.kind === "state") {
        unread.apply(news.state);
        setInbox((old) => readInbox(news.state) ?? old);
        setNotices((old) => readChoice(news.state) ?? old);
      }
      if (news.kind === "channels" || news.kind === "reload") reload();
      if (news.kind === "sent") {
        if (!known.current(news.channelId)) reloadDirect(); // the first message
        changeDirect(
          (old) => old && newestFirst(old, news.channelId, news.message),
        );
      }
      // Someone who is removed closes a conversation, and opens it again when they come back.
      if (news.kind === "members" || news.kind === "reload") {
        reloadMembers();
        reloadDirect();
      }
      // The list of workspaces also holds the person's own role.
      if (["workspace", "members", "reload", "refused"].includes(news.kind))
        onStale();
    });
    const stop = live.start();
    window.addEventListener("online", live.check);
    window.addEventListener("online", outbox.wake);
    window.addEventListener("pagehide", unread.sendWaiting);
    return () => {
      unsubscribe();
      stop();
      window.removeEventListener("online", live.check);
      window.removeEventListener("online", outbox.wake);
      window.removeEventListener("pagehide", unread.sendWaiting);
    };
  }, [
    live,
    reload,
    reloadMembers,
    reloadDirect,
    changeDirect,
    onStale,
    unread,
    outbox,
  ]);
  useReturn(live.check);
  useReturn(outbox.wake);
  useMissedDrops();
  useReturn(cards.reload);
  useReturn(linked.again);

  if (!result?.ok) {
    return props.frame(
      result ? null : <LoadingLines />,
      <>
        <title>{`${nameInList(workspace.name)} – Workngn`}</title>
        <NotLoaded
          loading={`Loading ${workspace.name}…`}
          title={`${workspace.name} can't be shown`}
          problem={result}
          onTry={reload}
        />
      </>,
      late,
    );
  }
  const channels = result.channels;
  const general = channels.find((channel) => channel.general);
  const listed = projects.result?.ok ? projects.result.projects : [];
  const channelGroup = group("Channels");
  const projectGroup = group("Projects");
  const workspaceGroup = group("Workspace");
  const links = (
    <>
      <WorkspaceSwitcher
        base={base}
        workspaceId={workspace.id}
        accountId={accountId}
        channels={channels}
        conversations={direct?.ok ? direct.conversations : []}
        projects={listed}
        workspaces={props.others}
        members={members}
        direct={directApi}
        tickets={tickets}
        live={live}
        onSessionEnded={onSessionEnded}
      />
      <SearchField
        base={base}
        accountId={accountId}
        workspaceId={workspace.id}
      />
      <SideList name="Yours">
        <InboxLink base={base} open={inbox?.open} />
        {notices && <PauseLink base={base} choice={notices} />}
        <SideLink to={`${base}/my-work`}>My work</SideLink>
      </SideList>
      <SideList name="Channels">
        <MenuHeading group={channelGroup}>Channels</MenuHeading>
        <ChannelLinks
          folded={channelGroup.folded}
          base={base}
          channels={channels}
          places={places}
          outbox={outbox}
        />
        <SideLink to={`${base}/channels`}>All channels</SideLink>
      </SideList>
      <DirectLinks
        noteFor={noteFor}
        group={group("Direct messages")}
        base={base}
        conversations={direct?.ok ? direct.conversations : []}
        places={places}
        outbox={outbox}
        problem={loadProblem("Conversations", direct, reloadDirect)}
      />
      <SideList name="Projects">
        <MenuHeading group={projectGroup}>Projects</MenuHeading>
        {loadProblem("The projects", projects.result, projects.reload)}
        {listed.map((project) => (
          <SideLink
            currentOnly={
              projectGroup.folded || homeOf(project, channels)?.archived
            }
            key={project.id}
            to={`${base}/p/${project.id}`}
          >
            {project.prefix} {project.name}
          </SideLink>
        ))}
        <SideLink to={`${base}/projects`}>All projects</SideLink>
      </SideList>
      <SideList name="Workspace">
        <MenuHeading group={workspaceGroup}>Workspace</MenuHeading>
        <SideLink currentOnly={workspaceGroup.folded} to={`${base}/members`}>
          Members
        </SideLink>
        <SideLink currentOnly={workspaceGroup.folded} to={`${base}/agents`}>
          Agents
        </SideLink>
        <SideLink currentOnly={workspaceGroup.folded} to={`${base}/skills`}>
          Skills
        </SideLink>
        <SideLink currentOnly={workspaceGroup.folded} to={`${base}/computers`}>
          Computers
        </SideLink>
        {/* Owners connect a service there. For members the page is empty until some help is on. */}
        {(workspace.role === "owner" ||
          summaries.service ||
          drafts.service) && (
          <SideLink currentOnly={workspaceGroup.folded} to={`${base}/ai`}>
            AI help
          </SideLink>
        )}
        {workspace.role === "owner" && (
          <SideLink currentOnly={workspaceGroup.folded} to={`${base}/settings`}>
            Workspace settings
          </SideLink>
        )}
      </SideList>
    </>
  );

  const chat = {
    accountId,
    accountName: props.accountName,
    owner: workspace.role === "owner",
    messages,
    outbox,
    live,
    unread,
    workspaceId: workspace.id,
    onSessionEnded,
  };
  const projectProps = {
    base,
    channels,
    result: projects.result,
    api: projects.api,
    onSaved: projects.save,
  };
  const forAgents = {
    base,
    workspace,
    accountId,
    live,
    api: agents,
    forms: agentForms,
    projects: visible?.filter(
      (one) => !channels.find(({ id }) => id === one.homeChannelId)?.archived,
    ),
    onSessionEnded,
  };
  const settings = props.unsaved.settings(workspace.id);
  const forSkills = { base, workspace, live, api: skills, forms: skillForms };
  const ticketProps = {
    workspaceId: workspace.id,
    base,
    projects: projects.result,
    channels,
    channelApi,
    onChannelSaved: save,
    api: tickets,
    linksApi: ticketLinks,
    edits: ticketEdits,
    agentApi: agents,
    computerApi: computers,
    members,
    inside: people.list,
    accountId: props.accountId,
    accountName: props.accountName,
    owner: workspace.role === "owner",
    messages,
    outbox,
    live,
    unread,
  };
  const last =
    workspaceName &&
    (location.pathname === base || location.pathname === `${base}/`)
      ? remembered.lastPlace({ accountId, workspaceId: workspace.id })
      : undefined;
  const pages = (
    <Routes>
      <Route
        index
        element={
          <Navigate
            state={last?.state}
            to={
              last?.to ??
              (general ? `${base}/c/${general.id}` : `${base}/channels`)
            }
            replace
          />
        }
      />
      <Route
        path="c/:channelId"
        element={
          <ConversationPage
            base={base}
            channels={channels}
            list={direct}
            {...chat}
          >
            <ChannelPage
              chatWithPerson={chatWithPerson}
              base={base}
              channels={channels}
              api={channelApi}
              onSaved={save}
              {...chat}
              ai={ai}
              help={summaries}
              newHelp={catchUps}
              ticketHelp={{
                members,
                inside: people.list,
                projects: projects.result,
                channels,
                api: tickets,
                ...drafts,
              }}
            />
          </ConversationPage>
        }
      >
        <Route path="people" element={null} />
        <Route path="t/:threadId" element={null} />
      </Route>
      <Route
        path="inbox"
        element={
          <InboxPage
            noteFor={noteFor}
            myRuns={tickets.myRuns}
            base={base}
            workspaceId={workspace.id}
            accountId={accountId}
            channels={channels}
            conversations={direct?.ok ? direct.conversations : []}
            mark={inbox?.mark}
            live={live}
            onSessionEnded={onSessionEnded}
          />
        }
      />
      <Route
        path="inbox/done"
        element={
          <DoneInboxPage
            noteFor={noteFor}
            live={live}
            base={base}
            workspaceId={workspace.id}
            accountId={accountId}
            channels={channels}
            conversations={direct?.ok ? direct.conversations : []}
            onSessionEnded={onSessionEnded}
          />
        }
      />
      <Route
        path="search"
        element={
          <SearchPage
            base={base}
            workspaceId={workspace.id}
            accountId={accountId}
            channels={channels}
            conversations={direct?.ok ? direct.conversations : []}
            members={members}
            direct={directApi}
            projects={listed}
            live={live}
            onSessionEnded={onSessionEnded}
          />
        }
      />
      <Route
        path="my-work"
        element={
          <MyWorkRoute
            workspace={workspace}
            members={members}
            inside={people.list}
            channels={channels}
            accountId={accountId}
            workspaceId={workspace.id}
            base={base}
            projects={projects.result}
            api={tickets}
            live={live}
          />
        }
      />
      <Route
        path="notifications"
        element={
          <NoticesPage
            choice={notices}
            send={setNoticeChoice}
            onSaved={(next) =>
              setNotices((live) => (live === notices ? next : live))
            }
          />
        }
      />
      <Route
        path="direct"
        element={
          <DirectPage
            owner={workspace.role === "owner"}
            places={places}
            outbox={outbox}
            writeToPerson={writeToPerson}
            base={base}
            workspaceId={workspace.id}
            accountId={accountId}
            api={directApi}
            list={direct}
            live={live}
            onSessionEnded={onSessionEnded}
          />
        }
      />
      <Route
        path="channels"
        element={
          <BrowseChannels
            accountId={accountId}
            workspaceId={workspace.id}
            base={base}
            channels={channels}
            api={channelApi}
            onSaved={save}
            createChannel={createChannel}
          />
        }
      />
      <Route
        path="p/:projectId"
        element={
          <ProjectPage
            accountId={accountId}
            workspaceId={workspace.id}
            members={members}
            inside={people.list}
            {...projectProps}
            changes={props.unsaved.projectChanges(workspace.id)}
            tickets={tickets}
            newTickets={newTickets}
            live={live}
          />
        }
      >
        <Route path="settings" element={null} />
        <Route
          path="board"
          element={<BoardPage {...ticketProps} forms={newTickets} />}
        >
          <Route path="t/:ticketId" element={null} />
        </Route>
      </Route>
      <Route
        path="p/:projectId/t/:ticketId"
        element={<TicketPage {...ticketProps} />}
      />
      <Route
        path="p/:projectId/t/:ticketId/changes/:number"
        element={
          <ChangesPage
            channels={channels}
            workspaceId={workspace.id}
            base={base}
            projects={projects.result}
            api={tickets}
            live={live}
            agentApi={agents}
            computerApi={computers}
            accountId={accountId}
          />
        }
      />
      <Route
        path="projects"
        element={
          <AllProjects
            {...projectProps}
            wanted={
              location.state?.createProject && visible?.length === 0
                ? location.key
                : undefined
            }
            createChannel={createChannel}
            onChannelSaved={save}
          />
        }
      />
      <Route
        path="members"
        element={
          <MembersPage
            welcome={settings.welcome}
            hasPassword={props.hasPassword}
            chatWithPerson={chatWithPerson}
            workspace={workspace}
            accountId={accountId}
            live={live}
            onSessionEnded={onSessionEnded}
            onStale={onStale}
            isHere={props.unsaved.isHere}
          />
        }
      />
      <Route
        path="computers"
        element={
          <ComputersPage
            base={base}
            workspace={workspace}
            accountId={accountId}
            live={live}
            onSessionEnded={onSessionEnded}
          />
        }
      />
      <Route
        path="computers/connect"
        element={
          <ConnectComputer
            base={base}
            workspace={workspace}
            accountId={accountId}
            onSessionEnded={onSessionEnded}
          />
        }
      />
      {/* No line in the menu yet, because nothing uses an AI service so far. */}
      <Route
        path="ai"
        element={
          <AIHelpPage
            workspace={workspace}
            members={members}
            accountId={accountId}
            live={live}
            onSessionEnded={onSessionEnded}
          />
        }
      />
      {/* The way here is in the workspace settings. The menu has no room for one more line. */}
      <Route
        path="tools"
        element={
          <ConnectedToolsPage
            draft={settings.tool}
            workspace={workspace}
            members={members}
            accountId={accountId}
            live={live}
            onSessionEnded={onSessionEnded}
          />
        }
      />
      <Route path="agents" element={<AgentsPage {...forAgents} />} />
      <Route path="agents/new" element={<CreateAgent {...forAgents} />} />
      <Route path="agents/:agentId" element={<AgentPage {...forAgents} />} />
      <Route
        path="agents/:agentId/edit"
        element={<EditAgent {...forAgents} />}
      />
      <Route
        path="skills"
        element={<SkillsPage {...forSkills} accountId={accountId} />}
      />
      <Route path="skills/new" element={<CreateSkill {...forSkills} />} />
      <Route path="skills/import" element={<SkillImport {...forSkills} />} />
      <Route path="skills/:skillId" element={<SkillPage {...forSkills} />} />
      <Route
        path="skills/:skillId/versions/:number"
        element={<SkillPage {...forSkills} />}
      />
      <Route
        path="skills/:skillId/versions/:number/compare/:other"
        element={<SkillPage {...forSkills} />}
      />
      <Route
        path="skills/:skillId/edit"
        element={<EditSkill {...forSkills} />}
      />
      <Route
        path="settings"
        element={
          workspace.role === "owner" ? (
            <WorkspaceSettings
              rename={settings.rename}
              hasPassword={props.hasPassword}
              workspace={workspace}
              api={props.api}
              onSaved={props.onSaved}
              isHere={props.unsaved.isHere}
              onStale={onStale}
            />
          ) : (
            // Also for an owner who becomes a member while this is open.
            <div className="stack">
              <WorkspaceTitle>Workspace settings</WorkspaceTitle>
              <h1>Workspace settings</h1>
              <OnlyOwners
                workspace={workspace}
                members={members}
                live={live}
                can="rename, export or delete it, and connect tools"
              />
            </div>
          )
        }
      />
      <Route
        path="invite"
        element={
          workspace.role === "owner" ? (
            <InvitePage
              workspace={workspace}
              accountId={accountId}
              say={(text) =>
                general && outbox.add({ channelId: general.id }, text)
              }
              onSessionEnded={onSessionEnded}
            />
          ) : (
            <Navigate to={`${base}/members`} replace /> // it says who can invite
          )
        }
      />
      <Route
        path="example"
        element={
          workspace.example ? (
            <ExamplePage
              base={base}
              general={general ? `${base}/c/${general.id}` : base}
              noProjects={visible?.length === 0}
              workspace={workspace}
              state={workspace.example}
              api={props.api}
              onSaved={props.onSaved}
              onStale={onStale}
            />
          ) : (
            // It was removed, here or in another window.
            <Navigate to={base} replace />
          )
        }
      />
      <Route path="*" element={<NotFound />} />
    </Routes>
  );
  const notice = workspace.role === "owner" && (
    <SafetyNet name="the notice about AI" size="line">
      <AINotice
        base={base}
        workspaceId={workspace.id}
        accountId={accountId}
        live={live}
        onSessionEnded={onSessionEnded}
      />
    </SafetyNet>
  );
  return props.frame(
    links,
    <>
      {notice}
      <FilesContext value={filesAt(workspace.id)}>
        <LastSeenContext value={seen}>
          <WhoToNameContext value={naming}>
            <LinksContext value={linkPlaces}>
              <TicketCardsContext value={ticketCards}>
                <RunTextsContext
                  value={(runId, kind) =>
                    props.unsaved.runTexts(workspace.id, runId, kind)
                  }
                >
                  <PictureConnection value={connection}>
                    <Confirmations outbox={outbox}>
                      <WorkspaceName value={workspaceName}>
                        <InboxStrip
                          base={base}
                          workspaceId={workspace.id}
                          accountId={accountId}
                          mark={inbox?.mark}
                          live={live}
                          onSessionEnded={onSessionEnded}
                        >
                          <Alone value={!!alone}>{pages}</Alone>
                        </InboxStrip>
                      </WorkspaceName>
                    </Confirmations>
                  </PictureConnection>
                </RunTextsContext>
              </TicketCardsContext>
            </LinksContext>
          </WhoToNameContext>
        </LastSeenContext>
      </FilesContext>
    </>,
    late,
  );
}

/** "was" is the workspace's name, if it was open here until now. */
export function WorkspaceNotFound({ was }: { was?: string }) {
  if (was)
    return (
      <>
        <title>{`${was} – Workngn`}</title>
        <h1>You are no longer in {was}</h1>
        <p>
          You left it, an owner removed you, or an owner deleted it. To come
          back, ask one of its owners for a new invite link.{" "}
          <Link to="/">See your workspaces</Link>
        </p>
      </>
    );
  return (
    <>
      <title>Workspace not found – Workngn</title>
      <h1>You can't open this workspace</h1>
      <p>
        It doesn't exist, or you don't belong to it.{" "}
        {!isLocal() &&
          "If it's your team's, ask one of its owners for an invite link. "}
        <Link to="/">See your workspaces</Link>
      </p>
    </>
  );
}

/** Keeps what AI services wrote for this person, and which services are chosen for it. */
function useAIHelp(props: Props, live: Live) {
  const { accountId, workspace, onSessionEnded } = props;
  const api = useMemo(
    () =>
      createAI(window.location.origin, workspace.id, accountId, onSessionEnded),
    [workspace.id, accountId, onSessionEnded],
  );
  const [summaries] = useState(() =>
    createSummaries(({ channelId, id }, to) =>
      api.summarize(channelId, id, to),
    ),
  );
  // A yes to one kind of text doesn't count for the other.
  const [catchUps] = useState(() =>
    createSummaries(({ channelId, after = 0 }, to) =>
      api.catchUp(channelId, after, to),
    ),
  );
  const [drafts] = useState(() =>
    props.unsaved.threadDrafts(workspace.id, api.draft),
  );
  useEffect(() => live.subscribe(summaries.apply), [live, summaries]);
  useEffect(() => live.subscribe(drafts.apply), [live, drafts]);
  useEffect(() => live.subscribe(catchUps.apply), [live, catchUps]);
  const chosen = useChosenService(api, "summaries", live);
  return {
    ai: api,
    summaries: { summaries, ...chosen } satisfies SummaryHelp,
    catchUps: { summaries: catchUps, ...chosen } satisfies SummaryHelp,
    drafts: { drafts, ...useChosenService(api, "drafts", live) },
  };
}

function useChosenService(api: AI, kind: AIKind, live: Live) {
  const [answer, onStale] = useChosen(api, kind, live);
  return { service: answer?.ok ? answer.use : undefined, onStale };
}
