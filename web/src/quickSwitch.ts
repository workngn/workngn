import type { Channel } from "./channels";
import { type Conversation, namesOf } from "./direct";
import type { Person } from "./members";
import type { Project } from "./projects";
import { remembered } from "./remembered";
import { unquoted } from "./search";
import type { Ticket } from "./tickets";
import { ticketNumber, ticketPath } from "./ticketWords";
import { personNotes } from "./whoToName";
import type { Workspace } from "./workspaces";

/** Something that a person can jump to. */
export type Jump = {
  /** Such as "c/123". It says the same place in every list. */
  key: string;
  name: string;
  /** The name without joining dates, for matching and ranking. */
  matchName?: string;
  /** What kind of place it is, in words. */
  note: string;
  sign:
    | "channel"
    | "private"
    | "person"
    | "group"
    | "project"
    | "ticket"
    | "workspace";
  /** How many others are in a group. */
  others?: number;
  /** Such as "PAY-12". Only a ticket has one. */
  number?: string;
  /** Its address. Someone without a conversation has no address yet. */
  to?: string;
  /** The ID of the person to start a conversation with. */
  start?: string;
};

type Here = {
  base: string; // the workspace's address, such as "/w/123"
  accountId: string;
  channels: Channel[];
  conversations: Conversation[];
  people: Person[];
  projects: Project[];
  workspaces: Pick<Workspace, "id" | "name">[]; // the other ones
};

/** Every place the page knows already. The server only gave it what this person may see. */
export function placesOf(here: Here): Jump[] {
  const { base, conversations } = here;
  const others = here.people.filter(({ id }) => id !== here.accountId);
  const noteFor = personNotes(here.people);
  const withOne = new Map(
    conversations.flatMap((one) =>
      one.people.length === 1 && one.people[0]
        ? [[one.people[0].id, one] as const]
        : [],
    ),
  );
  const listed = new Set(others.map(({ id }) => withOne.get(id)?.id));
  return [
    ...here.channels.map(
      ({ id, name, archived, private: hidden }): Jump => ({
        key: `c/${id}`,
        name,
        note: archived ? "Archived channel" : "Channel",
        sign: hidden ? "private" : "channel",
        to: `${base}/c/${id}`,
      }),
    ),
    ...others.map((person): Jump => {
      const { id, name } = person;
      const conversation = withOne.get(id);
      return {
        key: conversation ? `c/${conversation.id}` : `person/${id}`,
        matchName: name,
        name: conversation ? namesOf(conversation, noteFor) : name,
        note: conversation ? "Person" : (noteFor(person) ?? "Person"),
        sign: "person",
        ...(conversation
          ? { to: `${base}/c/${conversation.id}` }
          : { start: id }),
      };
    }),
    ...conversations
      .filter(({ id }) => !listed.has(id))
      .map(
        (one): Jump => ({
          key: `c/${one.id}`,
          name: namesOf(one, noteFor),
          matchName: namesOf(one),
          note: "Direct message",
          sign: one.people.length > 1 ? "group" : "person",
          others: one.people.length,
          to: `${base}/c/${one.id}`,
        }),
      ),
    ...here.projects.map(({ id, prefix, name, homeChannelId }): Jump => {
      const home = here.channels.find((one) => one.id === homeChannelId);
      return {
        key: `p/${id}`,
        name: `${prefix} ${name}`,
        note: home?.archived ? "Archived project" : "Project",
        sign: "project",
        to: `${base}/p/${id}`,
      };
    }),
    ...workspacePlaces(here.workspaces),
  ];
}

export const workspacePlaces = (
  workspaces: Pick<Workspace, "id" | "name">[],
): Jump[] =>
  workspaces.map(({ id, name }) => ({
    key: `w/${id}`,
    name,
    note: "Workspace",
    sign: "workspace",
    to: `/w/${id}`,
  }));

/** Nothing for a ticket whose project the page doesn't know, because it has no number then. */
export function ticketPlace(
  base: string,
  { id, projectId, number, title }: Ticket,
  projects: Project[],
): Jump | undefined {
  const project = projects.find((one) => one.id === projectId);
  return (
    project && {
      key: `t/${id}`,
      name: title,
      note: "Ticket",
      sign: "ticket",
      number: ticketNumber(project.prefix, number),
      to: `${base}/${ticketPath(projectId, id)}`,
    }
  );
}

const most = 8; // more than that, and typing another letter is faster

/**
 * Exact names come first, then names that start with the text, then word beginnings.
 * All words must be in the name. "last" are the keys of the places used last.
 */
export function findPlaces(
  places: Jump[],
  typed: string,
  last: string[],
): Jump[] {
  const wanted = plain(unquoted(typed).replace(/^[#@]/, ""));
  const words = wanted.match(/[\p{L}\p{N}]+/gu) ?? [];
  if (words.length === 0) return [];
  const rank = (name: string) => {
    if (name === wanted) return -1;
    if (name.startsWith(wanted)) return 0;
    return words.every((word) => hasBeginning(name, word)) ? 1 : 2;
  };
  const used = ({ key }: Jump) => {
    const at = last.indexOf(key);
    return at < 0 ? last.length : at;
  };
  // Other workspaces only appear in Jump to. Keep the same local names as Search.
  let local = 0;
  let workspaces = 0;
  return places
    .map((place) => ({ place, name: plain(place.matchName ?? place.name) }))
    .filter(({ name }) => words.every((word) => name.includes(word)))
    .map(({ place, name }) => ({ place, rank: rank(name) }))
    .sort((a, b) => a.rank - b.rank || used(a.place) - used(b.place))
    .filter(({ place }) =>
      place.sign === "workspace" ? ++workspaces <= most : ++local <= most,
    )
    .map(({ place }) => place);
}

/** Small letters without accents, so that "joao" finds "João". Also without the signs of nameInList. */
const plain = (text: string) =>
  text
    .normalize("NFD")
    .replace(/[\p{M}\u2068\u2069]/gu, "")
    .toLowerCase()
    .trim();

/** Whether a word in the name starts like this. */
function hasBeginning(name: string, word: string): boolean {
  for (let at = name.indexOf(word); at >= 0; at = name.indexOf(word, at + 1))
    if (at === 0 || !/[\p{L}\p{N}]/u.test(name[at - 1] ?? "")) return true;
  return false;
}

/** The key of the place at an address. A thread belongs to its channel, and a board to its project. */
export function placeAt(pathname: string): string | undefined {
  const [, kind, id, ticket] =
    /^\/w\/[^/]+\/(c|p)\/([^/]+)(?:(?:\/board)?\/t\/([^/]+))?/.exec(pathname) ??
    [];
  if (!kind || !id) return undefined;
  return kind === "p" && ticket ? `t/${ticket}` : `${kind}/${id}`;
}

const kept = 20;

/**
 * The places each person used last, in this browser. It only keeps IDs. Their names always come
 * from the server, so nobody finds one that they can't see any more. Without storage, it's empty.
 */
export function createLastPlaces(store = remembered) {
  const of = (accountId: string, workspaceId: string) =>
    store.list("places", { accountId, workspaceId });
  return {
    of,
    add(accountId: string, workspaceId: string, key: string) {
      const others = of(accountId, workspaceId).filter((one) => one !== key);
      store.saveList(
        "places",
        { accountId, workspaceId },
        [key, ...others].slice(0, kept),
      );
    },
  };
}

export const lastPlaces = createLastPlaces();
