import { mentionPattern } from "./formatting";
import type { Somebody } from "./people";

/**
 * A name that somebody chose after "@". The box shows "@Bo", and the server gets Bo's ID. So the
 * page remembers where each chosen name is. Without an ID, it's everyone in the channel. An agent
 * is only named: what asks it is sent beside the text, see asking.ts.
 */
export type Chosen = {
  start: number;
  name: string;
  id?: string;
  agent?: true;
  note?: string; // tells two people with the same name apart
  length?: number; // of the name in the box, if somebody typed it by hand in another way
};
/** What is in a box to write in. */
export type Written = { text: string; names: Chosen[] };

const everyone = "channel";
const wordStart = /^[\p{L}\p{N}\p{M}]/u;
const endOf = ({ start, name, length }: Chosen) =>
  start + 1 + (length ?? name.length);

/** Remembers a name that was just written into the box, with a space and the cursor after it. */
export function choose(
  names: Chosen[],
  who: Omit<Chosen, "start">,
  caret: number,
): Chosen[] {
  const start = caret - who.name.length - 2;
  return [...names, { ...who, start }].sort((a, b) => a.start - b.start);
}

/**
 * Moves the chosen names along when the text changes. One that was changed itself, or that is
 * now part of a longer word, is ordinary text from then on, and tells nobody.
 */
export function follow(
  names: Chosen[],
  before: string,
  after: string,
  caret: number,
): Chosen[] {
  // What is behind the cursor didn't change. Two people can have the same name, so comparing only
  // the texts could keep the wrong one. An undo can leave the cursor elsewhere.
  let same = after.length - caret;
  if (!before.endsWith(after.slice(caret))) {
    same = 0;
    while (
      same < Math.min(before.length, after.length) &&
      before.at(-1 - same) === after.at(-1 - same)
    )
      same++;
  }
  const oldEnd = before.length - same;
  const newEnd = after.length - same;
  let from = 0;
  while (from < Math.min(oldEnd, newEnd) && before[from] === after[from])
    from++;
  return names.flatMap((one) => {
    if (one.start < oldEnd && endOf(one) > from) return [];
    const moved = one.start >= oldEnd ? newEnd - oldEnd : 0;
    const next = { ...one, start: one.start + moved };
    const left = [...after.slice(Math.max(0, next.start - 2), next.start)].at(
      -1,
    );
    const right = after.slice(endOf(next), endOf(next) + 2);
    return wordStart.test(left ?? "") || wordStart.test(right) ? [] : [next];
  });
}

/** The text for the server, with an ID in place of each chosen name. */
export function toStored(text: string, names: Chosen[]): string {
  let stored = "";
  let from = 0;
  for (const one of names) {
    stored += text.slice(from, one.start);
    const kind = one.agent ? "agent" : "person";
    stored += one.id ? `<@${kind}:${one.id}>` : "<@channel>";
    from = endOf(one);
  }
  return stored + text.slice(from);
}

/** The other way round, for a box to edit it. An ID of nobody here stays as it is. */
export function toBox(stored: string, people: Somebody[] = []): Written {
  const names: Chosen[] = [];
  let text = "";
  let from = 0;
  for (const match of stored.matchAll(mentionPattern)) {
    const { 0: typed, 1: person, 2: agent, index } = match;
    const id = person ?? agent;
    const name = id ? people.find((one) => one.id === id)?.name : everyone;
    if (!name) continue;
    text += stored.slice(from, index);
    names.push({
      start: text.length,
      name,
      ...(id && { id }),
      ...(agent && { agent: true as const }),
    });
    text += `@${name}`;
    from = index + typed.length;
  }
  return { text: text + stored.slice(from), names };
}

/** Whom the server will tell, and the agents in the text, each one once. */
export function toldBy(names: Chosen[], text = "") {
  const people = new Map<string, Somebody & { note?: string }>();
  const agents = new Map<string, Somebody>();
  for (const { start: _, length: __, id, agent, ...one } of names) {
    if (id && agent) agents.set(id, { id, name: one.name });
    else if (id) people.set(id, { id, ...one });
  }
  return {
    everyone: names.some(({ id }) => !id) || text.includes("<@channel>"),
    people: [...people.values()],
    agents: [...agents.values()],
  };
}

/** Whether the end of a text is inside code, where "@types/node" means nobody. */
export function inCode(text: string): boolean {
  const blocks = text.match(/^ {0,3}```/gm) ?? [];
  if (blocks.length % 2 === 1) return true;
  const line = text.slice(text.lastIndexOf("\n") + 1);
  return !/^ {0,3}```/.test(line) && (line.split("`").length - 1) % 2 === 1;
}

type Nameless = Pick<Somebody, "name">;
const firstName = ({ name }: Nameless) => name.split(/\s/)[0] ?? name;
const comparable = (name: string) => name.normalize().toLowerCase();

/** Not inside a word, an email address, a web address or a mention with an ID. */
const handStart = /(?<![\p{L}\p{N}\p{M}<@/.+%=])@/gu;
/** "@Bo." and "@Bo's" end the name. "@Bob", "@bo-erik" and "@bo.example" go on. */
const goesOn = /^(?:[\p{L}\p{N}\p{M}@]|[-./_]+[\p{L}\p{N}\p{M}])/u;

type Offered = Somebody & {
  everyone?: boolean | undefined;
  agent?: boolean | undefined;
};

/** The end of a name that stands at the beginning of a text, or 0. Spelling and capitals may differ. */
function lengthOf(name: string, text: string): number {
  const wanted = comparable(name);
  // An accent can be a sign of its own, so the typed name can be longer than the real one.
  const most = Math.min(text.length, name.normalize("NFD").length);
  if (!comparable(text.slice(0, most + 1)).startsWith(wanted)) return 0;
  for (let length = 1; length <= most; length++)
    if (
      comparable(text.slice(0, length)) === wanted &&
      !goesOn.test(text.slice(length))
    )
      return length;
  return 0;
}

/** Where an "@" can begin a name that nobody chose from the list. */
export function startsByHand({ text, names }: Written): number[] {
  return [...text.matchAll(handStart)]
    .map(({ index }) => index)
    .filter((index) => {
      const before = text.slice(0, index);
      return (
        wordStart.test(text.slice(index + 1)) &&
        !names.some((one) => one.start <= index && index < endOf(one)) &&
        !/:\/\/\S*$/.test(before) && // inside a web address
        !inCode(before)
      );
    });
}

/**
 * Names that somebody typed in full instead of choosing them from the list. They count if only one
 * is meant. "unclear" are the others, which tell nobody: two have this name, it's the beginning of
 * a longer one, or it's only a first name.
 */
export function typedByHand(
  { text, names }: Written,
  offered: Offered[],
): { names: Chosen[]; unclear: string[] } {
  const found: Chosen[] = [];
  const unclear = new Set<string>();
  for (const index of startsByHand({ text, names })) {
    const rest = text.slice(index + 1);
    const whole = offered.map((one) => ({
      one,
      length: lengthOf(one.name, rest),
    }));
    const length = Math.max(0, ...whole.map((each) => each.length));
    if (length === 0) {
      const first = Math.max(
        0,
        ...offered.map((one) => lengthOf(firstName(one), rest)),
      );
      if (first > 0) unclear.add(rest.slice(0, first));
      continue;
    }
    const [match, another] = whole.filter((each) => each.length === length);
    const typed = comparable(rest.slice(0, length));
    const longer = offered.some(({ name }) => {
      const other = comparable(name);
      return (
        other.startsWith(typed) && /^[\s-]/.test(other.slice(typed.length))
      );
    });
    if (!match || another || longer) {
      unclear.add(rest.slice(0, length));
      continue;
    }
    const { id, name, everyone: all, agent } = match.one;
    found.push({
      start: index,
      name,
      ...(!all && { id }),
      ...(agent && { agent: true as const }),
      ...(length !== name.length && { length }),
    });
  }
  return { names: found, unclear: [...unclear] };
}

/**
 * People who can't see the place, but whose name somebody typed by hand after "@": all of it, or
 * the first name if nobody who can see it has the same one. The server tells them nothing.
 */
export function typedOutsiders(
  { text, names }: Written,
  outside: Somebody[],
  inside: Nameless[],
): Somebody[] {
  const found = new Set<Somebody>();
  for (const { index } of text.matchAll(/(?<![\p{L}\p{N}\p{M}])@/gu)) {
    if (names.some(({ start }) => start === index)) continue;
    if (inCode(text.slice(0, index))) continue;
    // Keep the original offsets for chosen names and code. Only compare normalized text.
    const typed = comparable(text.slice(index + 1));
    const standsAt = (name: string) => {
      const wanted = comparable(name);
      return (
        typed.startsWith(wanted) &&
        !/^[\p{L}\p{N}\p{M}]/u.test(typed.slice(wanted.length))
      );
    };
    if (inside.some(({ name }) => standsAt(name))) continue;
    const whole = outside.filter(({ name }) => standsAt(name));
    const first = outside.filter(
      (one) =>
        standsAt(firstName(one)) &&
        !inside.some(
          (other) =>
            comparable(firstName(other)) === comparable(firstName(one)),
        ),
    );
    for (const one of whole.length > 0 ? whole : first) found.add(one);
  }
  return [...found];
}
