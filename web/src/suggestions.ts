import type { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { neighborOf } from "./focus";
import { failure, hasTexts, limit } from "./replies";
import { showHidden } from "./showHidden";
import type { Priority, Run, Status, TicketResult } from "./tickets";
import { priorityWords, statusWords } from "./ticketWords";

/** A change that an agent suggested, and that waits for a person. */
export type Suggestion = components["schemas"]["TicketSuggestion"];
export type SuggestedChange = components["schemas"]["SuggestedChange"];
export type SuggestionList =
  { ok: true; suggestions: Suggestion[] } | { ok: false; message: string };
export type SuggestionDecision =
  components["schemas"]["NewSuggestionDecision"]["decision"];

const all =
  "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/suggestions" as const;

/** Everything the page can ask about what agents suggested for a ticket. Nothing here throws. */
export function createSuggestions(
  client: ReturnType<typeof connect>,
  workspaceId: string,
  ticketFrom: (
    request: Promise<{ data?: unknown; error?: unknown }>,
  ) => Promise<TicketResult>,
) {
  return {
    async list(ticketId: string): Promise<SuggestionList> {
      try {
        const { data, error } = await client.GET(all, {
          params: { path: { workspaceId, ticketId } },
          ...limit(),
        });
        const suggestions: unknown = data?.suggestions;
        return Array.isArray(suggestions) && suggestions.every(isSuggestion)
          ? { ok: true, suggestions }
          : failure(error);
      } catch {
        return failure();
      }
    },
    /** Returns the ticket as it is afterwards. "stop" is the run that the person agreed to stop. */
    decide: (
      ticketId: string,
      suggestionId: string,
      decision: SuggestionDecision,
      stop?: string,
    ) =>
      ticketFrom(
        client.POST(`${all}/{suggestionId}/decision`, {
          params: { path: { workspaceId, ticketId, suggestionId } },
          body: { decision, ...(stop && { stop }) },
          ...limit(),
        }),
      ),
  };
}

function isSuggestion(value: unknown): value is Suggestion {
  if (!hasTexts(value, ["id", "madeAt"])) return false;
  const { agent, starter, run, ticket, changes } = value as Suggestion;
  return (
    [agent, starter].every((one) => hasTexts(one, ["id", "name"])) &&
    typeof run === "number" &&
    hasTexts(ticket, ["id", "projectId", "name"]) &&
    Array.isArray(changes) &&
    changes.every(
      (one) =>
        hasTexts(one, ["field", "from", "to"]) &&
        typeof one.outdated === "boolean",
    )
  );
}

/** How to show one field: what the ticket has now, and what the agent suggests. */
export function changeWords({ field, from, to }: SuggestedChange) {
  const words = (name: string, say: (value: string) => string) => ({
    name,
    now: say(from),
    suggested: say(to),
  });
  if (field === "status")
    return words("Status", (value) => statusWords[value as Status] ?? value);
  if (field === "priority")
    return words(
      "Priority",
      (value) => priorityWords[value as Priority] ?? value,
    );
  if (field === "title") return words("Title", (value) => value);
  if (field === "description")
    return words("Description", (value) => value || "Empty");
  if (!from && !to)
    return { name: "Label", now: "Deleted", suggested: "Deleted" };
  return from
    ? { name: "Label", now: from, suggested: `Without ${from}` }
    : { name: "Label", now: `Without ${to}`, suggested: to };
}

/**
 * Whether the ticket's run ends when the ticket gets this status, by the server's rule: a run needs Todo, and
 * only an agent that has started may go on in In progress.
 */
export const endsRun = (
  { state, stopping }: Pick<Run, "state" | "stopping">,
  next: Status,
) =>
  !stopping &&
  next !== "todo" &&
  (state === "waiting" ||
    (next !== "in_progress" && (state === "working" || state === "paused")));

/** Whether accepting it ends the ticket's open run. */
export function stopsAgent(
  one: Suggestion,
  status: Status,
  runs: Pick<Run, "state" | "stopping">[],
) {
  if (outdatedWords(one)) return false;
  const to = one.changes.find(({ field }) => field === "status")?.to;
  const next = to ? (to as Status) : status;
  return runs.some((run) => endsRun(run, next));
}

/** Why nobody can accept it, or nothing. */
export function outdatedWords({ agent, changes }: Suggestion) {
  const fields = changes.filter((one) => one.outdated);
  if (fields.length === 0) return undefined;
  if (fields.some((one) => one.field === "labels"))
    return "A label in this suggestion was deleted, so it can't be accepted.";
  const names = fields.map((one) => one.field).join(" and the ");
  return `The ${names} changed after ${agent.name} suggested this, so it can't be accepted.`;
}

export function nextSuggestion(list: Suggestion[], id: string) {
  return neighborOf(
    list.map((one) => one.id),
    id,
  );
}

export function decisionWords(one: Suggestion, decision: SuggestionDecision) {
  const fields = one.changes.map((change) => {
    const { name, suggested } = changeWords(change);
    if (change.field === "description") return "description";
    if (change.field === "labels") {
      if (!change.from && !change.to) return "a deleted label";
      return `${change.to ? "adding" : "removing"} the label “${showHidden(change.to || change.from)}”`;
    }
    return `${name.toLowerCase()} “${showHidden(suggested)}”`;
  });
  const action = decision === "accept" ? "Accepted" : "Declined";
  return `${action} ${one.agent.name}’s suggestion for ${new Intl.ListFormat("en").format(fields)}.`;
}
