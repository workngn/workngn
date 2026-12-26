import {
  type ReactNode,
  useCallback,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import {
  Link,
  useMatch,
  useNavigate,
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
  Disclosure,
  EmptyState,
  Field,
  ListRow,
  Note,
  Scene,
} from "./design";
import { focusOn } from "./focus";
import type { Live } from "./live";
import { Meanwhile } from "./Meanwhile";
import type { Members } from "./members";
import { newId } from "./messages";
import { CantShow, Loading } from "./NotLoaded";
import { nameProblem } from "./nameProblem";
import type { NewTickets } from "./newTickets";
import type { ChannelPeopleApi } from "./people";
import type { ProjectChanges, Typed } from "./projectChanges";
import type { Project, ProjectList, Projects } from "./projects";
import { RowLink } from "./RowLink";
import { ProjectLabels } from "./TicketLabels";
import { ProjectTickets } from "./TicketPages";
import type { Tickets } from "./tickets";
import { useSubmit } from "./useSubmit";
import { ViewSwitch } from "./ViewSwitch";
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

function projectProblems({ name = "", prefix = "" }: Typed) {
  const nameError = nameProblem(name);
  const prefixError =
    prefix && !/^[a-zA-Z]{2,6}$/.test(prefix.trim())
      ? "Use 2 to 6 letters from A to Z."
      : undefined;
  return { nameError, prefixError, invalid: !!(nameError || prefixError) };
}

export function AllProjects(props: Props) {
  const { base, channels, result } = props;
  const projects = result?.ok ? result.projects : [];
  const archived = projects.filter((one) => homeOf(one, channels)?.archived);
  const active = projects.filter((one) => !archived.includes(one));
  return (
    <div className="projects stack">
      <title>All projects – Workngn</title>
      <CreateHead title="All projects" button="Create project">
        {result?.ok
          ? (close) => <CreateProject {...props} onCancel={close} />
          : undefined}
      </CreateHead>
      <LoadProblem result={result} />
      {result?.ok && projects.length === 0 && (
        <EmptyState
          title="No projects yet"
          align="left"
          picture={<Scene name="empty-board" size="small" />}
        >
          A project holds your team’s tickets. Everyone can create one, but you
          need a channel where your team talks about the tickets.
        </EmptyState>
      )}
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
                  {project.prefix} {project.name}
                </span>
              </ListRow>
            </li>
          );
        })}
      </ul>
    </Card>
  );
}

function CreateProject(props: Props & { onCancel: () => void }) {
  const { base, channels, api, onSaved, onCancel } = props;
  const navigate = useNavigate();
  const active = channels.filter((channel) => !channel.archived);
  const [typed, setTyped] = useState<Typed>({});
  const { nameError, prefixError, invalid } = projectProblems(typed);
  const [picked, setPicked] = useState("");
  // The home can't change later. So if the channel is archived in the meantime, ask again.
  const home = active.some((channel) => channel.id === picked) ? picked : "";
  // Trying again after a lost answer uses the same ID. Another home makes it another project.
  const last = useRef({ id: "", home: "" });
  const { busy, problem, submit } = useSubmit(
    (text) => {
      if (last.current.home !== home) last.current = { id: newId(), home };
      return api.create({
        id: last.current.id,
        name: text("name"),
        prefix: text("prefix"),
        homeChannelId: home,
      });
    },
    ({ project }) => {
      onSaved(project);
      navigate(`${base}/p/${project.id}`);
    },
  );
  return (
    <form
      onSubmit={(event) => (invalid ? event.preventDefault() : submit(event))}
    >
      <h2>Create a project</h2>
      <Field
        label="Name"
        name="name"
        problem={nameError}
        onChange={(event) => setTyped({ ...typed, name: event.target.value })}
        autoComplete="off"
        required
      />
      <Field
        label="Prefix"
        name="prefix"
        hint={prefixHint}
        problem={prefixError}
        onChange={(event) => setTyped({ ...typed, prefix: event.target.value })}
        autoComplete="off"
        required
      />
      <ChoiceField
        label="Home channel"
        hint="Everyone who can see this channel can see the project. Each ticket you create on the board starts a conversation in the home channel. The home channel can't change later."
        value={home}
        onChange={(event) => setPicked(event.target.value)}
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
      </ChoiceField>
      {problem && <Note kind="problem">{problem}</Note>}
      <Buttons>
        <Button type="submit" kind="main" aria-disabled={busy || invalid}>
          Create project
        </Button>
        <Button onClick={onCancel}>Cancel</Button>
      </Buttons>
    </form>
  );
}

type PageProps = Props & {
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
        <title>Project not found – Workngn</title>
        <h1>This project doesn't exist</h1>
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
  // Here and not in the form, because the form goes away while the home channel is archived.
  // Open from the start if something in there isn't saved.
  const [settings, setSettings] = useState(() =>
    hasTyped(changes.read(project.id)),
  );
  const { members, inside } = props;
  const assignees = useCallback(async () => {
    const all = await members.list();
    if (!all.ok || home?.private === false) return all;
    const here = await inside(project.homeChannelId);
    if (!here.ok) return here;
    const ids = new Set(here.people.map((one) => one.id));
    return {
      ok: true as const,
      members: all.members.filter((one) => ids.has(one.id)),
    };
  }, [members, inside, home?.private, project.homeChannelId]);
  const address = `${base}/p/${project.id}`;
  const heading = useRef<HTMLHeadingElement>(null);
  const board = useOutlet(heading);
  const beside = useMatch(`${address}/board/t/:ticketId`);
  const settingsRef = useCallback((details: HTMLDetailsElement | null) => {
    if (!details) return;
    return () => {
      if (details.contains(document.activeElement)) focusOn(heading.current);
    };
  }, []);
  const homeLink = home && (
    <Link to={`${base}/c/${home.id}`}>
      <ChannelName channel={home} />
    </Link>
  );
  return (
    <div
      className={
        beside ? "board-page board-beside" : board ? "board-page" : "projects"
      }
    >
      <header className="projects">
        {!beside && (
          <title>{`${project.name}${board ? ", board" : ""} – Workngn`}</title>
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
          <ViewSwitch address={address} />
          {!home?.archived && (
            <Disclosure
              ref={settingsRef}
              name="Project settings"
              open={settings}
              onToggle={(event) => setSettings(event.currentTarget.open)}
            >
              <ChangeProject
                project={project}
                api={api}
                onSaved={onSaved}
                changes={changes}
              />
              <ProjectLabels
                api={props.tickets}
                live={props.live}
                projectId={project.id}
              />
            </Disclosure>
          )}
        </div>
      </header>
      {board ?? (
        <ProjectTickets
          base={base}
          project={project}
          api={props.tickets}
          live={props.live}
          create={
            home?.archived ? undefined : { forms: props.newTickets, assignees }
          }
        />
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
};

function ChangeProject(props: ChangeProps) {
  const { project, api, onSaved, changes } = props;
  const read = () => changes.read(project.id);
  const typed = useSyncExternalStore(changes.subscribe, read);
  const { nameError, prefixError, invalid } = projectProblems(typed);
  const [saved, setSaved] = useState(false);
  const form = useRef<HTMLFormElement>(null);
  const { busy, problem, submit, forget } = useSubmit(
    async () => {
      setSaved(false);
      const result = await api.change(project.id, typed);
      // What they typed in the meantime stays.
      if (result.ok) {
        const now = read();
        changes.edit(project.id, {
          ...left("name", now, typed, result.project),
          ...left("prefix", now, typed, result.project),
        });
      }
      return result;
    },
    (result) => {
      onSaved(result.project);
      setSaved(true);
    },
  );
  const unsaved = hasTyped(typed);
  const type = (field: "name" | "prefix", text: string) => {
    setSaved(false);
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
      <h2>Change this project</h2>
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
        {saved && !unsaved && <Note kind="good">The changes are saved.</Note>}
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

/** The project's home, unless the list of channels is a moment behind. */
export function homeOf(project: Project, channels: Channel[]) {
  return channels.find((channel) => channel.id === project.homeChannelId);
}
