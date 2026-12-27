import {
  type ReactNode,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { flushSync } from "react-dom";
import { Link, useLocation, useNavigate, useParams } from "react-router";
import { AgentFolders } from "./AgentFolders";
import { AgentSecrets } from "./AgentSecrets";
import { AgentSkills } from "./AgentSkills";
import { AgentSteps } from "./AgentSteps";
import {
  type AgentProps,
  AgentState,
  AgentsProblem,
  Owner,
  useAgents,
} from "./AgentsPage";
import { AgentTakeOut } from "./AgentTakeOut";
import { AgentTools } from "./AgentTools";
import { AgentUsers } from "./AgentUsers";
import { AgentWorkspace } from "./AgentWorkspace";
import { type Agent, type Agents, sharedWords, usableAgents } from "./agents";
import { agentTextWarning } from "./agentTextWarning";
import { createComputers, toolNames } from "./computers";
import { archiveAgent, departedOwner } from "./confirmationWords";
import { DefaultAgent } from "./DefaultAgent";
import {
  AgentSign,
  AgentWord,
  Button,
  Card,
  Fact,
  Note,
  nameInList,
  Question,
  SendButton,
} from "./design";
import { FocusHeading } from "./FocusHeading";
import { focusOn } from "./focus";
import { levelName, modelName } from "./models";
import { Loading } from "./NotLoaded";
import { NotYet, WhoEdits } from "./NotYet";
import { runnerName } from "./runnerName";
import { goneWords } from "./secrets";
import { useComputers } from "./TicketRuns";
import { useAlone } from "./useAlone";
import { useMemberIds } from "./useMemberIds";
import { useNarrow } from "./useNarrow";

/** Everything about one agent. Only its owner gets buttons. */
export function AgentPage(props: AgentProps) {
  const alone = useAlone();
  const { api, base, forms, workspace, accountId, onSessionEnded } = props;
  const computerApi = useMemo(
    () =>
      createComputers(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const computers = useComputers(computerApi, props.live);
  const { agentId = "" } = useParams();
  const { typed, busy, problems } = useSyncExternalStore(forms.subscribe, () =>
    forms.read(agentId),
  );
  const { result, put, reload } = useAgents(props);
  const heading = useRef<HTMLHeadingElement>(null);
  const { state: cameFrom } = useLocation(); // the form says what it did
  const fromRun = cameFrom?.fromRun;
  const [message, setMessage] = useState<string>(cameFrom?.message ?? "");
  const [shared, setShared] = useState(""); // said beside the form for sharing
  // The browser keeps it for a reload. By then it's old news.
  const navigate = useNavigate();
  useEffect(() => {
    if (cameFrom?.message) navigate(".", { replace: true, state: { fromRun } });
  }, [cameFrom, fromRun, navigate]);
  const agent = result?.ok && result.agents.find((one) => one.id === agentId);
  const computer = computers.find(
    (one) => agent && one.id === agent.computerId,
  );

  const members = useMemberIds(props, !!agent && agent.archived);
  const departure = agent && departedOwner("agent", agent.ownerId, members);
  const mine = !!agent && agent.ownerId === accountId;
  const edit = `${base}/agents/${agentId}/edit`;
  const unsaved = !busy && Object.values(typed).some(Boolean); // typed in the form to edit it

  function changed(now: Agent) {
    put(now);
    setShared("");
    setMessage(`You ${now.archived ? "archived" : "restored"} ${now.name}.`);
    heading.current?.focus(); // the button that had the focus is gone
  }

  return (
    <div className="stack">
      <title>{`${agent ? nameInList(agent.name) : "Agent"} – ${nameInList(workspace.name)} – Workngn`}</title>
      {!result && <Loading />}
      {result && !result.ok && <AgentsProblem message={result.message} />}
      {result?.ok && !agent && (
        <FocusHeading>This agent doesn't exist</FocusHeading>
      )}
      {agent && (
        <>
          <div>
            <div className="agents-title">
              <AgentSign name={agent.name} />
              <FocusHeading ref={heading}>
                {agent.name} <AgentWord />
              </FocusHeading>
            </div>
            <div className="agents-title-info">
              <AgentState agent={agent} />
              <Owner agent={agent} mine={mine} />
              {sharedWords(agent, accountId)}
              {mine && !agent.archived && (
                <Link className="w-button" to={edit} state={{ fromRun }}>
                  Edit agent
                </Link>
              )}
              {!mine && !agent.archived && (
                <span>Only {agent.ownerName} can edit this agent.</span>
              )}
              {fromRun && (
                <Link to={fromRun.address}>Back to run {fromRun.number}</Link>
              )}
            </div>
            {agent.archived && departure && <p>{departure}</p>}
            {mine && !agent.archived && unsaved && (
              <div className="agents-unsaved">
                <Note kind={problems.other ? "problem" : "plain"}>
                  You have changes to this agent that aren't saved.{" "}
                  {problems.other}{" "}
                  <Link to={edit} state={{ fromRun }}>
                    See your changes
                  </Link>
                </Note>
              </div>
            )}
            <div className="agents-said" aria-live="polite">
              {message && <Note kind="good">{message}</Note>}
            </div>
          </div>
          {agent.archived || <NotYet computer={computer} tool={agent.tool} />}
          <WhoEdits
            ownerName={mine ? undefined : agent.ownerName}
            archived={agent.archived}
          />
          <AgentParts key={agent.id}>
            {!agent.archived && (
              <AgentSteps
                {...props}
                key={`steps ${agent.computerId}`}
                agent={agent}
              />
            )}
            <section className="agents-users">
              <h2>About this agent</h2>
              <Card>
                <Fact name="Computer">
                  {agent.status === "needs_computer"
                    ? `None. ${agent.computerName} was disconnected.`
                    : agent.computerName}
                </Fact>
                <Fact name="Coding tool">{toolNames[agent.tool]}</Fact>
                <Fact name="Model">{modelName(agent.model)}</Fact>
                <Fact name="Thinking level">{levelName(agent.level)}</Fact>
              </Card>
              {result?.ok && usableAgents([agent], accountId).length > 0 && (
                <DefaultAgent
                  agent={agent}
                  chosen={result.defaultId === agent.id}
                  api={api}
                  onChanged={reload}
                />
              )}
            </section>
            <section className="agents-users">
              <h2>Instructions</h2>
              <Card>
                <Instructions text={agent.instructions} />
                <p className="agents-warning quiet">
                  {agentTextWarning(alone)}
                </p>
              </Card>
            </section>
            <AgentUsers
              {...props}
              key={agent.id}
              agent={agent}
              onChanged={(now, what) => {
                put(now);
                setMessage("");
                setShared(what);
              }}
            />
            <div className="agents-shared" aria-live="polite">
              {shared && <Note kind="good">{shared}</Note>}
            </div>
            <AgentFolders
              {...props}
              computer={computer}
              key={`folders ${agent.computerId}`}
              agent={agent}
            />
            <AgentWorkspace
              key={`${agent.id} workspace`}
              agent={agent}
              mine={mine}
              api={api}
              onChanged={put}
            />
            {mine && !agent.archived && (
              <AgentTools
                {...props}
                computer={computer}
                key={`tools ${agent.id}`}
                agent={agent}
                runner={runnerName(computer)}
              />
            )}
            <AgentSkills {...props} key={`skills ${agent.id}`} agent={agent} />
            {workspace.agentSecrets && mine && !agent.archived && (
              <AgentSecrets
                {...props}
                key={`secrets ${agent.id}`}
                agent={agent}
              />
            )}
            {mine && (
              <AgentTakeOut
                key={`take out ${agent.id}`}
                agent={agent}
                api={api}
              />
            )}
            {mine && (
              <section className="agents-users">
                <h2>Archiving</h2>
                <Actions
                  agent={agent}
                  api={api}
                  secretsGone={goneWords(workspace, "Its")}
                  onAsk={() => {
                    setMessage("");
                    setShared("");
                  }}
                  onChanged={changed}
                />
              </section>
            )}
          </AgentParts>
        </>
      )}
      <p>
        <Link
          className="w-button w-button-quiet"
          to={`${base}/agents`}
          state={cameFrom?.listPlace ? cameFrom : undefined}
        >
          See all agents
        </Link>
      </p>
    </div>
  );
}

function Actions(props: {
  agent: Agent;
  api: Agents;
  secretsGone: string; // what to say about them before archiving
  onAsk: () => void;
  onChanged: (agent: Agent) => void;
}) {
  const { agent, api } = props;
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);

  /** Closes the question, and puts the focus back on the button that opened it. */
  function stop() {
    flushSync(() => setAsking(false));
    opener.current?.focus();
  }
  function done(result: { agent: Agent }) {
    setAsking(false);
    props.onChanged(result.agent);
  }

  if (agent.archived) {
    return (
      <SendButton send={() => api.restore(agent.id)} onDone={done}>
        Restore agent
      </SendButton>
    );
  }
  if (asking) {
    return (
      <Question
        text={archiveAgent(agent.name)}
        detail={props.secretsGone}
        keep="Keep agent"
        onKeep={stop}
      >
        <SendButton
          kind="danger"
          send={() => api.archive(agent.id)}
          onDone={done}
        >
          Archive agent
        </SendButton>
      </Question>
    );
  }
  function ask() {
    setAsking(true);
    props.onAsk(); // what happened before doesn't belong beside the question
  }
  return (
    <div>
      <Button ref={opener} onClick={ask}>
        Archive agent
      </Button>
    </div>
  );
}

function Instructions({ text }: { text: string }) {
  const start = useRef<HTMLDivElement>(null);
  const preview = useRef<HTMLDivElement>(null);
  const lines = text.split("\n");
  const [wrapped, setWrapped] = useState(0);
  // A single paragraph can also fill several screens, especially on a phone.
  useEffect(() => {
    const element = preview.current;
    if (!element || lines.length > 8) return;
    const observer = new ResizeObserver(() => {
      if (!element.clientHeight) return;
      const height = Number.parseFloat(getComputedStyle(element).lineHeight);
      setWrapped(Math.round(element.scrollHeight / height));
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [lines.length]);
  const count =
    lines.length > 8 ? lines.length : Math.max(lines.length, wrapped);
  return (
    <div ref={start} className="agent-text">
      <div className="agent-preview">
        <div className="agents-instructions" ref={preview}>
          {text ? lines.slice(0, 8).join("\n") : "None yet"}
        </div>
      </div>
      {count > 8 && (
        <details
          onToggle={(event) => {
            if (!event.currentTarget.open && start.current) {
              focusOn(start.current);
              start.current.scrollIntoView();
            }
          }}
        >
          <summary>
            <span>Show all instructions ({count} lines)</span>
            <span>Show fewer instructions</span>
          </summary>
          <div className="agents-instructions">{text}</div>
        </details>
      )}
    </div>
  );
}

/** Some sections only appear once their own request finishes. Follow the headings
 * themselves so this list never needs its own rules for who can see a section. */
function AgentParts({ children }: { children: ReactNode }) {
  const content = useRef<HTMLDivElement>(null);
  const narrow = useNarrow();
  const [open, setOpen] = useState(false);
  const [parts, setParts] = useState<string[]>([]);
  const { hash, state, key } = useLocation();
  useEffect(() => {
    const page = content.current;
    if (!page) return;
    const read = () => {
      const names = [];
      for (const heading of page.querySelectorAll(":scope > section > h2")) {
        const name = heading.textContent;
        const section = heading.parentElement;
        if (!section || !name) continue;
        section.id = partId(name);
        names.push(name);
      }
      setParts(names);
    };
    read();
    const observer = new MutationObserver(read);
    observer.observe(page, { childList: true });
    return () => observer.disconnect();
  }, []);
  const reached = useRef<string>(undefined);
  useEffect(() => {
    if (!hash || reached.current === key) return;
    const name = parts.find((name) => `#${partId(name)}` === hash);
    if (!name) return;
    const heading = document.getElementById(partId(name))?.querySelector("h2");
    if (!heading) return;
    reached.current = key;
    focusOn(heading);
    heading.scrollIntoView();
  }, [hash, key, parts]);
  return (
    <div className="agent-parts">
      <nav aria-label="On this page">
        {narrow ? (
          <Button aria-expanded={open} onClick={() => setOpen(!open)}>
            On this page
          </Button>
        ) : (
          <strong>On this page</strong>
        )}
        {(!narrow || open) &&
          parts.map((name) => (
            <Link
              key={name}
              to={`#${partId(name)}`}
              state={state}
              onClick={() => setOpen(false)}
            >
              {name}
            </Link>
          ))}
      </nav>
      <div className="stack" ref={content}>
        {children}
      </div>
    </div>
  );
}

const partId = (name: string) => name.toLowerCase().replaceAll(" ", "-");
