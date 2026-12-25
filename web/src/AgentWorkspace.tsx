import { useId, useState } from "react";
import type { Agent, Agents } from "./agents";
import { Note } from "./design";
import "./notices.css";

/** Whether the agent may read and write in the workspace. Only its owner can change that. */
export function AgentWorkspace(props: {
  agent: Agent;
  mine: boolean;
  api: Agents;
  onChanged: (agent: Agent) => void;
}) {
  const { agent, mine, api } = props;
  const id = useId();
  const on = agent.workspaceTools === true;
  const [sending, setSending] = useState<boolean>(); // shown at once
  const [problem, setProblem] = useState("");

  async function change() {
    if (sending !== undefined) return;
    setSending(!on);
    setProblem("");
    const result = await api.change(agent.id, { workspaceTools: !on });
    if (result.ok) props.onChanged(result.agent);
    else setProblem(result.message);
    setSending(undefined);
  }

  return (
    <section className="agents-users" aria-labelledby={id}>
      <h2 id={id}>Workspace</h2>
      {mine && !agent.archived ? (
        <label className="notices-text">
          <input type="checkbox" checked={sending ?? on} onChange={change} />
          <span>
            Let it use the workspace
            <span className="quiet">
              It can search and read public channels and their tickets, comment
              on its ticket, create tickets and suggest changes to others. If
              its ticket is in a private channel, it can read that one too. What
              it reads goes to the AI company.
            </span>
          </span>
        </label>
      ) : (
        <p>
          {on
            ? `${agent.name} can use the workspace while it works.`
            : `${agent.name} can't use the workspace.`}
        </p>
      )}
      {problem && <Note kind="problem">{problem}</Note>}
    </section>
  );
}
