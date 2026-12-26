const askLimit = 100; // things in one request, as on the server
const pause = 3000; // milliseconds before asking again after a problem

type Options<T> = {
  /** Finds many at once. What the person can't see is missing. Nothing at all after a problem. */
  ask: (names: string[]) => Promise<ReadonlyMap<string, T> | undefined>;
  mayAsk?: (name: string) => boolean;
  isSame: (a: T, b: T) => boolean;
};

/**
 * Knows the things that the texts of a page name, such as tickets. It asks for many at once, and only as
 * long as somebody shows them.
 */
export function createAsking<T>({ ask, mayAsk, isSame }: Options<T>) {
  const listeners = new Set<() => void>();
  const wanted = new Map<string, number>(); // how many messages show the name
  const toAsk = new Set<string>();
  let found: ReadonlyMap<string, T> = new Map();
  let asking = false;
  let retry: ReturnType<typeof setTimeout> | undefined;

  function show(next: Map<string, T>) {
    const same =
      next.size === found.size &&
      [...next].every(([name, one]) => found.get(name) === one);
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
    const names = [...toAsk]
      .filter((name) => !mayAsk || mayAsk(name))
      .slice(0, askLimit);
    if (names.length === 0) return;
    for (const name of names) toAsk.delete(name);
    asking = true;
    const answer = await ask(names);
    asking = false;
    if (!answer) {
      for (const name of names) if (wanted.has(name)) toAsk.add(name);
      retry = setTimeout(askSoon, pause);
      return;
    }
    const next = new Map(found);
    for (const name of names) {
      const one = answer.get(name);
      const old = found.get(name);
      if (one === undefined || !wanted.has(name)) next.delete(name);
      else if (old === undefined || !isSame(old, one)) next.set(name, one);
    }
    show(next);
    askSoon();
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    /** What was found, by name. It is another object whenever something comes, changes or goes. */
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
    /** Forgets the others at once. */
    keep(which: (name: string) => boolean) {
      show(new Map([...found].filter(([name]) => which(name))));
    },
    /** Asks again for all names, or for some. */
    again(which: (name: string) => boolean = () => true) {
      for (const name of wanted.keys()) if (which(name)) toAsk.add(name);
      askSoon();
    },
    stop() {
      clearTimeout(retry);
      retry = undefined;
    },
  };
}
