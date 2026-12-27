import { mayDoWords, moved, movedWords } from "./accept";
import { type Agent, usableAgents } from "./agents";
import { type CodingTool, type Computer, toolNames } from "./computers";
import type { Message } from "./messages";
import { nameInList } from "./people";
import { pausedWords } from "./questions";
import { mustWait, toolOn } from "./readiness";
import { appName, runnerName } from "./runnerName";
import { sentWhen } from "./sentWhen";
import { showHidden } from "./showHidden";
import type { AgentText, Preview, Run, Status } from "./tickets";
import { ticketPath } from "./ticketWords";
import { unsupportedTools } from "./toolsOfAgent";

/** The board can lose sight of a ticket while a question is open. Never offer a shell command with a placeholder. */
export function codexCommand(
  ticket: string,
  computer: Pick<Computer, "channel"> | undefined,
) {
  return /^[A-Z][A-Z0-9]{0,19}-[1-9][0-9]{0,18}$/.test(ticket)
    ? `${runnerName(computer)} codex-sign-in ${ticket}`
    : "";
}

/** What people read before an agent starts: on whose computer, and what it may cost at most. */
export function startWords(preview: Preview, ticket: string): string {
  const { ownerName, computerName } = preview;
  const where = computerName
    ? `It works on ${ownerName}'s computer ${computerName}`
    : `It waits until ${ownerName} chooses a computer for it. Then it works there`;
  return `${where}, ${limitWords(preview, ticket)}`;
}

/** Which work it begins without. Empty if there is none. */
export function leavesWords({ agentName, leaves }: Preview): string {
  if (!leaves) return "";
  const whose =
    leaves.agentName === agentName ? "its own changes" : "the changes";
  const by = leaves.agentName === agentName ? "" : ` of ${leaves.agentName}`;
  return `${agentName} starts from the beginning, without ${whose}${by} from run ${leaves.run} and without what people added to them. All of it stays on the branch ${leaves.branch}, but once ${agentName} has finished, only the new result can be accepted.`;
}

/** The same before it goes on with its earlier work. The question itself stands above. */
export function goOnWords(
  preview: Preview,
  ticket: string,
  branch?: string,
): string {
  const { ownerName, computerName } = preview;
  const from = branch ? `the branch ${branch}` : "its branch";
  return `It goes on with its earlier work on ${ownerName}'s computer ${computerName}, ${limitWords(preview, ticket)} It begins with everything that is committed on ${from}, also by people. If its folder has changes without a commit, it doesn't start, and they stay as they are.`;
}

/** How long it may work, what it may cost, and why it can't start yet. */
function limitWords(preview: Preview, ticket: string): string {
  const { ownerName, computerName, start } = preview;
  const all = [`for up to ${start.minutes} minutes or about US$${start.cost}.`];
  if (preview.blockedBy)
    all.push(
      `${ticket} is blocked by ${blockers(preview.blockedBy)}, so it waits. ${goesOn}`,
    );
  if (preview.needsFolder)
    all.push(folderWords(computerName, ownerName, ticket, preview));
  return all.join(" ");
}

type Blockers = NonNullable<Run["blockedBy"]>;

/** On the ticket that still stands between a waiting agent and its work. */
export function releaseWords(
  run: Run | undefined,
  blocker: string,
  ticket: string,
): string {
  if (
    run?.state !== "waiting" ||
    run.stopping ||
    run.textChanged ||
    run.commentsGone ||
    run.computerChanged ||
    !run.blockedBy ||
    run.blockedBy.unseen ||
    run.blockedBy.tickets.length !== 1 ||
    run.blockedBy.tickets[0] !== blocker
  )
    return "";
  return `If you finish or cancel ${blocker}, ${run.agent.name} can start by itself on ${ticket}.`;
}

const goesOn = "It starts by itself when nothing blocks the ticket any more.";

/** Such as "PAY-2, PAY-3 and a ticket that you can't see". */
function blockers({ tickets, unseen }: Blockers): string {
  return listed(unseen ? [...tickets, "a ticket that you can't see"] : tickets);
}

function listed(all: string[]): string {
  const last = all.at(-1) ?? "";
  return all.length > 1 ? `${all.slice(0, -1).join(", ")} and ${last}` : last;
}

/** What the agent may read and write while it works. Empty if it may not. */
export function workspaceWords(preview: Preview): string {
  if (!preview.start.workspace) return "";
  const own = preview.workspaceChannel;
  return `${preview.agentName} can also read ${own ? `#${own}, ` : ""}all public channels and their tickets, comment on this ticket, create up to 10 tickets and suggest up to 10 changes to other tickets.`;
}

/** Which connected tools and programs it can use, or why not. Empty if it has none. */
export function toolWords(
  { tools, toolsLeftOut }: AgentText,
  tool: CodingTool = "claude",
): string {
  if (tool !== "claude")
    return tools || toolsLeftOut ? unsupportedTools(tool) : "";
  if (toolsLeftOut)
    return "It has connected tools, but can't use them here: they don't work on tickets in private channels.";
  const connected = (tools ?? []).filter(
    (one) => !one.program && !one.needsOwner,
  );
  const broken = (tools ?? []).filter((one) => one.needsOwner);
  const programs = (tools ?? []).filter((one) => one.program);
  const names = (all: typeof connected) => listed(all.map((one) => one.name));
  const words: string[] = [];
  if (connected.length)
    words.push(
      `It can use the connected ${connected.length === 1 ? "tool" : "tools"} ${names(connected)}, as far as their owners allow it.`,
    );
  if (programs.length)
    // only the computer's owner ever gets this question with programs
    words.push(
      `It can use the ${programs.length === 1 ? "program" : "programs"} ${names(programs)} on your computer, with all your rights.`,
    );
  if (broken.length)
    words.push(
      `${names(broken)} ${broken.length === 1 ? "doesn't" : "don't"} work until an owner of the workspace puts ${broken.length === 1 ? "it" : "them"} right under Connected tools. The agent works without ${broken.length === 1 ? "it" : "them"}.`,
    );
  return words.join(" ");
}

/**
 * What it can use besides the ticket, and its text without what it doesn't get. The real Claude Code gets no tools for
 * the workspace and no connected ones yet, see triedWorkspace in the runner's real.go. Only a runner that starts the
 * real one has a place for its key, so the pretend one says "unsupported".
 */
export function reach(
  preview: Preview,
  computers: Computer[],
): { words: string[]; text: AgentText } {
  const { start, text, agentName, computerName } = preview;
  const computer = computers.find((one) => one.id === start.computerId);
  const tool = start.tool ?? "claude";
  const { tools, ...rest } = text;
  if (tool !== "claude" || !unsupportedTools(tool, computer))
    return {
      words: [workspaceWords(preview), toolWords(text, tool)].filter(Boolean),
      text: tool === "claude" ? text : rest,
    };
  const not = `On ${computerName}, ${agentName} can't search the workspace, create tickets or use connected tools yet.`;
  const words = start.workspace || tools ? [not] : [];
  if (text.toolsLeftOut) words.push(toolWords(text));
  return { words, text: rest };
}

/** What a linked ticket is to the agent's one. */
export const linkWords: Record<
  NonNullable<AgentText["parts"][number]["link"]>,
  string
> = {
  parent: "the parent of this one",
  sub_ticket: "a sub-ticket of this one",
  blocked_by: "it blocked this one",
  blocks: "it waits for this one",
  relates_to: "related",
};

/** What the agent gets to read, and by whom. */
export function getsWords({ parts, skills, secrets }: AgentText): string {
  const messages = parts.filter((part) => part.kind === "message");
  const given = skills?.length
    ? ` It can use ${skills.length === 1 ? "the skill" : "the skills"} ${listed(skills.map((one) => `${one.name} (version ${one.version})`))}.`
    : "";
  const keys = secrets?.length
    ? ` It can use ${listed(secrets.map((one) => `${one.name} at ${one.website}`))}.`
    : "";
  const others = parts.filter((part) => part.kind === "linked").length;
  const linked =
    others === 0
      ? ""
      : others === 1
        ? " It also gets a linked ticket."
        : ` It also gets ${others} linked tickets.`;
  if (messages.length === 0)
    return `It gets the ticket.${linked}${given}${keys}`;
  const names = listed(
    [...new Set(messages.map((one) => one.author ?? ""))].map(nameInList),
  );
  const count =
    messages.length === 1 ? "1 message" : `${messages.length} messages`;
  return `It gets the ticket and ${count} by ${names}.${linked}${given}${keys}`;
}

/** Why nothing can start yet, and what to do. The prefix comes from the ticket's number. */
function folderWords(
  computer: string,
  owner: string,
  ticket: string,
  on: Pick<Computer, "channel"> | undefined,
): string {
  const prefix = ticket.split("-")[0];
  return `No folder is approved for ${prefix} on ${computer} yet, so it waits. To approve one, ${owner} opens “This Computer…” in the ${appName(on)} app there, or runs this: ${runnerName(on)} allow ${prefix} <folder>`;
}

/** Says what a run waits for, does, or why it ended. */
export function runWords(
  run: Run,
  agent: Agent | undefined,
  ticket: string,
  accountId: string,
  computers: Computer[],
  canAct = true,
): string {
  const restart = canAct
    ? "Stop this run. The ticket goes back to Backlog. Move it to Todo to start again."
    : mayDoWords(agent, "stop this run and start again");
  const tell = canAct
    ? `To tell it, write in the thread and choose “Send to ${run.agent.name}” there.`
    : mayDoWords(agent, "tell it in the thread");
  const notice =
    run.textChanged && !run.stopping
      ? ` The ticket changed since ${run.agent.name} started, and ${run.agent.name} doesn't know that. ${tell}`
      : "";
  switch (run.state) {
    case "waiting":
      if (run.computerChanged)
        return `${run.agent.name} moved to another computer since ${run.starter.name} said yes. ${restart}`;
      if (run.commentsGone)
        return `It waits, because the comments that it was to get were changed or deleted. ${restart}`;
      if (run.textChanged)
        return `The ticket changed since ${run.starter.name} said yes. ${restart}`;
      if (run.blockedBy)
        return `It waits, because this ticket is blocked by ${blockers(run.blockedBy)}. ${goesOn}`;
      return run.needsFolder && agent
        ? folderWords(
            agent.computerName,
            agent.ownerName,
            ticket,
            computers.find((one) => one.id === agent.computerId),
          )
        : waitingWords(run, agent, accountId, computers);
    case "working":
      if (run.stopping && run.reason === "computer-gone")
        return `It was asked to stop, because ${run.computerName} was disconnected. This run ends after about 6 minutes, because nobody knows whether ${run.agent.name} still works there. What it has done for ${ticket} until then stays on ${run.computerName}.`;
      if (isAway(run, agent)) return awayWords(run, agent, ticket) + notice;
      if (run.stopping) return "It was asked to stop, and ends in a moment.";
      return `It works on this ticket now.${notice}`;
    case "paused":
      return pausedWords(run, agent, accountId) + notice;
    case "finished":
      return "It says that it has finished.";
    default:
      if (run.state === "interrupted" && !run.work && run.computerName) {
        const { agent: who, computerName: on } = run;
        // Nobody knows whether it had begun.
        const kept = `If ${who.name} had changed anything for ${ticket}, it's still there`;
        if (run.reason === "computer-gone")
          return `It was interrupted, because ${on} was disconnected. ${kept}, in its own copy of the project. To find it, run this on ${on}: ${runnerName(computers.find((one) => one.name === on))} copies`;
        if (run.reason === "connection-lost" && isAway(run, agent))
          return `The connection to ${on} was gone for too long. ${kept}. It shows here when ${on} is back, and ${who.name} can continue from it.`;
      }
      if (run.state === "interrupted" && run.reason === "computer-gone")
        return "It was interrupted, because its computer was disconnected.";
      if (run.reason === "person" && run.stoppedBy)
        return `${run.stoppedBy} stopped it.`;
      // Archived, nobody may use it. That would be another reason.
      if (
        run.reason === "no-right" &&
        agent &&
        !agent.archived &&
        !mayUse(agent, run.starter.id)
      )
        return `It was stopped, because ${run.starter.id === accountId ? "you" : run.starter.name} may no longer use ${run.agent.name}.`;
      return endReason(run.reason, run.detail, toolNames[run.tool ?? "claude"]);
  }
}

export function endReason(reason: string, detail: string, tool: string) {
  if (reason === "signed-out" && tool === toolNames.codex)
    return "Ask the computer’s owner to sign in to Codex for this ticket again. Choose Retry to start from the beginning. A new sign-in can’t resume earlier work.";
  const words = reasons[reason];
  if (typeof words === "string")
    return words.replaceAll(toolNames.claude, tool);
  return (
    detail ||
    (reason === "no-start"
      ? "It didn't start. The program on its computer says why."
      : "We don't know why.")
  );
}

/** The same for a run from memory that hadn't ended. Nobody may take it for one that still works. */
export function oldRunWords({ state, stopping, question }: Run): string {
  const did = stopping
    ? "It had been asked to stop."
    : state === "working"
      ? "It was working on this ticket."
      : state === "waiting"
        ? "It was waiting to start."
        : question && !question.answer
          ? "It was waiting for an answer."
          : "It was waiting for its computer.";
  return `${did} What happened since then shows here once the server can be reached.`;
}

/**
 * Whether nobody can reach the computer where the agent works. An agent can move meanwhile, and then
 * its status is about another computer.
 */
const isAway = (run: Run, agent: Agent | undefined) =>
  agent !== undefined &&
  agent.status !== "online" &&
  agent.computerName === run.computerName;

/** The server waits 6 minutes for the computer, because the agent may still work there. */
function awayWords(run: Run, agent: Agent | undefined, ticket: string) {
  const { computerName: on, stopping } = run;
  const why = agent?.archived ? ` because ${run.agent.name} was archived,` : "";
  const now = stopping
    ? `It was asked to stop,${why} but ${on} can't be reached.`
    : `${on} can't be reached, so nobody knows whether ${run.agent.name} still works.`;
  return `${now} If that lasts for about 6 minutes, this run ends. What it has done for ${ticket} until then stays on ${on}.`;
}

/** After a person took the ticket over: whom to ask for the agent's work, or how its owner finds the folder. */
export function placeOfWork(
  run: Run,
  assignee: string | undefined,
  me: string,
  computers: Computer[],
): string {
  const { computerOwner: owner, computerName: on } = run;
  if (
    !assignee ||
    assignee === run.agent.id ||
    run.accepted ||
    !run.endedAt ||
    !run.work?.folder ||
    !on ||
    !owner
  )
    return "";
  if (owner.id !== me) return ` Ask ${owner.name} for the work on ${on}.`;
  const computer = computers.find((one) => one.name === on);
  return ` This shows where the folder is on ${on}: ${runnerName(computer)} copies`;
}

/**
 * The way on when a run ended without a result and this person can't let its agent go on. Either the agent is
 * archived, such as after its owner left. Then there is no Retry, and choosing another agent alone starts
 * nothing. Or only others may use it. It also says how a result that was taken over goes back to its agent.
 */
export function leftBehind(
  run: Run,
  agent: Agent | undefined,
  status: Status,
  me: string,
  assignee?: string,
): string {
  if (
    status === "todo" &&
    run.state === "stopped" &&
    run.reason === "no-right" &&
    !run.takenAt
  ) {
    const step = "move the ticket to Backlog and then to Todo to start again";
    return agent && mayUse(agent, me)
      ? " Move the ticket to Backlog and then to Todo to start again."
      : ` ${mayDoWords(agent, step)} Or choose another assignee.`;
  }
  if (
    agent &&
    run.state === "finished" &&
    ["backlog", "in_progress"].includes(status) &&
    run.work?.saved &&
    run.work.files > 0 &&
    !run.accepted &&
    !moved(run, agent) &&
    mayUse(agent, me)
  ) {
    const first =
      assignee === agent.id ? "" : `make ${agent.name} the assignee, `;
    return ` To let ${agent.name} go on with this work, ${first}move the ticket to In review and send it back with a comment.`;
  }
  if (
    !agent ||
    status !== "in_progress" ||
    !["failed", "stopped", "interrupted"].includes(run.state)
  )
    return "";
  if (agent.archived)
    return `${run.reason === "agent-archived" ? "" : ` ${run.agent.name} is archived.`} To go on with another agent, choose it as the assignee and move the ticket to Todo.`;
  if (run.reason === "branch-gone")
    return mayUse(agent, me) ? "" : ` ${mayDoWords(agent, "start again")}`;
  if (moved(run, agent))
    return ` ${movedWords(run)} ${mayUse(agent, me) ? "Retry starts from the beginning." : mayDoWords(agent, "start again")}`;
  return mayUse(agent, me)
    ? ""
    : ` ${mayDoWords(agent, "let it continue or start again")} To go on without it, choose somebody else as the assignee.`;
}

const mayUse = (agent: Agent, person: string) =>
  usableAgents([agent], person).length > 0;

/** The state of a run in a few words, for people who hear the page. */
export const stateWords: Record<Run["state"], string> = {
  waiting: "it waits",
  working: "it works now",
  paused: "it has a question",
  finished: "it has finished",
  failed: "it failed",
  stopped: "it was stopped",
  interrupted: "it was interrupted",
};

type SentMessage = NonNullable<Run["messages"]>[number];

/** The thread has the whole text. */
const start = (text: string) =>
  text.length > 200 ? `${text.slice(0, 200)}…` : text;

/** Such as “Use blue” by Bo: Claude has it. */
export function sentWords(one: SentMessage, agent: string): string {
  const what = one.gone
    ? `A message by ${one.author} that was ${one.gone} later`
    : `“${showHidden(start(one.text))}” by ${one.author}`;
  const by = one.chosenBy ? `, sent by ${one.chosenBy}` : "";
  const states = {
    waiting: one.gone ? `${agent} doesn't get it` : "Waiting",
    heard: `${agent} has it`,
    late: `${agent} had already ended`,
  };
  return `${what}${by}: ${states[one.state]}.`;
}

const waitsOnComputer = (run: Run) =>
  run.state === "waiting" &&
  !run.computerChanged &&
  !run.textChanged &&
  !run.commentsGone &&
  !run.needsFolder &&
  !run.blockedBy;

/** Only the owner of the computer can bring it online, so only they get the step. */
export const canWake = (
  run: Run,
  agent: Agent | undefined,
  me: string,
  computers: Computer[],
) =>
  waitsOnComputer(run) &&
  agent?.status === "offline" &&
  agent.ownerId === me &&
  !isTooEarly(run, agent, computers) &&
  !missingTool(run, agent, computers);

export function missingTool(
  run: Run,
  agent: Agent | undefined,
  computers: Computer[],
): string | undefined {
  if (!waitsOnComputer(run) || !agent || agent.status === "needs_computer")
    return undefined;
  const computer = computers.find((one) => one.id === agent.computerId);
  const tool = run.tool ?? "claude";
  return toolOn(computer?.tools, tool)?.state === "missing"
    ? toolNames[tool]
    : undefined;
}

/**
 * Why a run waits, in a few words for people who hear the page. The reasons and their order are those of
 * runWords. Without a time or a command, so that the words change only with the reason. Nothing if the agents
 * or the computers aren't loaded yet, because then the reason isn't known.
 */
export function waitsBecause(
  run: Run,
  agent: Agent | undefined,
  computers: Computer[],
): string | undefined {
  if (run.computerChanged)
    return `because ${run.agent.name} moved to another computer`;
  if (run.commentsGone) return "because its comments were changed or deleted";
  if (run.textChanged) return "because the ticket changed";
  if (run.blockedBy)
    return `because this ticket is blocked by ${blockers(run.blockedBy)}`;
  if (!agent) return undefined;
  const { computerName: on } = agent;
  if (run.needsFolder) return `because no folder is approved on ${on}`;
  if (agent.status === "needs_computer") return "because it has no computer";
  if (computers.length === 0) return undefined;
  if (isTooEarly(run, agent, computers))
    return `because agents can't work on ${on} yet`;
  const missing = missingTool(run, agent, computers);
  if (missing) return `because ${missing} is missing on ${on}`;
  if (agent.status === "offline") return `because ${on} is offline`;
  if (run.pausedUntil) return `because of the cost limit of ${on}`;
  return `for its turn on ${on}`;
}

/** Whether agents can't work on this one's computer yet, so that nothing on this page helps. */
const isTooEarly = (run: Run, agent: Agent, computers: Computer[]) =>
  mustWait(
    computers.find((one) => one.id === agent.computerId)?.tools,
    run.tool ?? "claude",
  );

function waitingWords(
  run: Run,
  agent: Agent | undefined,
  accountId: string,
  computers: Computer[],
): string {
  if (
    agent &&
    agent.status !== "needs_computer" &&
    isTooEarly(run, agent, computers)
  )
    return `It waits because agents can't work on ${agent.computerName} yet. It starts by itself when they can.`;
  const missing = missingTool(run, agent, computers);
  if (agent && missing) {
    const whose = agent.ownerId === accountId ? "your" : `${agent.ownerName}'s`;
    return `We didn't find ${missing} on ${whose} computer ${agent.computerName}. It starts by itself when ${missing} is ready.`;
  }
  if (agent?.status === "offline")
    return agent.ownerId === accountId
      ? `It waits because your computer ${agent.computerName} is offline. To bring it online, open the ${appName(computers.find((one) => one.id === agent.computerId))} app there, or run this and keep the window open:`
      : `It waits because ${agent.ownerName}'s computer ${agent.computerName} is offline. It starts when ${agent.ownerName} brings the computer online.`;
  if (agent?.status === "needs_computer")
    return `It waits until ${agent.ownerName} chooses a computer for it.`;
  if (agent && run.pausedUntil)
    return `It waits because the maximum cost of this run would put ${agent.computerName} over its cost limit for today. It goes on after ${sentWhen(new Date(run.pausedUntil))}, or once ${agent.ownerId === accountId ? "you raise" : `${agent.ownerName} raises`} the limits there.`;
  if (agent)
    return `It waits for its turn on ${agent.computerName}. Agents there work one after another, and what was started first comes first.`;
  return "It waits for its turn.";
}

// The first ones come from the server, and the others from the computer.
const reasons: Record<string, string> = {
  // Without a name, see stoppedBy above. Then nobody pressed Stop.
  person:
    "Its computer stopped it. The program there was closed, or had no connection for too long.",
  "no-right":
    "It was stopped, because the person who started it may no longer use the agent here, or its owner can't see the ticket.",
  "agent-archived": "It was stopped, because the agent was archived.",
  "project-archived": "It was stopped, because the project was archived.",
  "nobody-answered":
    "It was stopped, because nobody answered its question within a day. The work until then is saved.",
  "agent-moved":
    "It was stopped, because the agent moved to another computer, and its work is on the earlier one.",
  "computer-gone": "It was stopped, because its computer was disconnected.",
  "folder-removed":
    "It was stopped, because the approval of its folder was taken back, or the folder was moved.",
  "connection-lost": "The connection to its computer was gone for too long.",
  "computer-forgot-it": "Its computer lost track of it.",
  "runner-stopped": "The program on its computer ended in the middle of it.",
  "no-folder":
    "It didn't start, because the approved folder on its computer was moved, replaced or taken back. The computer's owner can check the project's folder and approve it again. Then retry.",
  "no-copy":
    "It didn't start, because its computer couldn't make a copy of the project. The program there says why.",
  "no-skills":
    "It didn't start, because its computer couldn't get the agent's skills. The program there says why.",
  "no-secrets":
    "It didn't start, because its computer couldn't get the agent's secrets. The program there says why.",
  "no-key":
    "It didn't start, because there's no key for Claude Code on its computer. The program there says what to do.",
  "own-workngn":
    "It didn't start, because its computer has a Workngn of its own, and nothing would keep the agent's coding tool away from its messages. Agents can't work there yet.",
  "copy-changed":
    "It didn't start, because the earlier copy has changes that aren't in a commit, or another branch is open there. The program on its computer says what to do.",
  "branch-gone":
    "It can't continue, because the branch with the earlier work is gone from its computer. Retry starts from the beginning.",
  "not-saved":
    "It didn't start, because its computer hasn't saved the earlier work yet. The program there says why.",
  "time-limit": "It reached the time limit.",
  "cost-limit": "It reached the cost limit.",
  "day-limit":
    "It didn't start. This run's maximum cost was more than its computer had left for the day.",
  "started-before":
    "It didn't start, because its computer has already worked on this run.",
  "too-many-programs": "It started too many programs.",
  "signed-out": "Claude Code isn't signed in on that computer.",
  "usage-limit": "Claude Code's usage limit is reached.",
};

/** Where a run is, inside its workspace: on the page of its ticket, see TicketRuns. */
export const placeOfRun = (
  run: Pick<NonNullable<Message["run"]>, "projectId" | "ticketId" | "number">,
) => `${ticketPath(run.projectId, run.ticketId)}#${runAnchor(run.number)}`;

export const runAnchor = (number: number) => `run-${number}`;

/** Where the comments on a result are, on the page with its changes. "address" is the ticket's. */
export const placeOfComments = (address: string, run: number) =>
  `${address}/changes/${run}#${commentsAnchor}`;

export const commentsAnchor = "comments";
