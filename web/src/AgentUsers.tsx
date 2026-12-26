import { useEffect, useId, useMemo, useRef, useState } from "react";
import type { AgentProps } from "./AgentsPage";
import { type Agent, peopleToAdd } from "./agents";
import { Card, ChoiceField, Note, PersonSign, SendButton } from "./design";
import { createMembers, type MemberList } from "./members";
import { useAnswer } from "./useAnswer";

type Props = AgentProps & {
  agent: Agent;
  /** Shows the agent as it is now, and says what happened. */
  onChanged: (agent: Agent, message: string) => void;
};

/** Everyone sees who may use an agent. Its owner can add people, and take it back. */
export function AgentUsers(props: Props) {
  const { agent, accountId, api } = props;
  const mine = agent.ownerId === accountId;
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);

  function changed(now: Agent, message: string) {
    props.onChanged(now, message);
    heading.current?.focus(); // what was pressed may be gone
  }

  const you = (personId: string) => personId === accountId && " (you)";
  return (
    <section className="agents-users" aria-labelledby={id}>
      <h2 id={id} ref={heading} tabIndex={-1}>
        Who may use it
      </h2>
      {agent.archived && (
        <p className="quiet">Nobody can use it while it's archived.</p>
      )}
      {mine && agent.users.length > 0 && (
        <p className="quiet">
          If you stop sharing with someone, their runs with this agent stop too.
        </p>
      )}
      <Card>
        <ul className="rows members">
          <li>
            <div className="member">
              <PersonSign name={agent.ownerName} small />
              <span>
                {agent.ownerName}
                {you(agent.ownerId)}, owner
              </span>
            </div>
          </li>
          {agent.users.map((person) => (
            <li key={person.id}>
              <div className="member">
                <PersonSign name={person.name} small />
                <span>
                  {person.name}
                  {you(person.id)}
                </span>
              </div>
              {mine && (
                <SendButton
                  send={() => api.unshare(agent.id, person.id)}
                  onDone={(result) =>
                    changed(
                      result.agent,
                      `${person.name} can't use ${agent.name} any more.`,
                    )
                  }
                >
                  <span>
                    Stop sharing
                    <span className="w-hidden-text"> with {person.name}</span>
                  </span>
                </SendButton>
              )}
            </li>
          ))}
        </ul>
      </Card>
      {mine && !agent.archived && <AddPerson {...props} onChanged={changed} />}
    </section>
  );
}

const isProblem = (result: MemberList) => !result.ok;

function AddPerson(props: Props) {
  const { agent, workspace, accountId, api, live, onSessionEnded } = props;
  const members = useMemo(
    () =>
      createMembers(
        window.location.origin,
        workspace.id,
        accountId,
        onSessionEnded,
      ),
    [workspace.id, accountId, onSessionEnded],
  );
  const [result, , reload] = useAnswer<MemberList>(members.list, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["members", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  const [picked, setPicked] = useState("");

  if (!result) return null;
  if (!result.ok) return <Note kind="problem">{result.message}</Note>;
  const people = peopleToAdd(result.members, agent);
  if (people.length === 0) {
    const alone = result.members.length === 1;
    return (
      <p className="quiet">
        {alone
          ? "Nobody else is in this workspace yet."
          : "Everyone in this workspace may use it."}
      </p>
    );
  }
  // Someone can leave while they are chosen here. Then nobody is chosen.
  const person = people.find((one) => one.id === picked);

  async function share() {
    if (person) return api.share(agent.id, person.id);
    return { ok: false as const, message: "Choose a person first." };
  }
  return (
    <div className="agents-add">
      <ChoiceField
        label="Share with"
        hint="They can use this agent. They can't change it or share it with others. This covers every folder approved on its computer, also later ones."
        value={person?.id ?? ""}
        onChange={(event) => setPicked(event.target.value)}
      >
        <option value="">Choose a person</option>
        {people.map((one) => (
          <option key={one.id} value={one.id}>
            {one.name}
          </option>
        ))}
      </ChoiceField>
      <SendButton
        send={share}
        onDone={(shared) => {
          setPicked("");
          props.onChanged(
            shared.agent,
            `${person?.name} can use ${agent.name} now.`,
          );
        }}
      >
        Share agent
      </SendButton>
    </div>
  );
}
