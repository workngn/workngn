import { createAsking } from "./namedThings";
import type { Project } from "./projects";
import type { Ticket, TicketList } from "./tickets";
import { ticketNumber } from "./ticketWords";

// Not a part of a longer word or number, such as UTF-8-BOM or X-APP-12.
const pattern =
  /(?<![\p{L}\p{M}\p{N}_/-])([A-Z]{2,6}-[1-9]\d{0,8})(?![\p{L}\p{M}\p{N}_]|-[\p{L}\p{N}])/u;

/** Cuts a text at what could be names of tickets, such as APP-12. Every second piece is one. */
export const splitNames = (text: string): string[] => text.split(pattern);

export type TicketCards = ReturnType<typeof createTicketCards>;

/**
 * Knows the tickets whose names are on the page. It asks only for names that begin like one of this
 * person's projects. So a name that belongs to a hidden project isn't even asked for, and the page
 * treats it like any other word.
 */
export function createTicketCards(
  ask: (names: string[]) => Promise<TicketList>,
) {
  let projects = new Map<string, Project>(); // by prefix
  const projectOf = (name: string) => projects.get(name.split("-")[0] ?? "");
  const prefixOf = (ticket: Ticket) =>
    [...projects.values()].find(({ id }) => id === ticket.projectId)?.prefix;

  const asking = createAsking<Ticket>({
    async ask(names) {
      const result = await ask(names);
      if (!result.ok) return undefined;
      const found = new Map<string, Ticket>();
      for (const ticket of result.tickets) {
        const prefix = prefixOf(ticket);
        if (prefix) found.set(ticketNumber(prefix, ticket.number), ticket);
      }
      return found;
    },
    mayAsk: (name) => projectOf(name) !== undefined,
    isSame: isSameTicket,
  });
  const { subscribe, current, want, stop } = asking;

  /** Asks again for all names, or only for those of the projects with this home channel. */
  function reload(home?: string) {
    asking.again((name) => !home || projectOf(name)?.homeChannelId === home);
  }

  return {
    subscribe,
    current,
    want,
    /** The projects that this person can see. The tickets of any other project go at once. */
    setProjects(list: Project[]) {
      projects = new Map(list.map((project) => [project.prefix, project]));
      asking.keep((name) => projectOf(name) !== undefined);
      reload();
    },
    reload,
    stop,
  };
}

export const isSameTicket = (a: Ticket, b: Ticket) =>
  a.id === b.id &&
  a.version === b.version &&
  a.assignee?.name === b.assignee?.name &&
  a.assignee?.left === b.assignee?.left;
