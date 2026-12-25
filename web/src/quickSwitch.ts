import type { Channel } from "./channels";
import { type Conversation, namesOf } from "./direct";
import type { Person } from "./members";
import type { Project } from "./projects";
import type { Ticket } from "./tickets";
import type { Workspace } from "./workspaces";

/** Something that a person can jump to. */
export type Jump = {
  /** Such as "c/123". It says the same place in every list. */
  key: string;
  name: string;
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
  const withOne = new Map(
    conversations.flatMap(({ id, people }) =>
      people.length === 1 && people[0] ? [[people[0].id, id] as const] : [],
    ),
  );
  const listed = new Set(others.map(({ id }) => withOne.get(id)));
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
      const twice = others.some(
        (one) => one.id !== id && one.name.toLowerCase() === name.toLowerCase(),
      );
      return {
        key: conversation ? `c/${conversation}` : `person/${id}`,
        name,
        note: twice ? `joined ${dayOf(person)}` : "Person",
        sign: "person",
        ...(conversation ? { to: `${base}/c/${conversation}` } : { start: id }),
      };
    }),
    ...conversations
      .filter(({ id }) => !listed.has(id))
      .map(
        (one): Jump => ({
          key: `c/${one.id}`,
          name: namesOf(one),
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

const day = new Intl.DateTimeFormat(undefined, { dateStyle: "long" });
const dayOf = ({ joinedAt }: Person) => day.format(new Date(joinedAt));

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
      number: `${project.prefix}-${number}`,
      to: `${base}/p/${projectId}/t/${id}`,
    }
  );
}

const most = 8; // more than that, and typing another letter is faster

/**
 * The places that fit what was typed. All words must be in the name. Names that start with it come
 * first, then those with words that start with it. "last" are the keys of the places used last.
 */
export function findPlaces(
  places: Jump[],
  typed: string,
  last: string[],
): Jump[] {
  const wanted = plain(typed.replace(/^\s*[#@]/, ""));
  const words = wanted.split(/\s+/).filter(Boolean);
  if (words.length === 0) return [];
  const rank = (name: string) => {
    if (name.startsWith(wanted)) return 0;
    return words.every((word) => hasBeginning(name, word)) ? 1 : 2;
  };
  const used = ({ key }: Jump) => {
    const at = last.indexOf(key);
    return at < 0 ? last.length : at;
  };
  return places
    .map((place) => ({ place, name: plain(place.name) }))
    .filter(({ name }) => words.every((word) => name.includes(word)))
    .map(({ place, name }) => ({ place, rank: rank(name) }))
    .sort((a, b) => a.rank - b.rank || used(a.place) - used(b.place))
    .slice(0, most)
    .map(({ place }) => place);
}

/** Small letters without accents, so that "joao" finds "João". */
const plain = (text: string) =>
  text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().trim();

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
const nameFor = (accountId: string, workspaceId = "") =>
  `places.${accountId}.${workspaceId}`;

/**
 * The places each person used last, in this browser. It only keeps IDs. Their names always come
 * from the server, so nobody finds one that they can't see any more. Without storage, it's empty.
 */
export function createLastPlaces(store = () => window.localStorage) {
  function of(accountId: string, workspaceId: string): string[] {
    try {
      const found: unknown = JSON.parse(
        store().getItem(nameFor(accountId, workspaceId)) ?? "[]",
      );
      return Array.isArray(found)
        ? found.filter((key) => typeof key === "string")
        : [];
    } catch {
      return [];
    }
  }
  return {
    of,
    add(accountId: string, workspaceId: string, key: string) {
      const others = of(accountId, workspaceId).filter((one) => one !== key);
      try {
        store().setItem(
          nameFor(accountId, workspaceId),
          JSON.stringify([key, ...others].slice(0, kept)),
        );
      } catch {
        // Some browsers block storage. Typing still finds everything.
      }
    },
    /** For someone who chose to sign out. */
    forget(accountId: string) {
      try {
        const all = store();
        const keys = Array.from({ length: all.length }, (_, n) => all.key(n));
        for (const key of keys)
          if (key?.startsWith(nameFor(accountId))) all.removeItem(key);
      } catch {
        // The same.
      }
    },
  };
}

export const lastPlaces = createLastPlaces();

type Keys = Pick<
  KeyboardEvent,
  "key" | "code" | "metaKey" | "ctrlKey" | "altKey" | "shiftKey"
>;

/** Cmd+K on a Mac, and Ctrl+K elsewhere. On a Mac, Ctrl+K deletes the rest of a line. */
export function isShortcut(keys: Keys, mac: boolean): boolean {
  if (keys.altKey || keys.shiftKey) return false;
  if (mac ? !keys.metaKey || keys.ctrlKey : !keys.ctrlKey || keys.metaKey)
    return false;
  // A Russian or Greek keyboard has another letter on that key.
  const latin = /^[a-z]$/i.test(keys.key);
  return latin ? keys.key.toLowerCase() === "k" : keys.code === "KeyK";
}
