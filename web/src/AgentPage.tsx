import {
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
import { type Agent, type Agents, usableAgents } from "./agents";
import { agentTextWarning } from "./agentTextWarning";
import { createComputers, toolNames } from "./computers";
import { archiveAgent } from "./confirmationWords";
import { DefaultAgent } from "./DefaultAgent";
import {
  AgentSign,
  AgentWord,
  Button,
  Buttons,
  Card,
  Fact,
  Note,
  Question,
  SendButton,
} from "./design";
import { FocusHeading } from "./FocusHeading";
import { levelName, modelName } from "./models";
import { Loading } from "./NotLoaded";
import { NotYet } from "./NotYet";
import { runnerName } from "./runnerName";
import { goneWords } from "./secrets";
import { useComputers } from "./TicketRuns";

/** Everything about one agent. Only its owner gets buttons. */
export function AgentPage(props: AgentProps) {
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
  const cameFrom: unknown = useLocation().state; // the form says what it did
  const [message, setMessage] = useState(
    typeof cameFrom === "string" ? cameFrom : "",
  );
  const [shared, setShared] = useState(""); // said beside the form for sharing
  // The browser keeps it for a reload. By then it's old news.
  const navigate = useNavigate();
  useEffect(() => {
    if (cameFrom) navigate(".", { replace: true });
  }, [cameFrom, navigate]);
  const agent = result?.ok && result.agents.find((one) => one.id === agentId);
  const runner = runnerName(
    computers.find((one) => agent && one.id === agent.computerId),
  );

  function changed(now: Agent) {
    put(now);
    setShared("");
    setMessage(`You ${now.archived ? "archived" : "restored"} ${now.name}.`);
    heading.current?.focus(); // the button that had the focus is gone
  }

  return (
    <div className="stack">
      <title>{`${agent ? agent.name : "Agent"} – ${workspace.name} – Workngn`}</title>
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
            <div className="agents-said" aria-live="polite">
              {message && <Note kind="good">{message}</Note>}
            </div>
          </div>
          <NotYet />
          {!agent.archived && (
            <AgentSteps
              {...props}
              key={`${agent.id} ${agent.computerId}`}
              agent={agent}
            />
          )}
          <Card>
            <Fact name="Owner">
              <Owner agent={agent} mine={agent.ownerId === accountId} />
            </Fact>
            <Fact name="Computer">
              {agent.status === "needs_computer"
                ? `None. ${agent.computerName} was disconnected.`
                : agent.computerName}
            </Fact>
            <Fact name="Coding tool">{toolNames[agent.tool]}</Fact>
            <Fact name="Model">{modelName(agent.model)}</Fact>
            <Fact name="Thinking level">{levelName(agent.level)}</Fact>
            <Fact name="State">
              <AgentState agent={agent} />
            </Fact>
            <Fact name="Instructions">
              <span className="agents-instructions">
                {agent.instructions || "None yet"}
              </span>
            </Fact>
            <p className="agents-warning quiet">{agentTextWarning}</p>
          </Card>
          {agent.ownerId === accountId && (
            <Actions
              agent={agent}
              unsaved={!busy && Object.values(typed).some(Boolean)}
              problem={problems.other}
              api={api}
              edit={`${base}/agents/${agent.id}/edit`}
              secretsGone={goneWords(workspace, "Its")}
              onAsk={() => {
                setMessage("");
                setShared("");
              }}
              onChanged={changed}
            />
          )}
          {agent.ownerId === accountId && (
            <AgentTakeOut
              key={`take out ${agent.id}`}
              agent={agent}
              api={api}
            />
          )}
          {result?.ok && usableAgents([agent], accountId).length > 0 && (
            <DefaultAgent
              agent={agent}
              chosen={result.defaultId === agent.id}
              api={api}
              onChanged={reload}
            />
          )}
          <AgentFolders
            {...props}
            runner={runner}
            key={`${agent.id} ${agent.computerId}`}
            agent={agent}
          />
          <AgentWorkspace
            key={`${agent.id} workspace`}
            agent={agent}
            mine={agent.ownerId === accountId}
            api={api}
            onChanged={put}
          />
          {agent.ownerId === accountId &&
            !agent.archived &&
            agent.tool === "claude" && ( // no other coding tool can use them yet
              <AgentTools
                {...props}
                key={`tools ${agent.id}`}
                agent={agent}
                runner={runner}
              />
            )}
          <AgentSkills {...props} key={`skills ${agent.id}`} agent={agent} />
          {workspace.agentSecrets &&
            agent.ownerId === accountId &&
            !agent.archived && (
              <AgentSecrets
                {...props}
                key={`secrets ${agent.id}`}
                agent={agent}
              />
            )}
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
        </>
      )}
      <div aria-live="polite">
        {shared && <Note kind="good">{shared}</Note>}
      </div>
      <p>
        <Link className="w-button w-button-quiet" to={`${base}/agents`}>
          See all agents
        </Link>
      </p>
    </div>
  );
}

function Actions(props: {
  agent: Agent;
  api: Agents;
  edit: string;
  secretsGone: string; // what to say about them before archiving
  unsaved: boolean; // something typed in the form to edit it
  problem?: string; // why they weren't saved, if someone tried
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
    <>
      {props.unsaved && (
        <Note kind={props.problem ? "problem" : "plain"}>
          You have changes to this agent that aren't saved. {props.problem}{" "}
          <Link to={props.edit}>See your changes</Link>
        </Note>
      )}
      <Buttons>
        <Link className="w-button" to={props.edit}>
          Edit agent
        </Link>
        <Button ref={opener} onClick={ask}>
          Archive agent
        </Button>
      </Buttons>
    </>
  );
}
