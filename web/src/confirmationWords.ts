export const resetPassword =
  "Changing your password signs you out everywhere, disconnects your computers and deletes your agents' secrets for good. Runs on those computers stop, and you need new codes and folder approvals.";

export const deleteMessage =
  "Delete this message, its files and reactions for everyone? Replies stay. You can't undo this.";

export function removeMember(workspace: string, name: string, me: boolean) {
  const question = me
    ? `Leave ${workspace}? You`
    : `Remove ${name} from ${workspace}? They`;
  const whose = me ? "your" : "their";
  const alone = me
    ? " If you're the only one in a private channel, nobody can open it any more."
    : "";
  return `${question} lose access at once and all invite links stop working. Workngn deletes ${whose} unsent uploads for good, disconnects ${whose} computers, archives ${whose} agents and stops ${whose} runs. Open tickets stay assigned to ${me ? "you" : "them"}, with a note that ${me ? "you" : "they"} left.${alone}`;
}

export function removeFolder(name: string, computer: string) {
  return `Remove approval for ${name} on ${computer}? Working runs stop and waiting runs still need approval. The files stay on the computer.`;
}

export function archiveAgent(name: string) {
  return `Archive ${name}? Working and waiting runs stop, and the agent takes no new work. You can restore it later.`;
}

export function takeInstructionsOut(name: string) {
  return `Delete the instructions of ${name} from all its earlier runs for everyone? You can't undo this.`;
}

export function disconnectComputer(name: string, owner?: string) {
  return `Disconnect ${name}? ${owner ? `It belongs to ${owner}. ` : ""}It can only come back with a new code. Runs on ${name} stop and its folder approvals end. What agents have changed there stays on ${name}.`;
}

export function changeRole(name: string, role: "owner" | "member") {
  return role === "owner"
    ? `Make ${name} an owner who can change roles and remove anyone, including you?`
    : `Make ${name} a member so they can no longer invite people, change roles or remove anyone?`;
}
