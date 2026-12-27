import {
  type ReactNode,
  useCallback,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import {
  Link,
  Navigate,
  useLocation,
  useMatch,
  useNavigate,
  useNavigationType,
  useOutlet,
  useParams,
} from "react-router";
import { ChannelName } from "./ChannelName";
import { CreateHead } from "./CreateHead";
import type { Channel } from "./channels";
import {
  Button,
  Buttons,
  Card,
  ChoiceField,
  EmptyState,
  Field,
  ListRow,
  Note,
  nameInList,
  Scene,
  Waiting,
} from "./design";
import { focusOn } from "./focus";
import type { Live } from "./live";
import { Meanwhile } from "./Meanwhile";
import type { Members } from "./members";
import { newId } from "./messages";
import {
  type CreateChannel,
  channelNameHint,
  useChannelRequest,
  useChannelVisibility,
} from "./NewChannel";
import { CantShow, Loading } from "./NotLoaded";
import { channelNameProblem, nameProblem } from "./nameProblem";
import type { NewTickets } from "./newTickets";
import { PerhapsPrivate } from "./PerhapsPrivate";
import type { ChannelPeopleApi } from "./people";
import {
  type ProjectChanges,
  projectSaveMessage,
  type Typed,
} from "./projectChanges";
import { projectPrefix } from "./projectPrefix";
import {
  homeOf,
  type Project,
  type ProjectList,
  type Projects,
} from "./projects";
import { RowLink } from "./RowLink";
import type { Owner } from "./remembered";
import { ProjectLabels } from "./TicketLabels";
import { useAssignees } from "./TicketMore";
import { ProjectTickets } from "./TicketPages";
import type { Tickets } from "./tickets";
import { useAlone } from "./useAlone";
import { useOpen } from "./useOpen";
import { useSubmit } from "./useSubmit";
import { prefersBoard, ViewSwitch } from "./ViewSwitch";
import { WorkspaceTitle } from "./WorkspaceTitle";
import "./projects.css";

type Props = {
  base: string; // the workspace's address, such as "/w/123"
  channels: Channel[];
  result: ProjectList | undefined; // nothing until the first answer
  api: Projects;
  onSaved: (project: Project) => void;
};

const prefixHint =
  "2 to 6 letters from A to Z. Every ticket number starts with it, such as APP-12.";

function projectProblems({ name, prefix = "" }: Typed) {
  const nameError = name ? nameProblem(name, "project") : undefined;
  const prefixError =
    prefix && !/^[a-zA-Z]{2,6}$/.test(prefix.trim())
      ? "Use 2 to 6 letters from A to Z."
      : undefined;
  return { nameError, prefixError, invalid: !!(nameError || prefixError) };
}

type ListProps = Props & {
  wanted?: string | undefined;
  createChannel: CreateChannel;
  onChannelSaved: (channel: Channel) => void;
};

export function AllProjects(props: ListProps) {
  const alone = useAlone();
  const { base, channels, result } = props;
  const projects = result?.ok ? result.projects : [];
  const archived = projects.filter((one) => homeOf(one, channels)?.archived);
  const active = projects.filter((one) => !archived.includes(one));
  return (
    <div className="projects stack">
      <WorkspaceTitle>All projects</WorkspaceTitle>
      <CreateHead
        title="All projects"
        button="Create project"
        wanted={props.wanted}
        closed={
          result?.ok &&
          projects.length === 0 && (
            <EmptyState
              title="No projects yet"
              align="left"
              picture={<Scene name="empty-board" size="small" />}
            >
              A project holds your tickets.{" "}
              {!alone && "Everyone can create one. "}
              Choose a home channel for conversations about the tickets.
            </EmptyState>
          )
        }
      >
        {result?.ok
          ? (close) => (
              <CreateProject {...props} projects={projects} onCancel={close} />
            )
          : undefined}
      </CreateHead>
      <LoadProblem result={result} />
      {active.length > 0 && (
        <ProjectRows base={base} channels={channels} projects={active} />
      )}
      {archived.length > 0 && (
        <section>
          <h2>In archived channels</h2>
          <ProjectRows base={base} channels={channels} projects={archived} />
        </section>
      )}
    </div>
  );
}

type RowsProps = Pick<Props, "base" | "channels"> & { projects: Project[] };

function ProjectRows({ base, channels, projects }: RowsProps) {
  return (
    <Card>
      <ul>
        {projects.map((project) => {
          const home = homeOf(project, channels);
          return (
            <li key={project.id}>
              <ListRow
                href={`${base}/p/${project.id}`}
                link={RowLink}
                end={home && <ChannelName channel={home} />}
              >
                <span>
                  {project.prefix} <bdi>{project.name}</bdi>
                </span>
              </ListRow>
            </li>
          );
        })}
      </ul>
    </Card>
  );
}

function CreateProject(
  props: ListProps & { projects: Project[]; onCancel: () => void },
) {
  const { base, channels, api, onSaved, onCancel, projects } = props;
  const navigate = useNavigate();
  const here = useOpen();
  const active = channels.filter((channel) => !channel.archived);
  const [typed, setTyped] = useState<Typed>({});
  const [picked, setPicked] = useState("");
  const creating = picked === "new";
  // The home can't change later. If the channel is archived in the meantime, ask again.
  const home =
    creating || active.some((channel) => channel.id === picked) ? picked : "";
  const [channelName, setChannelName] = useState<string>();
  const name = typed.name ?? "";
  const suggested = name
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{M}\p{N}_-]+/gu, "-");
  const channel = channelName ?? suggested;
  const channelError = creating ? channelNameProblem(channel) : undefined;
  const createChannel = useChannelRequest(props.createChannel);
  // A live update can show our own project before its answer arrives.
  const [last, setLast] = useState({ id: "", home: "" });
  const prefix =
    typed.prefix ??
    projectPrefix(
      name,
      projects.filter((one) => one.id !== last.id),
    );
  const { nameError, prefixError, invalid } = projectProblems({
    name: typed.name,
    prefix,
  });
  const [field, setField] = useState<"channel" | "prefix" | undefined>();
  const { busy, problem, submit, forget } = useSubmit(
    async (text) => {
      setField(undefined);
      let homeChannelId = home;
      if (creating) {
        const result = await createChannel(text("channel"), text("who"));
        if (!result.ok) {
          setField("channel");
          return result;
        }
        if (!here.current) return { ok: false as const, message: "" };
        homeChannelId = result.channel.id;
        props.onChannelSaved(result.channel);
        setPicked(homeChannelId);
      }
      // Trying again after a lost answer uses the same ID for the same home.
      const id = last.home === homeChannelId ? last.id : newId();
      setLast({ id, home: homeChannelId });
      return api.create(
        {
          id,
          name: text("name"),
          prefix: text("prefix"),
          homeChannelId,
        },
        () => setField("prefix"),
      );
    },
    ({ project }) => {
      onSaved(project);
      navigate(`${base}/p/${project.id}`);
    },
  );
  const visibility = useChannelVisibility(busy);
  return (
    <form
      onSubmit={(event) =>
        invalid || channelError ? event.preventDefault() : submit(event)
      }
    >
      <h2>Create a project</h2>
      <Field
        label="Name"
        name="name"
        readOnly={busy}
        problem={nameError}
        onChange={(event) => setTyped({ ...typed, name: event.target.value })}
        autoComplete="off"
        required
      />
      <Field
        label="Prefix"
        name="prefix"
        readOnly={busy}
        hint={prefixHint}
        value={prefix}
        problem={prefixError ?? (field === "prefix" ? problem : undefined)}
        onChange={(event) => {
          if (field === "prefix") forget();
          setTyped({ ...typed, prefix: event.target.value });
        }}
        autoComplete="off"
        required
      />
      <ChoiceField
        label="Home channel"
        hint="Everyone who can see this channel can see the project. Each ticket you create in the project starts a conversation in the home channel. The home channel can't change later."
        value={home}
        disabled={busy}
        onChange={(event) => {
          if (field === "channel") forget();
          setPicked(event.target.value);
        }}
        required
      >
        <option value="" disabled>
          Choose a channel
        </option>
        {active.map((channel) => (
          <option key={channel.id} value={channel.id}>
            # {channel.name}
            {channel.private && " (private)"}
          </option>
        ))}
        <option value="new">New channel</option>
      </ChoiceField>
      {creating && (
        <>
          <Field
            label="Channel name"
            name="channel"
            hint={channelNameHint}
            value={channel}
            readOnly={busy}
            problem={
              channelError ?? (field === "channel" ? problem : undefined)
            }
            onChange={(event) => {
              forget();
              setChannelName(event.target.value);
            }}
            autoComplete="off"
            required
          />
          {visibility}
        </>
      )}
      {!field && problem && <Note kind="problem">{problem}</Note>}
      <Buttons>
        <Button
          type="submit"
          kind="main"
          aria-disabled={busy || invalid || !!channelError}
        >
          Create project
        </Button>
        <Button aria-disabled={busy} onClick={busy ? undefined : onCancel}>
          Cancel
        </Button>
        {busy && <Waiting>Creating…</Waiting>}
      </Buttons>
    </form>
  );
}

type PageProps = Props &
  Owner & {
    changes: ProjectChanges;
    tickets: Tickets;
    newTickets: NewTickets;
    members: Members;
    inside: ChannelPeopleApi["list"];
    live: Live;
  };

export function ProjectPage(props: PageProps) {
  const { channels, result, ...rest } = props;
  return (
    <FindProject base={props.base} channels={channels} result={result}>
      {(project, home) => (
        // The key starts every project afresh.
        <OpenProject key={project.id} project={project} home={home} {...rest} />
      )}
    </FindProject>
  );
}

/** The project of this address, or why it can't be shown. */
export function FindProject(
  props: Pick<Props, "base" | "channels" | "result"> & {
    children: (project: Project, home: Channel | undefined) => ReactNode;
  },
) {
  const { base, channels, result } = props;
  const { projectId } = useParams();
  if (!result?.ok) {
    return (
      <div className="projects">
        <LoadProblem result={result} />
      </div>
    );
  }
  const project = result.projects.find((one) => one.id === projectId);
  if (!project) {
    return (
      <div className="projects">
        <WorkspaceTitle>Project not found</WorkspaceTitle>
        <h1>This project doesn't exist</h1>
        <PerhapsPrivate what="a project" />
        <p>
          <Link to={`${base}/projects`}>See all projects</Link>
        </p>
      </div>
    );
  }
  return props.children(project, homeOf(project, channels));
}

type OpenProps = Omit<PageProps, "channels" | "result"> & {
  project: Project;
  home: Channel | undefined;
};

function OpenProject(props: OpenProps) {
  const { base, project, home, api, onSaved, changes } = props;
  const { pathname, search, state } = useLocation();
  const navigation = useNavigationType();
  const typed = useSyncExternalStore(changes.subscribe, () =>
    changes.read(project.id),
  );
  const assignees = useAssignees(
    props.members,
    props.inside,
    project.homeChannelId,
    home?.private,
  );
  const address = `${base}/p/${project.id}`;
  const heading = useRef<HTMLHeadingElement>(null);
  const settings = useMatch(`${address}/settings`);
  const outlet = useOutlet(heading);
  const board = !settings && outlet;
  const settingsLink = `${address}/settings${search}`;
  const fromBoard = state?.fromBoard;
  const beside = useMatch(`${address}/board/t/:ticketId`);
  const settingsRef = useCallback((form: HTMLDivElement | null) => {
    if (!form) return;
    return () => {
      if (form.contains(document.activeElement)) focusOn(heading.current);
    };
  }, []);
  const homeLink = home && (
    <Link to={`${base}/c/${home.id}`}>
      <ChannelName channel={home} />
    </Link>
  );
  const owner = { accountId: props.accountId, workspaceId: props.workspaceId };
  // Only a link inside the page leads on. Back, a filter and a saved address show the list that they name.
  if (
    navigation === "PUSH" &&
    pathname === address &&
    !search &&
    prefersBoard(owner, project.id)
  )
    return <Navigate to={`${address}/board`} state={{ ledOn: true }} replace />;
  return (
    <div
      className={
        beside ? "board-page board-beside" : board ? "board-page" : "projects"
      }
    >
      <header className="projects">
        {!beside && (
          <WorkspaceTitle>{`${nameInList(project.name)}${settings ? ", settings" : board ? ", board" : ""}`}</WorkspaceTitle>
        )}
        <h1 ref={heading}>{project.name}</h1>
        <p className="project-about">
          Tickets start with {project.prefix}.
          {homeLink && <> Talk about them in {homeLink}.</>}
        </p>
        <div
          role="status"
          className={home?.archived ? undefined : "w-hidden-text"}
        >
          {home?.archived && (
            <Note>
              The home channel is archived, so nobody can change this project or
              add tickets. Until someone restores {homeLink}, nobody can change
              these tickets.
            </Note>
          )}
        </div>
        <div className="project-views">
          <ViewSwitch address={address} owner={owner} projectId={project.id} />
          <Link
            className="w-button"
            to={settingsLink}
            state={{ fromBoard: settings ? fromBoard : !!board }}
            aria-current={settings ? "page" : undefined}
          >
            Project settings
          </Link>
        </div>
        {!settings && (hasTyped(typed) || typed.label) && (
          <Note>
            You have unsaved changes in the settings.{" "}
            <Link to={settingsLink} state={{ fromBoard: !!board }}>
              Return to settings
            </Link>
          </Note>
        )}
      </header>
      {settings ? (
        <>
          <Link
            className="settings-back"
            to={`${address}${fromBoard ? "/board" : ""}${search}`}
          >
            {fromBoard ? "Back to board" : "Back to list"}
          </Link>
          {home?.archived ? (
            <section>
              <h2>Name and prefix</h2>
              <p>
                <bdi>{project.name}</bdi> ({project.prefix})
              </p>
            </section>
          ) : (
            <div ref={settingsRef}>
              <ChangeProject
                project={project}
                typed={typed}
                api={api}
                onSaved={onSaved}
                changes={changes}
              />
            </div>
          )}
          <ProjectLabels
            api={props.tickets}
            live={props.live}
            projectId={project.id}
            address={address}
            owner={props}
            readOnly={!!home?.archived}
            changes={changes}
            saved={typed.label}
          />
        </>
      ) : (
        (board ?? (
          <ProjectTickets
            accountId={props.accountId}
            workspaceId={props.workspaceId}
            base={base}
            project={project}
            api={props.tickets}
            live={props.live}
            create={
              home?.archived
                ? undefined
                : { forms: props.newTickets, assignees }
            }
          />
        ))
      )}
    </div>
  );
}

const hasTyped = ({ name, prefix }: Typed) =>
  name !== undefined || prefix !== undefined;

/** What is left of a field after a save: only what they typed in the meantime. */
function left(
  field: "name" | "prefix",
  now: Typed,
  sent: Typed,
  saved: Project,
): Typed {
  const same = now[field] === sent[field];
  return {
    [field]: same ? undefined : now[field],
    [`${field}From`]: same ? undefined : saved[field],
  };
}

/** Whether someone else saved another text in this field after the person started theirs. */
function isOutdated(field: "name" | "prefix", typed: Typed, project: Project) {
  const text = typed[field]?.trim();
  const saved = project[field];
  return (
    text !== undefined &&
    typed[`${field}From`] !== saved &&
    (field === "prefix" ? text.toUpperCase() : text) !== saved
  );
}

type ChangeProps = Pick<PageProps, "api" | "onSaved" | "changes"> & {
  project: Project;
  typed: Typed;
};

function ChangeProject(props: ChangeProps) {
  const alone = useAlone();
  const { project, api, onSaved, changes, typed } = props;
  const { nameError, prefixError, invalid } = projectProblems(typed);
  const [saved, setSaved] = useState<Project>();
  const form = useRef<HTMLFormElement>(null);
  const { busy, problem, submit, forget } = useSubmit(
    async () => {
      setSaved(undefined);
      const { name, prefix, nameFrom, prefixFrom } = typed;
      const result = await api.change(project.id, {
        name,
        prefix,
        nameFrom,
        prefixFrom,
      });
      // What they typed in the meantime stays.
      if (result.ok) {
        const now = changes.read(project.id);
        changes.edit(project.id, {
          ...left("name", now, typed, result.project),
          ...left("prefix", now, typed, result.project),
        });
      }
      return result;
    },
    (result) => {
      onSaved(result.project);
      setSaved(result.project);
    },
  );
  const unsaved = hasTyped(typed);
  const type = (field: "name" | "prefix", text: string) => {
    setSaved(undefined);
    // The old text is nothing to save, unless a save is about to replace it.
    const same = text === project[field] && !busy;
    changes.edit(project.id, {
      [field]: same ? undefined : text,
      [`${field}From`]: same
        ? undefined
        : (typed[`${field}From`] ?? project[field]),
    });
  };
  const conflict = (field: "name" | "prefix") =>
    !busy && isOutdated(field, typed, project);
  const inConflict = conflict("name") || conflict("prefix");
  /** Shows what someone else saved in this field, above what the person typed. */
  const meanwhile = (field: "name" | "prefix") => {
    if (!conflict(field)) return null;
    const decide = (change: Typed) => {
      changes.edit(project.id, change);
      forget();
      // The buttons are gone.
      form.current?.querySelector<HTMLElement>(`[name=${field}]`)?.focus();
    };
    return (
      <Meanwhile
        says={`Someone else changed the ${field} while you were typing.`}
        onMine={() => decide({ [`${field}From`]: project[field] })}
        onTheirs={() =>
          decide({ [field]: undefined, [`${field}From`]: undefined })
        }
      >
        <p className="text">{project[field]}</p>
      </Meanwhile>
    );
  };
  return (
    <form
      ref={form}
      onSubmit={(event) =>
        inConflict || invalid ? event.preventDefault() : submit(event)
      }
    >
      <h2>Name and prefix</h2>
      {!alone && (
        <p className="quiet">
          Everyone who can see the home channel sees a new name or prefix.
        </p>
      )}
      {meanwhile("name")}
      <Field
        label={conflict("name") ? "Your name for it" : "Name"}
        name="name"
        value={typed.name ?? project.name}
        onChange={(event) => type("name", event.target.value)}
        problem={nameError}
        autoComplete="off"
        required
      />
      {meanwhile("prefix")}
      <Field
        label={conflict("prefix") ? "Your prefix" : "Prefix"}
        name="prefix"
        hint={`${prefixHint} It can't change once the project has a ticket.`}
        value={typed.prefix ?? project.prefix}
        onChange={(event) => type("prefix", event.target.value)}
        problem={prefixError}
        autoComplete="off"
        required
      />
      {problem && !inConflict && <Note kind="problem">{problem}</Note>}
      <Button
        type="submit"
        kind="main"
        aria-disabled={busy || inConflict || invalid}
      >
        Save changes
      </Button>
      <div aria-live="polite">
        {saved && !unsaved && (
          <Note kind="good">{projectSaveMessage(saved, project)}</Note>
        )}
      </div>
    </form>
  );
}

/** The page asks again by itself after a problem, see useAnswer. */
function LoadProblem({ result }: Pick<Props, "result">) {
  if (!result) return <Loading />;
  if (result.ok) return null;
  return (
    <CantShow title="The projects can't be shown" message={result.message} />
  );
}
