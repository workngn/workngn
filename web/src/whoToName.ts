import { createContext } from "react";
import type { AgentsToAsk } from "./askingAgents";
import type { Channel } from "./channels";
import type { Choosable } from "./design";
import type { MemberList, Person } from "./members";
import type { PeopleList, Somebody } from "./people";

export type Nameable = {
  /** Whom the list after "@" offers. */
  offered: Choosable[];
  /** The others in the workspace, who can't see the place. */
  outside: Somebody[];
  /** What the server says about the agents. Missing if it didn't answer. */
  agents?: AgentsToAsk | undefined;
};
/** Whom people can name in a channel or conversation. Missing if the server doesn't answer. */
export type WhoToName = (channelId: string) => Promise<Nameable | undefined>;
export const WhoToNameContext = createContext<WhoToName>(async () => undefined);

type Options = {
  me: string;
  channels: Channel[]; // conversations aren't in here
  members: () => Promise<MemberList>;
  inside: (channelId: string) => Promise<PeopleList>;
  agents?: (channelId: string) => Promise<AgentsToAsk | undefined>;
};

/** Offers only people who can see the place, because the server tells nobody else. */
export function createWhoToName(options: Options): WhoToName {
  return async (channelId) => {
    const channel = options.channels.find(({ id }) => id === channelId);
    const open = channel !== undefined && !channel.private;
    const [all, inside, agents] = await Promise.all([
      options.members(),
      open ? undefined : options.inside(channelId),
      channel ? options.agents?.(channelId) : none, // no answers in a conversation
    ]);
    if (!all.ok || inside?.ok === false) return undefined;
    const here = inside && new Set(inside.people.map(({ id }) => id));
    const people: Person[] = [];
    const outside: Somebody[] = [];
    for (const person of all.members) {
      const { id } = person;
      if (id === options.me) continue;
      if (here && !here.has(id)) outside.push({ id, name: person.name });
      else people.push(person);
    }
    const noteFor = personNotes(people);
    const offered: Choosable[] = people.map((person) => {
      const { id, name } = person;
      const note = noteFor(person);
      return note ? { id, name, note } : { id, name };
    });
    const askable = agents?.agents ?? [];
    const agentNote = agentNotes(askable);
    for (const agent of askable) {
      const { id, name } = agent;
      const note = agentNote(agent) ?? "Agent";
      offered.push({ id, name, agent: true, note });
    }
    // Everyone in a conversation is told anyway.
    if (channel)
      offered.push({
        id: "channel",
        name: "channel",
        everyone: true,
        note: `everyone in #${channel.name}`,
      });
    return { offered, outside, agents };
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

const day = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });
const joined = (person: Person) =>
  `joined ${day.format(new Date(person.joinedAt))}`;

export function personNotes(people: Person[]) {
  const shared = sharedNames(people);
  return (person: Person) =>
    shared.has(plain(person.name)) ? joined(person) : undefined;
}

type NamedAgent = { id: string; name: string; ownerName: string };

export function agentNotes(agents: NamedAgent[]) {
  const shared = sharedNames(agents);
  return (agent: NamedAgent) =>
    shared.has(plain(agent.name)) ? `${agent.ownerName}'s agent` : undefined;
}
