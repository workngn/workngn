import type { AcceptResult } from "./accept";
import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import {
  type AnswerResult,
  type Asking,
  type Decision,
  lostDecision,
} from "./asking";
import { createChanges } from "./changes";
import { createComments } from "./comments";
import { createLabels } from "./labels";
import {
  failure,
  hasTexts,
  isProblem,
  limit,
  noAnswer,
  refusal,
} from "./replies";
import { dateRuns } from "./runTime";
import { createSuggestions } from "./suggestions";

export type Ticket = components["schemas"]["Ticket"];
export type Status = Ticket["status"];
export type Priority = Ticket["priority"];
export type TicketChanges = components["schemas"]["TicketChanges"];
/** One line of a ticket's history. */
export type TicketChange = components["schemas"]["TicketChange"];
/** One try of an agent to do a ticket. */
export type Run = Omit<components["schemas"]["AgentRun"], "question"> & Asking;
/** What someone typed for a new ticket. Trying again with the same ID never creates a second one. */
export type Draft = {
  id: string;
  title: string;
  description: string;
  assigneeId?: string;
  priority?: Priority;
  labelIds?: string[];
  status?: Status; // the column of the board, or nothing for Todo
};
export type Choices = Pick<Draft, "assigneeId" | "priority" | "labelIds">;
/** A thread, by its first message. */
export type ThreadPlace = components["schemas"]["ThreadPlace"];
/** What a ticket from a thread starts with. */
export type FromThread = Choices &
  Pick<components["schemas"]["NewTicket"], "id" | "title" | "description">;
/** Whether a thread has a ticket. Without "ticket", this person can't see the one it has. */
export type ThreadTicketResult =
  { ok: true; taken: boolean; ticket?: Ticket } | Failure;
/** "missing" says that there is no such ticket, at least not for this person. */
type Failure = {
  ok: false;
  message: string;
  missing?: true;
  unreachable?: true;
  decision?: true;
  refused?: true;
};
export type TicketList =
  | {
      ok: true;
      tickets: Ticket[];
      older?: components["schemas"]["OlderTickets"]; // how many are missing, because they were finished long ago
    }
  | Failure;
/** A run that waits for this person: with a question for an answer, and else for a decision. */
export type MyRun = components["schemas"]["MyRun"];
export type MyRunList = { ok: true; runs: MyRun[] } | Failure;
/**
 * "needsYes" says that the change would start an agent, and that nobody agreed to it as it is now.
 * "stops" says that it would stop an agent at work, and that nobody agreed to stop that run.
 * "changed" says that the ticket isn't any more what the person saw when they were asked.
 */
export type TicketResult =
  | { ok: true; ticket: Ticket }
  | (Failure & { needsYes?: true; stops?: true; changed?: true });
/** What to say yes to before an agent starts. */
export type Preview = components["schemas"]["RunPreview"];
/** What an agent gets to read about a ticket. */
export type AgentText = components["schemas"]["AgentText"] & {
  runId?: string; // Only for a run, not a preview.
};
export type SentResult = { ok: true; text: AgentText } | Failure;
/** What a run left behind on its computer. */
export type Work = components["schemas"]["RunWork"];
/** One thing that an agent did. */
export type LogLine = components["schemas"]["RunLogLine"];
export type LogResult = { ok: true; lines: LogLine[]; more: boolean } | Failure;
export type PreviewResult = { ok: true; preview: Preview } | Failure;
/** One thing that an agent looked up in the workspace. */
export type ToolCall = components["schemas"]["ToolCall"];
export type CallList =
  { ok: true; calls: ToolCall[] } | { ok: false; message: string };
export type Lookup = components["schemas"]["WorkspaceRequest"];
/** The first one first. */
export type LookupList = { ok: true; requests: Lookup[] } | Failure;
/** Newest first. "earlier" says whether there are more lines before these. */
export type TicketHistory =
  { ok: true; changes: TicketChange[]; earlier: boolean } | Failure;
/** Newest first. */
export type RunList = { ok: true; runs: Run[] } | Failure;
export type StopResult = { ok: true } | Failure;
export type Tickets = ReturnType<typeof createTickets>;

const workspace = "/api/v1/workspaces/{workspaceId}";
const inProject = `${workspace}/projects/{projectId}/tickets` as const;
const ofThread =
  `${workspace}/channels/{channelId}/messages/{messageId}/ticket` as const;
const one = `${workspace}/tickets/{ticketId}` as const;

/** Everything the page can ask about the tickets of one workspace. Nothing here throws. */
export function createTickets(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  return {
    labels: createLabels(client, workspaceId),
    changes: createChanges(client, workspaceId),
    comments: createComments(client, workspaceId),
    suggestions: createSuggestions(client, workspaceId, ticketFrom),
    /**
     * The tickets of a project, newest first. They have no descriptions. Those that were finished
     * long ago are only there with "older".
     */
    list: (projectId: string, older = false) =>
      ticketsFrom(
        client.GET(inProject, {
          params: {
            path: { workspaceId, projectId },
            query: older ? { older: "true" } : {},
          },
          ...limit(),
        }),
      ),
    /** The person's own open tickets in every project, the most important first. */
    mine: (left?: string) =>
      ticketsFrom(
        client.GET(`${workspace}/my-tickets`, {
          params: { path: { workspaceId }, query: left ? { left } : {} },
          ...limit(),
        }),
      ),
    /** The runs that wait for this person, questions first. */
    myRuns: async (): Promise<MyRunList> => {
      try {
        const { data, error } = await client.GET(`${workspace}/my-runs`, {
          params: { path: { workspaceId } },
          ...limit(),
        });
        const runs: unknown = data?.runs;
        return Array.isArray(runs) && runs.every(isMyRun)
          ? { ok: true, runs }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** The tickets with these names, such as APP-12. Without the ones that this person can't see. */
    named: (names: string[]) =>
      ticketsFrom(
        client.POST(`${workspace}/tickets/named`, {
          params: { path: { workspaceId } },
          body: { names },
          ...limit(),
        }),
      ),
    get: (ticketId: string) =>
      ticketFrom(
        client.GET(one, {
          params: { path: { workspaceId, ticketId } },
          ...limit(),
        }),
      ),
    create: (projectId: string, draft: Draft) =>
      ticketFrom(
        client.POST(inProject, {
          params: { path: { workspaceId, projectId } },
          body: draft,
          ...limit(),
        }),
      ),
    /** Creates a ticket that keeps the thread where it is. */
    createFromThread: (
      projectId: string,
      draft: FromThread,
      thread: ThreadPlace,
    ) =>
      ticketFrom(
        client.POST(inProject, {
          params: { path: { workspaceId, projectId } },
          body: { ...draft, thread },
          ...limit(),
        }),
      ),
    async ofThread(thread: ThreadPlace): Promise<ThreadTicketResult> {
      try {
        const { data, error } = await client.GET(ofThread, {
          params: { path: { workspaceId, ...thread } },
          ...limit(),
        });
        if (typeof data?.taken !== "boolean") return failure(error);
        const ticket: unknown = data.ticket;
        if (ticket === undefined) return { ok: true, taken: data.taken };
        return isTicket(ticket) ? { ok: true, taken: true, ticket } : failure();
      } catch {
        return failure();
      }
    },
    /** Changes only the fields that are given. */
    change: (ticketId: string, changes: TicketChanges) =>
      ticketFrom(
        client.PATCH(one, {
          params: { path: { workspaceId, ticketId } },
          body: changes,
          ...limit(),
        }),
        changes.start || changes.stop ? "decision" : "change",
      ),
    /**
     * What would happen if an agent started. Without its ID, it's the one that the ticket has. "goOn"
     * is an earlier run whose work it takes up again, with all comments but those left out.
     */
    async preview(
      ticketId: string,
      agentId?: string,
      goOn?: { runId: string; leaveOut?: string[] },
    ): Promise<PreviewResult> {
      try {
        const { data, error } = await client.GET(`${one}/run-preview`, {
          params: {
            path: { workspaceId, ticketId },
            query: {
              ...(agentId && { agentId }),
              ...(goOn && { continues: goOn.runId }),
              ...(goOn?.leaveOut?.length && {
                leaveOut: goOn.leaveOut.join(","),
              }),
            },
          },
          ...limit(),
        });
        return isPreview(data) ? { ok: true, preview: data } : failure(error);
      } catch (error) {
        return noAnswer(error);
      }
    },
    /** What agents did for a ticket. */
    async runs(ticketId: string): Promise<RunList> {
      try {
        const { data, error, response } = await client.GET(`${one}/runs`, {
          params: { path: { workspaceId, ticketId } },
          ...limit(),
        });
        const runs: unknown = data?.runs;
        if (!Array.isArray(runs) || !runs.every(isRun)) return failure(error);
        dateRuns(runs, response);
        return { ok: true, runs };
      } catch (error) {
        return noAnswer(error);
      }
    },
    /** What a run's agent got to read. */
    async sent(runId: string): Promise<SentResult> {
      try {
        const { data, error } = await client.GET(
          `${workspace}/runs/{runId}/sent`,
          { params: { path: { workspaceId, runId } }, ...limit() },
        );
        return isAgentText(data)
          ? { ok: true, text: { ...data, runId } }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** The next lines of a run's log, after the number of the last one that the page has. */
    async log(runId: string, after?: number): Promise<LogResult> {
      try {
        const query = after === undefined ? {} : { after: String(after) };
        const { data, error, response } = await client.GET(
          `${workspace}/runs/{runId}/log`,
          { params: { path: { workspaceId, runId }, query }, ...limit() },
        );
        const lines: unknown = data?.lines;
        return response.ok && Array.isArray(lines) && lines.every(isLogLine)
          ? { ok: true, lines, more: data?.more === true }
          : refusal(response, error);
      } catch (error) {
        return noAnswer(error);
      }
    },
    /** What a run's agent looked up in the workspace. */
    async lookups(runId: string): Promise<LookupList> {
      try {
        const { data, error } = await client.GET(
          `${workspace}/runs/{runId}/workspace-requests`,
          { params: { path: { workspaceId, runId } }, ...limit() },
        );
        const requests: unknown = data?.requests;
        return Array.isArray(requests) && requests.every(isLookup)
          ? { ok: true, requests }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** What a run's agent wanted from connected tools. */
    async calls(runId: string): Promise<CallList> {
      try {
        const { data, error } = await client.GET(
          `${workspace}/runs/{runId}/calls`,
          { params: { path: { workspaceId, runId } }, ...limit() },
        );
        const calls: unknown = data?.calls;
        return Array.isArray(calls) && calls.every(isCall)
          ? { ok: true, calls }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** Accepts what a run left behind, as the person read it. Asking twice does no harm. */
    accept: (runId: string, commit: string): Promise<AcceptResult> =>
      decisionFrom(
        client.POST(`${workspace}/runs/{runId}/accept`, {
          params: { path: { workspaceId, runId } },
          body: { commit },
          ...limit(),
        }),
      ),
    /** Lets a paused run go on. With "messageId", the text is a reply of the ticket's thread. */
    answer: (
      runId: string,
      answer: components["schemas"]["NewRunAnswer"],
    ): Promise<AnswerResult> =>
      decisionFrom(
        client.POST(`${workspace}/runs/{runId}/answer`, {
          params: { path: { workspaceId, runId } },
          body: answer,
          ...limit(),
        }),
        "answer",
      ),
    /** Says yes or no to one command. Only the owner of the computer can. */
    decide: (
      runId: string,
      question: number,
      decision: Decision,
    ): Promise<AnswerResult> =>
      decisionFrom(
        client.POST(`${workspace}/runs/{runId}/decision`, {
          params: { path: { workspaceId, runId } },
          body: { question, decision },
          ...limit(),
        }),
      ),
    /** Ends a waiting run at once. A working one ends in a moment, and the news say when. */
    stop: (runId: string): Promise<StopResult> =>
      decisionFrom(
        client.POST(`${workspace}/runs/{runId}/stop`, {
          params: { path: { workspaceId, runId } },
          ...limit(),
        }),
      ),
    /** Sends a message of the ticket's thread, as the person sees it, to an agent that works or has a question. */
    sendToAgent: (
      runId: string,
      messageId: string,
      text: string,
    ): Promise<StopResult> =>
      decisionFrom(
        client.POST(`${workspace}/runs/{runId}/messages`, {
          params: { path: { workspaceId, runId } },
          body: { messageId, text },
          ...limit(),
        }),
        "message",
      ),
    /** The newest changes of a ticket, or the ones before a number. */
    async history(ticketId: string, before?: number): Promise<TicketHistory> {
      try {
        const query = before === undefined ? {} : { before: String(before) };
        const { data, error } = await client.GET(`${one}/changes`, {
          params: { path: { workspaceId, ticketId }, query },
          ...limit(),
        });
        const changes: unknown = data?.changes;
        return Array.isArray(changes) && changes.every(isChange)
          ? { ok: true, changes, earlier: data?.earlier === true }
          : failure(error);
      } catch {
        return failure();
      }
    },
  };
}

/** Whether the ticket has the text and choices of this draft. The server removes space around both texts. */
export function holds(ticket: Ticket, draft: Draft): boolean {
  return (
    sameText(ticket.title, draft.title) &&
    sameText(ticket.description ?? "", draft.description) &&
    (ticket.assignee?.id ?? "") === (draft.assigneeId ?? "") &&
    (ticket.priority ?? "none") === (draft.priority ?? "none") &&
    (ticket.labelIds?.length ?? 0) === (draft.labelIds?.length ?? 0) &&
    (draft.labelIds ?? []).every((id) => ticket.labelIds?.includes(id))
  );
}

/** Whether the server would save both as the same text. */
export const sameText = (one: string, other: string) =>
  clean(one) === clean(other);

/** Which of two answers about a ticket to show. An older one can arrive later. */
export const newer = (old: TicketResult, next: TicketResult): TicketResult =>
  old.ok && next.ok && old.ticket.version > next.ticket.version ? old : next;

const clean = (text: string) =>
  text.replaceAll("\r\n", "\n").replace(/^[\s\u0085]+|[\s\u0085]+$/g, "");

async function ticketsFrom(
  request: Promise<{
    data?: { tickets?: unknown; older?: unknown };
    error?: unknown;
    response: Response;
  }>,
): Promise<TicketList> {
  try {
    const { data, error, response } = await request;
    const tickets = data?.tickets;
    if (!Array.isArray(tickets) || !tickets.every(isTicket))
      return refusal(response, error);
    const older = data?.older;
    return isOlder(older)
      ? { ok: true, tickets, older }
      : { ok: true, tickets };
  } catch (error) {
    return noAnswer(error);
  }
}

async function decisionFrom(
  request: Promise<{ response: Response; error?: unknown }>,
  what: "answer" | "message" | "decision" = "decision",
): Promise<AnswerResult> {
  try {
    const { response, error } = await request;
    if (response.ok) return { ok: true };
    if (isProblem(error) && error.code !== "server_error")
      return failure(error);
  } catch {
    // The reply may have broken off after the server saved the decision.
  }
  return lostDecision(what);
}

async function ticketFrom(
  request: Promise<{ data?: unknown; error?: unknown }>,
  operation?: "change" | "decision",
): Promise<TicketResult> {
  try {
    const { data, error } = await request;
    if (isTicket(data)) return { ok: true, ticket: data };
    if (
      operation === "decision" &&
      (!isProblem(error) || error.code === "server_error")
    )
      return lostDecision();
    if (operation === "change" && !isProblem(error))
      return { ...failure(), unreachable: true };
    const code = isProblem(error) ? error.code : undefined;
    return {
      ...failure(error),
      ...(code === "not_found" && { missing: true }),
      ...(code === "start_needs_yes" && { needsYes: true }),
      ...(code === "stop_needs_yes" && { stops: true }),
      ...(code === "changed_meanwhile" && { changed: true }),
    };
  } catch (error) {
    if (operation === "decision") return lostDecision();
    if (operation === "change") return { ...failure(), unreachable: true };
    return noAnswer(error);
  }
}

const texts = [
  "id",
  "projectId",
  "title",
  "status",
  "priority",
  "createdAt",
  "channelId",
  "threadId",
  "place",
];

function isOlder(
  value: unknown,
): value is components["schemas"]["OlderTickets"] {
  const { done, cancelled } = (value ?? {}) as Record<string, unknown>;
  return typeof done === "number" && typeof cancelled === "number";
}

export function isTicket(value: unknown): value is Ticket {
  if (!hasTexts(value, texts)) return false;
  const ticket = value as Ticket;
  const { creator, assignee, labelIds } = ticket;
  return (
    [ticket.number, ticket.version, ticket.descriptionVersion].every(
      (one) => typeof one === "number",
    ) &&
    hasTexts(creator, ["id", "name"]) &&
    (assignee === undefined || hasTexts(assignee, ["kind", "id", "name"])) &&
    (labelIds === undefined ||
      (Array.isArray(labelIds) &&
        labelIds.every((id) => typeof id === "string")))
  );
}

function isMyRun(value: unknown): value is MyRun {
  if (!hasTexts(value, ["since"])) return false;
  const {
    ticket,
    number,
    question,
    ended,
    waiting,
    reason,
    detail,
    workedSeconds,
  } = value as MyRun;
  return (
    isTicket(ticket) &&
    typeof number === "number" &&
    (question === undefined || typeof question === "string") &&
    (waiting === undefined || typeof waiting === "string") &&
    (reason === undefined || typeof reason === "string") &&
    (detail === undefined || typeof detail === "string") &&
    (workedSeconds === undefined || typeof workedSeconds === "number") &&
    (ended === undefined || typeof ended === "string")
  );
}

function isPreview(value: unknown): value is Preview {
  if (!hasTexts(value, ["agentName", "ownerName", "computerName"]))
    return false;
  const { start, text, blockedBy } = value as Preview;
  return (
    (blockedBy === undefined || isBlockers(blockedBy)) &&
    hasTexts(start, [
      "agentId",
      "computerId",
      "text",
      "model",
      "level",
      "ticketStatus",
      "ticketAgentId",
    ]) &&
    isAgentText(text) &&
    typeof start.ticketRun === "number" &&
    typeof start.minutes === "number" &&
    typeof start.cost === "number"
  );
}

function isLogLine(value: unknown): value is LogLine {
  return (
    hasTexts(value, ["kind", "text", "file", "happenedAt"]) &&
    typeof (value as LogLine).number === "number"
  );
}

const isCall = (value: unknown): value is ToolCall =>
  hasTexts(value, ["tool", "action", "fields", "askedAt", "state"]) &&
  typeof (value as ToolCall).number === "number";

function isLookup(value: unknown): value is Lookup {
  if (!hasTexts(value, ["kind", "about", "askedAt"])) return false;
  const { number, done, found, thread, ticket, failed, limitReached } =
    value as Lookup;
  return (
    typeof number === "number" &&
    typeof found === "number" &&
    typeof done === "boolean" &&
    (failed === undefined || typeof failed === "boolean") &&
    (limitReached === undefined || typeof limitReached === "boolean") &&
    (thread === undefined ||
      hasTexts(thread, ["channelId", "channelName", "messageId"])) &&
    (ticket === undefined || hasTexts(ticket, ["id", "projectId", "name"]))
  );
}

function isAgentText(value: unknown): value is AgentText {
  const parts: unknown = (value as AgentText | undefined)?.parts;
  return (
    Array.isArray(parts) &&
    parts.every((part) => hasTexts(part, ["kind", "text"]))
  );
}

function isWork(value: unknown): value is Work {
  if (!hasTexts(value, ["folder", "branch"])) return false;
  const { saved, files, hidden, leftOut, secret, hooks, unclear } =
    value as Work;
  return (
    typeof saved === "boolean" &&
    [files, hidden].every((one) => typeof one === "number") &&
    [leftOut, secret ?? [], hooks, unclear].every(Array.isArray)
  );
}

const isSummary = (value: NonNullable<Run["summary"]>) =>
  hasTexts(value, ["said"]) &&
  typeof value.ran === "number" &&
  Array.isArray(value.commands) &&
  value.commands.every((one) => hasTexts(one, ["text"]));

const isQuestion = (value: NonNullable<Run["question"]>) =>
  hasTexts(value, ["text", "askedAt"]) &&
  typeof value.number === "number" &&
  Array.isArray(value.choices) &&
  value.choices.every((one) => typeof one === "string") &&
  (value.answer === undefined ||
    hasTexts(value.answer, ["text", "author", "answeredAt"]));

const isBlockers = (value: Run["blockedBy"]) =>
  Array.isArray(value?.tickets) &&
  value.tickets.every((one) => typeof one === "string");

function isRun(value: unknown): value is Run {
  if (!hasTexts(value, ["id", "reason", "detail", "createdAt"])) return false;
  const {
    number,
    agent,
    starter,
    state,
    work,
    summary,
    blockedBy,
    cost,
    messages,
    question,
  } = value as Run;
  return (
    (blockedBy === undefined || isBlockers(blockedBy)) &&
    (question === undefined || isQuestion(question)) &&
    (work === undefined || isWork(work)) &&
    (summary === undefined || isSummary(summary)) &&
    (cost === undefined || typeof cost === "number") &&
    (messages === undefined ||
      (Array.isArray(messages) && messages.every(isSent))) &&
    typeof number === "number" &&
    [agent, starter].every((one) => hasTexts(one, ["id", "name"])) &&
    runStates.includes(state)
  );
}

const isSent = (value: unknown) =>
  hasTexts(value, ["messageId", "author", "text", "state"]);

const runStates: Run["state"][] = [
  "waiting",
  "working",
  "paused",
  "finished",
  "failed",
  "stopped",
  "interrupted",
];

function isChange(value: unknown): value is TicketChange {
  if (!hasTexts(value, ["field", "changedAt"])) return false;
  const { number, person, agent } = value as TicketChange;
  return (
    typeof number === "number" && hasTexts(person ?? agent, ["id", "name"])
  );
}
