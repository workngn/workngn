import { useEffect, useId, useMemo } from "react";
import { Link } from "react-router";
import { ActionWords } from "./ActionWords";
import type { AgentProps } from "./AgentsPage";
import type { Agent } from "./agents";
import { CopyDetails } from "./CopyDetails";
import { type ActionLevel, levels, type ToolAction } from "./connectedTools";
import { ChoiceField, Disclosure, Note } from "./design";
import { useSaveChoice } from "./SaveFeedback";
import {
  type AgentTool,
  type AgentToolList,
  type AgentTools as Api,
  choicesFor,
  createAgentTools,
  levelFor,
} from "./toolsOfAgent";
import "./notices.css";
import { useAnswer } from "./useAnswer";

type Props = AgentProps & { agent: Agent; runner: string };
type Row = {
  tool: AgentTool;
  api: Api;
  workspace: Props["workspace"];
  agentName: string;
  onAnswer: (now: AgentToolList) => void;
};

const isProblem = (result: AgentToolList) => !result.ok;

/** Which connected tools an agent may use. Only its owner sees this, and nobody if there is no tool. */
export function AgentTools(props: Props) {
  const { agent, accountId, live, workspace, onSessionEnded } = props;
  const api = useMemo(
    () =>
      createAgentTools(
        window.location.origin,
        workspace.id,
        accountId,
        agent.id,
        onSessionEnded,
      ),
    [workspace.id, accountId, agent.id, onSessionEnded],
  );
  const [result, setResult, reload] = useAnswer<AgentToolList>(
    api.list,
    isProblem,
  );
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["tools", "reload", "back"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  // Nobody announces these changes. A lost answer can have been a yes, and two answers can
  // overtake each other. So the page asks again, or it could show less than the agent may do.
  function answered(now: AgentToolList) {
    if (now.ok) setResult(() => now);
    reload();
  }
  const id = useId();
  if (!result) return null;
  const all = result.ok ? result.tools : [];
  const connected = all.filter((tool) => !tool.program);
  const programs = all.filter((tool) => tool.program);
  const rows = (tools: AgentTool[]) =>
    tools.map((tool) => (
      <Tool
        key={tool.id}
        tool={tool}
        api={api}
        workspace={workspace}
        agentName={agent.name}
        onAnswer={answered}
      />
    ));
  return (
    <>
      {(!result.ok || connected.length > 0) && (
        <section className="agents-users" aria-labelledby={id}>
          <h2 id={id}>Connected tools</h2>
          <p>
            Owners of {workspace.name} connected these. {agent.name} has the
            ones that are on from its next run on, whoever starts it, but not
            for tickets in private channels. What a tool answers goes to the AI
            company.
          </p>
          {!result.ok && <Note kind="problem">{result.message}</Note>}
          {rows(connected)}
        </section>
      )}
      {programs.length > 0 && (
        <section className="agents-users" aria-labelledby={`${id}-programs`}>
          <h2 id={`${id}-programs`}>Programs on your computer</h2>
          <p>
            You added these in the terminal on {agent.computerName}.{" "}
            {agent.name} has them from its next run on, but only in runs that
            you start yourself, and not for tickets in private channels. A
            program works with all your rights, and what it answers goes to the
            AI company.
          </p>
          {rows(programs)}
          <p className="quiet">
            What agents may do with a program, you choose in that terminal:{" "}
            <code>{props.runner} tools show &lt;name&gt;</code>
          </p>
        </section>
      )}
    </>
  );
}

function Tool(props: Row) {
  const { tool, api, onAnswer, workspace, agentName } = props;
  const { pending, choose, problem, status } = useSaveChoice(
    async (value: boolean) => {
      const result = await api.turn(tool.id, value);
      onAnswer(result);
      return result;
    },
  );

  return (
    <div className="tools-one">
      <label className="notices-text">
        <input
          type="checkbox"
          checked={pending ?? tool.on}
          onChange={(event) => choose(event.target.checked)}
        />
        <span>
          Let it use {tool.name}
          {tool.address && (
            <span className="quiet tools-address">{tool.address}</span>
          )}
        </span>
      </label>
      {status}
      {problem && <Note kind="problem">{problem}</Note>}
      {tool.needsOwner && (
        <Note>
          {tool.name} doesn't work until{" "}
          {workspace.role === "owner" ? (
            "an owner of the workspace"
          ) : (
            <Link to={`/w/${workspace.id}/members`}>
              an owner of the workspace
            </Link>
          )}{" "}
          puts it right under{" "}
          {workspace.role === "owner" ? (
            <Link to={`/w/${workspace.id}/tools`}>Connected tools</Link>
          ) : (
            "Connected tools"
          )}
          .{tool.on && ` ${agentName} works without it.`}
        </Note>
      )}
      {tool.needsOwner && workspace.role !== "owner" && (
        <CopyDetails message="A connected tool needs a workspace owner." />
      )}
      {tool.on &&
        !tool.needsOwner &&
        !tool.program &&
        tool.actions.length === 0 && (
          <p className="quiet">
            Nobody has asked {tool.name} yet what it can do.
          </p>
        )}
      {tool.on && tool.actions.length > 0 && (
        <Disclosure name={`What it may do with ${tool.name}`}>
          <p className="w-quiet w-small">
            You can only be stricter than the owners of the workspace. If
            something needs approval, the run pauses, and you have 30 minutes to
            allow or refuse exactly that one call.
          </p>
          <ul className="tools-list">
            {tool.actions.map((action) => (
              <li key={action.name}>
                <Action {...props} action={action} />
              </li>
            ))}
          </ul>
        </Disclosure>
      )}
    </div>
  );
}

function Action({ tool, action, api, onAnswer }: Row & { action: ToolAction }) {
  const choices = choicesFor(action);
  const { pending, choose, problem, status } = useSaveChoice(
    async (level: ActionLevel) => {
      const result = await api.setLimit(tool.id, action.name, level);
      onAnswer(result);
      return result;
    },
  );

  return (
    <div className="tools-action">
      <div className="tools-action-words">
        <h3>
          <code>{action.name}</code>
        </h3>
        <ActionWords action={action} />
      </div>
      {choices.length === 1 ? (
        <p className="w-small">Blocked for the whole workspace</p>
      ) : (
        <ChoiceField
          label="This agent"
          aria-label={`What this agent may do with ${action.name}`}
          value={pending ?? levelFor(action)}
          aria-busy={pending !== undefined}
          problem={problem}
          onChange={(event) => choose(event.target.value as ActionLevel)}
        >
          {levels
            .filter(({ id }) => choices.includes(id))
            .map(({ id, name }) => (
              <option key={id} value={id}>
                {name}
              </option>
            ))}
        </ChoiceField>
      )}
      {status}
    </div>
  );
}
