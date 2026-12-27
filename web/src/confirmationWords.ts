import type { Agent } from "./agents";
import type { Computer } from "./computers";
import { nameInList } from "./people";

export const resetPassword =
  "Changing your password signs you out everywhere, disconnects your computers and deletes your agents' secrets for good. Runs on those computers stop, and you need new codes and folder approvals.";

export const inviteLifetime =
  "A link works for up to 7 days. You can cancel it sooner. When anyone leaves or is removed, all links stop working. Create a new link for anyone still waiting to join.";

export const deleteMessage =
  "Delete this message, its files and reactions for everyone? Replies stay. You can't undo this.";

export function removeMember(
  workspace: string,
  name: string,
  me: boolean,
  owner: boolean, // only owners connect tools and enter keys for AI help
) {
  const question = me
    ? `Leave ${nameInList(workspace)}? You`
    : `Remove ${nameInList(name)} from ${nameInList(workspace)}? They`;
  const whose = me ? "your" : "their";
  const alone = me
    ? " If you're the only one in a private channel, nobody can open it any more."
    : " A private channel with no members left can't be opened.";
  const check = me ? "Ask another owner to check" : "Check";
  const accounts = owner
    ? ` ${check} Connected tools and AI help. Sign-ins and keys that ${me ? "you" : "they"} entered there stay in use.`
    : "";
  return `${question} lose access at once and all invite links stop working. Workngn deletes ${whose} unsent uploads for good, disconnects ${whose} computers, archives ${whose} agents and stops ${whose} runs. Open tickets stay assigned to ${me ? "you" : "them"}, with a note that ${me ? "you" : "they"} left. ${me ? "Your" : "Their"} agents keep their tickets but can't work on them. Give those tickets to somebody else.${alone}${accounts}`;
}

export function departureCounts(
  person: string,
  computers: Pick<Computer, "ownerId" | "status">[] | undefined,
  agents: Pick<Agent, "ownerId" | "archived">[] | undefined,
  links: number | undefined,
  mine?: number,
) {
  const machines = computers?.filter(
    (one) => one.ownerId === person && one.status !== "disconnected",
  ).length;
  const active = agents?.filter(
    (one) => one.ownerId === person && !one.archived,
  ).length;
  const lines = [];
  if (machines)
    lines.push(
      machines === 1
        ? "1 computer disconnects."
        : `${machines} computers disconnect.`,
    );
  if (active)
    lines.push(
      active === 1
        ? "1 agent stops taking work."
        : `${active} agents stop taking work.`,
    );
  if (links)
    lines.push(
      links === 1
        ? "1 invite link stops working."
        : `${links} invite links stop working.`,
    );
  if (mine)
    lines.push(
      mine === 1
        ? "1 open ticket in My work needs somebody else."
        : `${mine} open tickets in My work need somebody else.`,
    );
  return lines.join(" ");
}

export function departedOwner(
  kind: "agent" | "computer" | "ticket",
  owner: string,
  members: Set<string> | undefined,
) {
  if (!members || members.has(owner)) return "";
  if (kind === "ticket")
    return "The agent's owner left the workspace. This agent can't continue.";
  return kind === "agent"
    ? "Its owner left the workspace. The agent can't take new work. Give its tickets to somebody else."
    : "Its owner left the workspace. This computer can't run agents here. Connect your own computer instead.";
}

export function removeFolder(name: string, computer: string) {
  return `Remove approval for ${nameInList(name)} on ${nameInList(computer)}? Working runs stop and waiting runs still need approval. The files stay on the computer.`;
}

export function archiveAgent(name: string) {
  return `Archive ${nameInList(name)}? Working and waiting runs stop, and the agent takes no new work. You can restore it later.`;
}

export function takeInstructionsOut(name: string) {
  return `Delete the instructions of ${nameInList(name)} from all its earlier runs for everyone? You can't undo this.`;
}

export function disconnectComputer(name: string, owner?: string) {
  const computer = nameInList(name);
  return `Disconnect ${computer}? ${owner ? `It belongs to ${nameInList(owner)}. ` : ""}It can only come back with a new code. Runs on ${computer} stop and its folder approvals end. What agents have changed there stays on ${computer}.`;
}

export function changeRole(name: string, role: "owner" | "member") {
  return role === "owner"
    ? `Make ${nameInList(name)} an owner who can change roles and remove anyone, including you?`
    : `Make ${nameInList(name)} a member so they can no longer invite people, change roles or remove anyone?`;
}
