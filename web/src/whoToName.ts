import { createContext } from "react";
import type { AgentList } from "./agents";
import type { AgentsToAsk } from "./askingAgents";
import type { Channel } from "./channels";
import type { Choosable } from "./design";
import type { Live } from "./live";
import { localFormat } from "./localTime";
import type { MemberList, Person } from "./members";
import type { PeopleList, Somebody } from "./people";

export type Nameable = {
  /** Whom the list after "@" offers. */
  offered: Choosable[];
  /** The others in the workspace, who can't see the place. */
  outside: Somebody[];
  /** What the server says about the agents. Missing if it didn't answer. */
  agents?: AgentsToAsk | undefined;
  /** All agents of the workspace, if none of them answers in this channel. */
  silent?: Somebody[];
  agentProblem?: boolean;
  /** Who can read the place. Only for somebody who is new and can't know it yet. */
  readers?: string;
};
/** Whom people can name in a channel or conversation. Missing if the server doesn't answer. */
export type WhoToName = (
  channelId: string,
  previous?: Nameable,
) => Promise<Nameable | undefined>;
export const WhoToNameContext = createContext<{
  whoToName: WhoToName;
  reach?: ReturnType<typeof channelReach>;
  live?: Live;
}>({ whoToName: async () => undefined });

const firstHour = 60 * 60 * 1000;

type Options = {
  me: string;
  channels: Channel[]; // conversations aren't in here
  members: () => Promise<MemberList>;
  inside: (channelId: string) => Promise<PeopleList>;
  agents?: (channelId: string) => Promise<AgentsToAsk | undefined>;
  allAgents?: () => Promise<AgentList>;
};

/** Offers only people who can see the place, because the server tells nobody else. */
export function createWhoToName(options: Options): WhoToName {
  return async (channelId, previous) => {
    const channel = options.channels.find(({ id }) => id === channelId);
    const open = channel !== undefined && !channel.private;
    const [all, inside, answer, every] = await Promise.all([
      options.members(),
      open ? undefined : options.inside(channelId),
      channel ? options.agents?.(channelId) : none, // no answers in a conversation
      channel && options.allAgents?.(),
    ]);
    if (!all.ok || inside?.ok === false) return undefined;
    const me = all.members.find(({ id }) => id === options.me);
    const newHere = me && Date.now() - Date.parse(me.joinedAt) < firstHour;
    const here = inside && new Set(inside.people.map(({ id }) => id));
    const people: Person[] = [];
    const outside: Somebody[] = [];
    for (const person of all.members) {
      const { id } = person;
      if (id === options.me) continue;
      if (here && !here.has(id)) outside.push({ id, name: person.name });
      else people.push(person);
    }
    const offered = personChoices(people);
    const missing = Boolean(channel && options.agents && !answer);
    const agents = missing ? previous?.agents : answer;
    const askable = agents?.agents ?? [];
    const agentNote = agentNotes(askable);
    for (const agent of askable) {
      const { id, name } = agent;
      const note = agentNote(agent) ?? "Agent";
      offered.push({
        id,
        name,
        agent: true,
        note: newHere ? `${note} (AI program)` : note,
      });
    }
    // Everyone in a conversation is told anyway.
    if (channel)
      offered.push({
        id: "channel",
        name: "channel",
        everyone: true,
        note: `everyone in #${channel.name}`,
      });
    const needsList = agents && askable.length === 0;
    const silent =
      needsList && every?.ok
        ? every.agents.filter(({ archived }) => !archived)
        : needsList && every?.ok === false
          ? (previous?.silent ?? [])
          : [];
    return {
      offered,
      outside,
      agents,
      silent,
      agentProblem: missing || Boolean(needsList && every?.ok === false),
      ...(newHere && { readers: readersOf(channel) }),
    };
  };
}

function readersOf(channel: Channel | undefined) {
  if (!channel) return "Only the people in this conversation can read this.";
  return channel.private
    ? `Only the people in #${channel.name} can read this.`
    : "Everyone in this workspace can read this.";
}

/** How many others are in a channel. A public one can have more readers, but "@channel" tells only these. */
export function channelReach(me: string, inside: Options["inside"]) {
  return async (channelId: string) => {
    const result = await inside(channelId);
    return result.ok
      ? result.people.filter(({ id }) => id !== me).length
      : undefined;
  };
}

const none: AgentsToAsk = { agents: [], minutes: 0, cost: 0 };

const plain = (name: string) => name.normalize().toLowerCase();
function sharedNames(list: Pick<Person, "id" | "name">[]) {
  const first = new Map<string, string>();
  const shared = new Set<string>();
  for (const { id, name } of list) {
    const key = plain(name);
    const seen = first.get(key);
    if (seen === undefined) first.set(key, id);
    else if (seen !== id) shared.add(key);
  }
  return shared;
}

const joined = (person: Person) =>
  `joined ${localFormat("long").format(new Date(person.joinedAt))}`;

export function personNotes(people: Person[]) {
  const shared = sharedNames(people);
  const notes = new Map<string, string>();
  const dates = new Map<string, Person>();
  const withTime = (person: Person) =>
    `${joined(person)} at ${localFormat("seconds").format(new Date(person.joinedAt))}`;
  for (const person of people) {
    const name = plain(person.name);
    if (!shared.has(name)) continue;
    const note = joined(person);
    const first = dates.get(name + note);
    if (first) {
      notes.set(first.id, withTime(first));
      notes.set(person.id, withTime(person));
    } else {
      dates.set(name + note, person);
      notes.set(person.id, note);
    }
  }
  return (person: Pick<Person, "id">) => notes.get(person.id);
}

export function personChoices(people: Person[]): Choosable[] {
  const noteFor = personNotes(people);
  return people.map((person) => {
    const { id, name } = person;
    const note = noteFor(person);
    return note ? { id, name, note } : { id, name };
  });
}

type NamedAgent = { id: string; name: string; ownerName: string };

export function agentNotes(agents: NamedAgent[]) {
  const shared = sharedNames(agents);
  return (agent: NamedAgent) =>
    shared.has(plain(agent.name)) ? `${agent.ownerName}'s agent` : undefined;
}
