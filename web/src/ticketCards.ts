import type { Project } from "./projects";
import type { Ticket, TicketList } from "./tickets";
import { ticketNumber } from "./ticketWords";

const askLimit = 100; // names in one request, as on the server
const pause = 3000; // milliseconds before asking again after a problem

// Not a part of a longer word or number, such as UTF-8-BOM or X-APP-12.
const pattern =
  /(?<![\p{L}\p{M}\p{N}_/-])([A-Z]{2,6}-[1-9]\d{0,8})(?![\p{L}\p{M}\p{N}_]|-[\p{L}\p{N}])/u;

/** Cuts a text at what could be names of tickets, such as APP-12. Every second piece is one. */
export const splitNames = (text: string): string[] => text.split(pattern);

export type TicketCards = ReturnType<typeof createTicketCards>;

/**
 * Knows the tickets whose names are on the page. It asks for many at once, and only for names that
 * begin like one of this person's projects. So a name that belongs to a hidden project isn't even
 * asked for, and the page treats it like any other word.
 */
export function createTicketCards(
  ask: (names: string[]) => Promise<TicketList>,
) {
  const listeners = new Set<() => void>();
  const wanted = new Map<string, number>(); // how many messages show the name
  const toAsk = new Set<string>();
  let projects = new Map<string, Project>(); // by prefix
  let found: ReadonlyMap<string, Ticket> = new Map();
  let asking = false;
  let retry: ReturnType<typeof setTimeout> | undefined;

  const projectOf = (name: string) => projects.get(name.split("-")[0] ?? "");

  function show(next: Map<string, Ticket>) {
    const same =
      next.size === found.size &&
      [...next].every(([name, ticket]) => found.get(name) === ticket);
    if (same) return;
    found = next;
    for (const listener of listeners) listener();
  }

  function askSoon() {
    clearTimeout(retry);
    retry = undefined;
    // All messages of a page want their names in the same moment.
    queueMicrotask(askNow);
  }

  async function askNow() {
    if (asking || retry) return;
    const names = [...toAsk].filter(projectOf).slice(0, askLimit);
    if (names.length === 0) return;
    for (const name of names) toAsk.delete(name);
    asking = true;
    const result = await ask(names);
    asking = false;
    if (!result.ok) {
      for (const name of names) if (wanted.has(name)) toAsk.add(name);
      retry = setTimeout(askSoon, pause);
      return;
    }
    const next = new Map(found);
    for (const name of names) {
      const ticket = result.tickets.find((one) => {
        const prefix = prefixOf(one);
        return prefix && name === ticketNumber(prefix, one.number);
      });
      const old = found.get(name);
      if (!ticket || !wanted.has(name)) next.delete(name);
      else if (!isSame(old, ticket)) next.set(name, ticket);
    }
    show(next);
    askSoon();
  }

  const prefixOf = (ticket: Ticket) =>
    [...projects.values()].find(({ id }) => id === ticket.projectId)?.prefix;

  /** Asks again for all names, or only for those of the projects with this home channel. */
  function reload(home?: string) {
    for (const name of wanted.keys())
      if (!home || projectOf(name)?.homeChannelId === home) toAsk.add(name);
    askSoon();
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    /** The tickets by name. It is another object whenever a card comes, changes or goes. */
    current: () => found,
    /** Says that a message shows these names. Call what it returns when it no longer does. */
    want(names: string[]) {
      for (const name of names) {
        const count = wanted.get(name) ?? 0;
        wanted.set(name, count + 1);
        if (count === 0) toAsk.add(name);
      }
      askSoon();
      return () => {
        const next = new Map(found);
        for (const name of names) {
          const count = wanted.get(name) ?? 0;
          if (count > 1) wanted.set(name, count - 1);
          else {
            // Nobody keeps it up to date from now on, so it's forgotten.
            wanted.delete(name);
            toAsk.delete(name);
            next.delete(name);
          }
        }
        show(next);
      };
    },
    /** The projects that this person can see. The tickets of any other project go at once. */
    setProjects(list: Project[]) {
      projects = new Map(list.map((project) => [project.prefix, project]));
      show(new Map([...found].filter(([name]) => projectOf(name))));
      reload();
    },
    reload,
    stop() {
      clearTimeout(retry);
      retry = undefined;
    },
  };
}

const isSame = (a: Ticket | undefined, b: Ticket) =>
  a?.id === b.id &&
  a.version === b.version &&
  a.assignee?.name === b.assignee?.name;
