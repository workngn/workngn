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
    const others = all.members.filter(({ id }) => id !== options.me);
    const people = others.filter(({ id }) => !here || here.has(id));
    const outside = others
      .filter((one) => !people.includes(one))
      .map(({ id, name }) => ({ id, name }));
    const offered: Choosable[] = people.map((person) => {
      const twice = people.some(
        (other) => other.id !== person.id && sameName(other, person),
      );
      const { id, name } = person;
      return twice ? { id, name, note: joined(person) } : { id, name };
    });
    const askable = agents?.agents ?? [];
    for (const { id, name, ownerName } of askable) {
      const twice = askable.some(
        (other) => other.id !== id && sameName(other, { name }),
      );
      const note = twice ? `${ownerName}'s agent` : "Agent";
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

type Named = Pick<Person, "name">;
const sameName = (a: Named, b: Named) =>
  a.name.normalize().toLowerCase() === b.name.normalize().toLowerCase();

const day = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });
const joined = (person: Person) =>
  `joined ${day.format(new Date(person.joinedAt))}`;
