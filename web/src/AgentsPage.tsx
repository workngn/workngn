import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router";
import type { AgentForms } from "./agentForms";
import {
  type Agent,
  type AgentList,
  type Agents,
  defaultFirst,
  ownComputers,
  putAgent,
  sharedWords,
  stateWords,
  usableAgents,
} from "./agents";
import { departedOwner } from "./confirmationWords";
import { CantShow, Loading } from "./NotLoaded";
import "./agents.css";
import { type ComputerList, createComputers, lastSeen } from "./computers";
import {
  AgentSign,
  AgentWord,
  Button,
  Card,
  ChoiceField,
  EmptyState,
  FindRows,
  holdsWords,
  Label,
  nameInList,
  PersonSign,
  rowsToSearch,
  Scene,
} from "./design";
import { rowOrder } from "./directList";
import { KeepListRow } from "./KeepListRow";
import type { Live } from "./live";
import type { Project } from "./projects";
import { useAnswer } from "./useAnswer";
import { sectionPlace, useReturnToRow, useSavedList } from "./useListPlace";
import { useMemberIds } from "./useMemberIds";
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

export function agentGroups(
  agents: Agent[],
  search: string,
  accountId: string,
  defaultId?: string,
) {
  const matches = agents
    .filter((agent) =>
      holdsWords(`${agent.name} ${agent.ownerName}`, search.trim()),
    )
    .sort(
      (a, b) =>
        a.name.localeCompare(b.name) || a.ownerName.localeCompare(b.ownerName),
    );
  const usable = defaultFirst(usableAgents(matches, accountId), defaultId);
  const allowed = new Set(usable);
  const all = [...usable, ...matches.filter((agent) => !allowed.has(agent))];
  return {
    all,
    usable,
    yours: all.filter((agent) => agent.ownerId === accountId),
    needs: all.filter(
      (agent) => !agent.archived && agent.status === "needs_computer",
    ),
  };
}

/** Shows everyone's agents. */
export function AgentsPage(props: AgentProps) {
  const { base, workspace, accountId } = props;
  const { result } = useAgents(props);
  const { computers, problem } = useOwnComputers(props);
  // Without a computer of their own, nobody can create an agent. So that comes first.
  const noComputer = computers?.length === 0;
  const [place, keep] = useSavedList({ accountId, workspaceId: workspace.id });
  const [showArchived, setShowArchived] = useState(
    place?.showArchived ?? false,
  );
  const [search, setSearch] = useState(place?.agentSearch ?? "");
  const [choice, setChoice] = useState(place?.agentChoice ?? "all");
  const [order, setOrder] = useState(place?.agentOrder ?? []);
  const agents = result?.ok ? result.agents : [];
  const [many, setMany] = useState(!!search || choice !== "all");
  if (!many && agents.length >= rowsToSearch) setMany(true);
  const groups = agentGroups(
    agents,
    search,
    accountId,
    result?.ok ? result.defaultId : undefined,
  );
  const selected = groups[choice as keyof typeof groups];
  const matches = rowOrder(selected, order);
  if (result?.ok && matches.some((agent, i) => order[i] !== agent.id))
    setOrder(matches.map((agent) => agent.id));
  const archived = matches.filter((agent) => agent.archived);
  const inUse = matches.filter((agent) => !agent.archived);
  useReturnToRow(sectionPlace(place, inUse, archived), result?.ok === true);
  const filtered = !!search || choice !== "all";
  const members = useMemberIds(props, showArchived && archived.length > 0);
  const active = agents.some((agent) => !agent.archived);
  const empty = result?.ok && !filtered && !active;
  function change(text: string, filter: string) {
    setSearch(text);
    setChoice(filter);
    setOrder([]);
  }
  const create = (
    <Link className="w-button w-button-main" to={`${base}/agents/new`}>
      Create an agent
    </Link>
  );
  const rows = (list: Agent[]) => (
    <Card>
      <ul className="rows members">
        {list.map((agent, index) => (
          <AgentRow
            key={agent.id}
            index={index + (agent.archived ? inUse.length : 0)}
            agent={agent}
            address={`${base}/agents/${agent.id}`}
            mine={agent.ownerId === accountId}
            use={
              agent.archived
                ? departedOwner("agent", agent.ownerId, members)
                : result?.ok && result.defaultId === agent.id
                  ? "Your default agent"
                  : sharedWords(agent, accountId)
            }
          />
        ))}
      </ul>
    </Card>
  );

  return (
    <div
      className="stack channel-list"
      onClickCapture={keep({
        agentSearch: search,
        agentChoice: choice,
        agentOrder: order,
        showArchived,
      })}
    >
      <KeepListRow items={agents} />
      <title>{`Agents of ${nameInList(workspace.name)} – Workngn`}</title>
      <div className="w-page-head">
        <h1>Agents</h1>
        {workspace.role === "member" && (
          <Link to={`${base}/ai`}>Your use of agents</Link>
        )}
        {active && create}
      </div>
      {!result && <Loading />}
      {result && !result.ok && <AgentsProblem message={result.message} />}
      {many && result?.ok && (
        <FindRows
          label="Find an agent"
          value={search}
          onType={(text) => change(text, choice)}
          count={matches.length}
          all={agents.length}
          words={["agent", "agents"]}
          onClear={filtered ? () => change("", "all") : undefined}
        >
          <ChoiceField
            label="Show"
            value={choice}
            onChange={(event) => change(search, event.target.value)}
          >
            <option value="all">All ({groups.all.length})</option>
            <option value="usable">You can use ({groups.usable.length})</option>
            <option value="yours">Yours ({groups.yours.length})</option>
            <option value="needs">
              Needs a computer ({groups.needs.length})
            </option>
          </ChoiceField>
        </FindRows>
      )}
      {empty && !computers && !problem && <Loading />}
      {empty && problem && (
        <CantShow title="Your computers can't be shown" message={problem} />
      )}
      {empty && computers && (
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
            <Button
              aria-expanded={showArchived}
              onClick={() => setShowArchived(!showArchived)}
            >
              {showArchived
                ? "Hide archived agents"
                : `Show archived agents (${archived.length})`}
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
  index: number;
  address: string;
  mine: boolean;
  use?: string; // whether this person can use it
}) {
  const { agent, address, mine } = props;
  return (
    <li
      data-list-row={agent.id}
      data-archived={agent.archived}
      data-index={props.index}
    >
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
