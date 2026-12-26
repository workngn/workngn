import { useEffect, useMemo, useRef, useState } from "react";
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
import { CantShow, Loading } from "./NotLoaded";
import "./agents.css";
import { type ComputerList, createComputers, lastSeen } from "./computers";
import {
  AgentSign,
  AgentWord,
  Button,
  Card,
  EmptyState,
  forSearch,
  Label,
  PersonSign,
  Scene,
} from "./design";
import { rowOrder } from "./directList";
import { KeepListRow, ListFilters } from "./ListFilters";
import type { Live } from "./live";
import { NotYet } from "./NotYet";
import type { Project } from "./projects";
import { useAnswer } from "./useAnswer";
import { useReturnToRow, useSavedList } from "./useListPlace";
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
  const words = forSearch(search.trim()).split(/\s+/);
  const matches = agents
    .filter((agent) => {
      const name = forSearch(`${agent.name} ${agent.ownerName}`);
      return words.every((word) => name.includes(word));
    })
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
  const { computers } = useOwnComputers(props);
  // Without a computer of their own, nobody can create an agent. So that comes first.
  const noComputer = computers?.length === 0;
  const [place, keep] = useSavedList({ accountId, workspaceId: workspace.id });
  useReturnToRow(place, result?.ok === true);
  const [showArchived, setShowArchived] = useState(
    place?.showArchived ?? false,
  );
  const [search, setSearch] = useState(place?.agentSearch ?? "");
  const [choice, setChoice] = useState(place?.agentChoice ?? "all");
  const [order, setOrder] = useState(place?.agentOrder ?? []);
  const field = useRef<HTMLInputElement>(null);
  const agents = result?.ok ? result.agents : [];
  const [many, setMany] = useState(!!search || choice !== "all");
  if (!many && agents.length > 8) setMany(true);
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
  const active = agents.some((agent) => !agent.archived);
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
      <title>{`Agents of ${workspace.name} – Workngn`}</title>
      <div className="w-page-head">
        <h1>Agents</h1>
        {active && create}
      </div>
      <NotYet />
      {!result && <Loading />}
      {result && !result.ok && <AgentsProblem message={result.message} />}
      {many && result?.ok && (
        <ListFilters
          field={field}
          label="Find an agent"
          search={search}
          choiceLabel="Show agents"
          choice={choice}
          onChange={change}
          result={matches.length === 1 ? "1 agent" : `${matches.length} agents`}
        >
          <option value="all">All ({groups.all.length})</option>
          <option value="usable">You can use ({groups.usable.length})</option>
          <option value="yours">Yours ({groups.yours.length})</option>
          <option value="needs">
            Needs a computer ({groups.needs.length})
          </option>
        </ListFilters>
      )}
      {result?.ok && matches.length === 0 && (search || choice !== "all") ? (
        <Card>
          <p>No agents match these filters.</p>
          <Button
            onClick={() => {
              change("", "all");
              field.current?.focus();
            }}
          >
            Clear filters
          </Button>
        </Card>
      ) : (
        result?.ok &&
        !active && (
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
        )
      )}
      {inUse.length > 0 && rows(inUse)}
      {archived.length > 0 && (
        <>
          <div>
            <Button
              aria-expanded={showArchived}
              onClick={() => setShowArchived(!showArchived)}
            >
              {showArchived ? "Hide archived agents" : "Show archived agents"}
              {search.trim() && ` (${archived.length})`}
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
    <li data-list-row={agent.id} data-index={props.index}>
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
