import { useEffect, useId, useMemo, useState } from "react";
import { ActionWords } from "./ActionWords";
import type { AgentProps } from "./AgentsPage";
import type { Agent } from "./agents";
import { type ActionLevel, levels, type ToolAction } from "./connectedTools";
import { ChoiceField, Disclosure, Note } from "./design";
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
  onChange: (now: AgentToolList) => void;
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
        onChange={(now) => setResult(() => now)}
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
  const { tool, api, onChange } = props;
  const [sending, setSending] = useState<boolean>(); // shown at once
  const [problem, setProblem] = useState("");

  async function change() {
    if (sending !== undefined) return;
    setSending(!tool.on);
    setProblem("");
    const result = await api.turn(tool.id, !tool.on);
    if (result.ok) onChange(result);
    else setProblem(result.message);
    setSending(undefined);
  }

  return (
    <div className="tools-one">
      <label className="notices-text">
        <input type="checkbox" checked={sending ?? tool.on} onChange={change} />
        <span>
          Let it use {tool.name}
          {tool.address && (
            <span className="quiet tools-address">{tool.address}</span>
          )}
        </span>
      </label>
      {problem && <Note kind="problem">{problem}</Note>}
      {tool.on && !tool.program && tool.actions.length === 0 && (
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

function Action({ tool, action, api, onChange }: Row & { action: ToolAction }) {
  const [saving, setSaving] = useState<ActionLevel>();
  const [problem, setProblem] = useState("");
  const choices = choicesFor(action);

  async function choose(level: ActionLevel) {
    if (saving) return;
    setSaving(level);
    setProblem("");
    const result = await api.setLimit(tool.id, action.name, level);
    if (result.ok) onChange(result);
    else setProblem(result.message);
    setSaving(undefined);
  }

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
          value={saving ?? levelFor(action)}
          aria-disabled={saving !== undefined}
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
    </div>
  );
}
