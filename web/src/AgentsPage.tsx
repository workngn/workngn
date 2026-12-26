import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router";
import type { AgentForms } from "./agentForms";
import {
  type Agent,
  type AgentList,
  type Agents,
  ownComputers,
  putAgent,
  sharedWords,
  stateWords,
} from "./agents";
import { CantShow, Loading } from "./NotLoaded";
import "./agents.css";
import { type ComputerList, createComputers, lastSeen } from "./computers";
import {
  AgentSign,
  AgentWord,
  Button,
  Card,
  EmptyState,
  Label,
  PersonSign,
  Scene,
} from "./design";
import type { Live } from "./live";
import { NotYet } from "./NotYet";
import type { Project } from "./projects";
import { useAnswer } from "./useAnswer";
import type { Workspace } from "./workspaces";

export type AgentProps = {
  base: string; // the workspace's address
  workspace: Workspace;
  accountId: string;
  live: Live;
  api: Agents;
  forms: AgentForms;
  /** The projects that people can work on. Missing until the server has answered. */
  projects: Project[] | undefined;
  onSessionEnded: () => void;
};

const isProblem = (result: AgentList) => !result.ok;

/** Keeps the list of agents up to date. "put" shows a changed agent at once. */
export function useAgents({ api, live }: AgentProps) {
  const [result, setResult, reload] = useAnswer<AgentList>(api.list, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        // An agent's state follows its computer. Removing a person archives their agents.
        const about = ["agents", "computers", "members", "reload", "back"];
        if (about.includes(news.kind)) reload();
      }),
    [live, reload],
  );
  function put(agent: Agent) {
    setResult((old) =>
      old?.ok ? { ...old, agents: putAgent(old.agents, agent) } : old,
    );
    reload();
  }
  return { result, put, reload };
}

const computersProblem = (result: ComputerList) => !result.ok;

/** The computers of this person that an agent can be on, kept up to date. */
export function useOwnComputers(props: AgentProps) {
  const { workspace, accountId, live, onSessionEnded } = props;
  const list = useMemo(
    () =>
      createComputers(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ).list,
    [workspace.id, accountId, onSessionEnded],
  );
  const [result, , reload] = useAnswer<ComputerList>(list, computersProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["computers", "reload", "back"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  if (!result?.ok) return { problem: result?.message };
  return {
    computers: ownComputers(result.computers, accountId),
    disconnected: result.computers.filter(
      (one) => one.ownerId === accountId && one.status === "disconnected",
    ),
  };
}

export function AgentsProblem({ message }: { message: string }) {
  return <CantShow title="The agents can't be shown" message={message} />;
}

/** Shows everyone's agents. */
export function AgentsPage(props: AgentProps) {
  const { base, workspace, accountId } = props;
  const { result } = useAgents(props);
  const { computers } = useOwnComputers(props);
  // Without a computer of their own, nobody can create an agent. So that comes first.
  const noComputer = computers?.length === 0;
  const [showArchived, setShowArchived] = useState(false);
  const agents = result?.ok ? result.agents : [];
  const archived = agents.filter((agent) => agent.archived);
  const inUse = agents.filter((agent) => !agent.archived);
  const create = (
    <Link className="w-button w-button-main" to={`${base}/agents/new`}>
      Create an agent
    </Link>
  );
  const rows = (list: Agent[]) => (
    <Card>
      <ul className="rows members">
        {list.map((agent) => (
          <AgentRow
            key={agent.id}
            agent={agent}
            address={`${base}/agents/${agent.id}`}
            mine={agent.ownerId === accountId}
            use={
              result?.ok && result.defaultId === agent.id
                ? "Your default agent"
                : sharedWords(agent, accountId)
            }
          />
        ))}
      </ul>
    </Card>
  );

  return (
    <div className="stack">
      <title>{`Agents of ${workspace.name} – Workngn`}</title>
      <div className="agents-head">
        <h1>Agents</h1>
        {inUse.length > 0 && create}
      </div>
      <NotYet />
      {!result && <Loading />}
      {result && !result.ok && <AgentsProblem message={result.message} />}
      {result?.ok && inUse.length === 0 && (
        <EmptyState
          align="left"
          title={archived.length > 0 ? "No agents in use" : "No agents yet"}
          picture={<Scene name="side-desk" size="small" />}
          action={
            noComputer ? (
              <Link
                className="w-button w-button-main"
                to={`${base}/computers/connect`}
              >
                Connect a computer
              </Link>
            ) : (
              create
            )
          }
        >
          {noComputer
            ? "An agent belongs to you and works on your own computer. Connect your computer first, then create the agent."
            : "An agent belongs to you and works on your own computer."}
        </EmptyState>
      )}
      {inUse.length > 0 && rows(inUse)}
      {archived.length > 0 && (
        <>
          <div>
            <Button onClick={() => setShowArchived(!showArchived)}>
              {showArchived ? "Hide archived agents" : "Show archived agents"}
            </Button>
          </div>
          {showArchived && rows(archived)}
        </>
      )}
    </div>
  );
}

function AgentRow(props: {
  agent: Agent;
  address: string;
  mine: boolean;
  use?: string; // whether this person can use it
}) {
  const { agent, address, mine } = props;
  return (
    <li>
      <div className="agents-about">
        <AgentSign name={agent.name} />
        <div>
          <span className="agents-name">
            <Link to={address}>{agent.name}</Link> <AgentWord />
          </span>
          <Owner agent={agent} mine={mine} />
          {props.use && <p className="agents-use quiet">{props.use}</p>}
        </div>
      </div>
      <AgentState agent={agent} />
      {mine && !agent.archived && agent.status === "needs_computer" && (
        <Link className="w-button" to={`${address}/edit`}>
          <span>
            Choose a computer
            <span className="w-hidden-text"> for {agent.name}</span>
          </span>
        </Link>
      )}
    </li>
  );
}

/** Two people may have an agent with the same name, so its owner always stands next to it. */
export function Owner({ agent, mine }: { agent: Agent; mine: boolean }) {
  return (
    <span className="agents-owner quiet">
      <PersonSign name={agent.ownerName} small />
      <span>
        {agent.ownerName}
        {mine && " (you)"}
      </span>
    </span>
  );
}

export function AgentState({ agent }: { agent: Agent }) {
  const { words, kind, icon } = stateWords(agent);
  return (
    <span className="agents-state">
      <Label kind={kind} icon={icon}>
        {words}
      </Label>
      {!agent.archived && agent.status === "offline" && (
        <span className="quiet">{lastSeen(agent, new Date())}</span>
      )}
    </span>
  );
}
