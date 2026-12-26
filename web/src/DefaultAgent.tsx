import type { Agent, Agents } from "./agents";
import { Buttons, SendButton } from "./design";

/** Chooses the agent that is suggested first to this person, and to nobody else. */
export function DefaultAgent(props: {
  agent: Agent;
  chosen: boolean;
  api: Agents;
  onChanged: () => void;
}) {
  const { agent, chosen, api, onChanged } = props;
  return (
    <>
      <p className="quiet" role="status">
        {chosen
          ? `${agent.name} is your default agent. We suggest it first on a ticket that nobody has.`
          : "We can suggest this agent first on a ticket that nobody has. Only you see that."}
      </p>
      <Buttons>
        <SendButton
          send={() => api.setDefault(agent.id, !chosen)}
          onDone={onChanged}
        >
          {chosen ? "Remove as your default" : "Make it your default"}
        </SendButton>
      </Buttons>
    </>
  );
}
