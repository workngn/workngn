import type { Agent, AgentChange, Agents } from "./agents";
import type { CodingTool } from "./computers";
import { newId } from "./messages";
import type { Level } from "./models";

/** The key of the form for a new agent. All others have the ID of their agent. */
export const newAgent = "new";

type FieldName =
  "name" | "instructions" | "computerId" | "tool" | "model" | "level";
/** "from" is what was saved when the person began. The server compares it. */
type Edit = { from: string; to: string };
export type AgentFormState = {
  id: string; // of this try. A new agent gets it too, so sending it twice makes only one
  typed: Partial<Record<FieldName, Edit>>;
  busy: boolean;
  problems: { name?: string; instructions?: string; other?: string };
};
/** "complete" is false if the person typed more than what was saved. */
type Saved = { agent: Agent; complete: boolean };
export type AgentForms = ReturnType<typeof createAgentForms>;

const notAllSaved =
  "Some of your changes aren't saved yet. They were made after sending.";

/**
 * Keeps what someone typed in the forms about agents, also while they look at another page. A save
 * goes on meanwhile, and a refusal waits here beside the text. "onSaved" hears about each success.
 */
export function createAgentForms(
  api: Pick<Agents, "create" | "change">,
  onSaved: () => void,
) {
  const forms = new Map<string, AgentFormState>();
  const listeners = new Set<() => void>();
  const empty = () => ({ id: newId(), typed: {}, busy: false, problems: {} });

  /** Always the same object until something changes. */
  function read(key: string): AgentFormState {
    const form = forms.get(key) ?? empty();
    forms.set(key, form);
    return form;
  }
  function put(key: string, part: Partial<AgentFormState>) {
    forms.set(key, { ...read(key), ...part });
    for (const listener of listeners) listener();
  }

  function settle(key: string, field: FieldName, edit?: Edit) {
    const { typed, problems } = read(key);
    put(key, {
      typed: { ...typed, [field]: edit },
      problems: { ...problems, other: undefined }, // it was about this
    });
  }

  /** Marks the form as busy, unless it already is or something is too long. */
  function begin(key: string) {
    const { busy, typed } = read(key);
    if (busy) return false;
    const problems = tooLong(typed);
    const good = !problems.name && !problems.instructions;
    put(key, { busy: good, problems });
    return good;
  }

  return {
    read,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    /** All that was typed and isn't saved. */
    texts: () =>
      [...forms.values()]
        .flatMap(({ typed }) => [typed.name?.to, typed.instructions?.to])
        .filter((text) => text !== undefined)
        .filter((text) => text.trim() !== ""),
    /** "saved" is what the agent has now, or nothing for a new one. */
    edit(key: string, field: FieldName, to: string, saved: string) {
      const { typed, problems, busy } = read(key);
      const from = typed[field]?.from ?? saved;
      // A new agent has nothing to go back to. During a save, the agent may just be getting the
      // other text, so going back is a change too.
      const same = key !== newAgent && !busy && to === from;
      put(key, {
        typed: { ...typed, [field]: same ? undefined : { from, to } },
        problems: { ...problems, [field]: undefined },
      });
    },
    /** The person has seen what was saved meanwhile, and wants their own text instead. */
    keepMine(key: string, field: FieldName, saved: string) {
      const to = read(key).typed[field]?.to ?? saved;
      settle(key, field, { from: saved, to });
    },
    takeSaved(key: string, field: FieldName) {
      settle(key, field, undefined);
    },
    discard: (key: string) => put(key, empty()),

    async create(computerId: string): Promise<Saved | undefined> {
      if (!computerId) {
        const other =
          "An agent needs a computer. Connect a computer first. Your text stays here.";
        put(newAgent, { problems: { other } });
        return undefined;
      }
      if (!begin(newAgent)) return undefined;
      const { id, typed } = read(newAgent);
      const result = await api.create({
        id,
        name: typed.name?.to ?? "",
        instructions: typed.instructions?.to ?? "",
        computerId,
        tool: typed.tool?.to as CodingTool | undefined,
        model: typed.model?.to,
        level: typed.level?.to as Level | undefined,
      });
      const now = read(newAgent);
      const discarded = now.id !== id;
      if (!result.ok) {
        const problems = { ...now.problems, other: result.message };
        if (!discarded) put(newAgent, { busy: false, problems });
        return undefined;
      }
      const { agent } = result;
      const rest = discarded ? {} : missing(agent, now.typed);
      const complete = isEmpty(rest);
      if (!discarded) put(newAgent, empty());
      // The agent is there, so the rest is a change to it.
      if (!complete)
        put(agent.id, { typed: rest, problems: { other: notAllSaved } });
      onSaved();
      return { agent, complete };
    },

    async change(agentId: string): Promise<Saved | undefined> {
      if (!begin(agentId)) return undefined;
      const { id, typed } = read(agentId);
      const result = await api.change(agentId, onlyEdits(typed));
      const now = read(agentId);
      const discarded = now.id !== id;
      if (!result.ok) {
        const problems = { ...now.problems, other: result.message };
        if (!discarded) put(agentId, { busy: false, problems });
        return undefined;
      }
      const { agent } = result;
      const rest = discarded ? {} : missing(agent, now.typed, typed);
      const complete = isEmpty(rest);
      if (!discarded)
        put(agentId, {
          ...empty(),
          typed: rest,
          problems: complete ? {} : { other: notAllSaved },
        });
      onSaved();
      return { agent, complete };
    },
  };
}

type Typed = AgentFormState["typed"];

const fields = [
  "name",
  "instructions",
  "computerId",
  "tool",
  "model",
  "level",
] as const;

const isEmpty = (typed: Typed) => Object.keys(onlyEdits(typed)).length === 0;

/** The same without the fields that were changed back. */
function onlyEdits(typed: Typed): AgentChange {
  return Object.fromEntries(
    Object.entries(typed).filter(([, edit]) => edit !== undefined),
  );
}

/**
 * What someone typed that the agent doesn't have. The server cuts off space around a text. A field
 * that wasn't sent keeps its start, because the person hasn't seen what the reply says about it.
 */
function missing(agent: Agent, typed: Typed, sent?: Typed): Typed {
  const rest: Typed = {};
  for (const field of fields) {
    const edit = typed[field];
    if (!edit || edit.to.trim() === agent[field]) continue;
    if (!sent || sent[field]) rest[field] = { from: agent[field], to: edit.to };
    else if (edit.to !== edit.from) rest[field] = edit;
  }
  return rest;
}

function tooLong({ name, instructions }: Typed) {
  return {
    name: excess(name?.to, "A name", 80),
    instructions: excess(instructions?.to, "Instructions", 10_000),
  };
}

function excess(text = "", what: string, limit: number) {
  const length = [...text.trim()].length; // an emoji counts as one, as on the server
  if (length <= limit) return undefined;
  return `That's ${length.toLocaleString("en")} characters. ${what} can have ${limit.toLocaleString("en")}.`;
}

export function changedAgent(
  typed: AgentFormState["typed"],
  saved: Record<FieldName, string>,
) {
  return (Object.keys(typed) as FieldName[]).some(
    (field) => typed[field] && typed[field].to !== saved[field],
  );
}
