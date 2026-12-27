import { createLastSeen } from "./lastSeen";

/**
 * What this browser remembers about a person: the places they used last, which notifications they
 * have seen, what belongs to a page they can go back to, and what they haven't sent. Everything
 * here goes when they sign out, are signed out, or lose the workspace. So whatever says something
 * about a person is stored here and nowhere else. An address, its title and its state stay in the
 * history of the browser.
 */
export type Owner = { accountId: string; workspaceId: string };
export type Reading = {
  read: number[];
  open: number[];
  visited?: number[];
  file?: number;
  offset: number;
};
type Kind =
  "reading" | "places" | "told" | "folded" | "boards" | "page" | "unsent";

/** "boards" are the projects that the person looks at as a board. */
type ListKind = "places" | "told" | "folded" | "boards";

const keyOf = (kind: Kind, { accountId, workspaceId }: Owner, id?: string) =>
  [kind, accountId, workspaceId, ...(id ? [id] : [])].join(".");
const pattern =
  /^(?:reading|places|told|folded|boards|page|unsent)\.([^.]*)\.([^.]*)/;
const signOut = "workngn-sign-out";
const before = "workngn-told"; // older versions kept it for everyone together

/** The browser's own stores can be blocked. Then nothing is remembered, except pages in "own". */
export function createRemembered(
  lasting = () => window.localStorage,
  ofTab = () => window.sessionStorage,
  seen = createLastSeen(),
) {
  const own = new Map<string, string>();

  const paused = new Set<string>();
  const listeners = new Set<() => void>();
  let failed = false;
  function failure() {
    if (failed) return;
    failed = true;
    for (const listener of listeners) listener();
  }

  function read(store: () => Storage, key: string): unknown {
    try {
      return JSON.parse(own.get(key) ?? store().getItem(key) ?? "null");
    } catch {
      return null;
    }
  }

  /** What people wrote matters more than their place in a list, which then only lasts until a reload. */
  function makeRoom() {
    const store = ofTab();
    const keys = Array.from({ length: store.length }, (_, n) => store.key(n));
    for (const key of keys) {
      if (!key?.startsWith("page.")) continue;
      const value = store.getItem(key);
      if (value !== null && !own.has(key)) own.set(key, value);
      store.removeItem(key);
    }
  }

  return {
    failure,
    failed: () => failed,
    onFailure(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    /** The other tabs may still be waiting for the server to tell them. */
    signedOut(accountId: string) {
      paused.add(accountId);
      this.forget((owner) => owner.accountId === accountId);
      try {
        lasting().setItem(signOut, accountId);
        lasting().removeItem(signOut);
      } catch {
        // Then the others hear it from the server.
      }
    },
    /** While a person's pages are open. "onSignOut" runs when they sign out in another tab. */
    watch(accountId: string, onSignOut?: () => void) {
      paused.delete(accountId);
      const stopSaving = (event: StorageEvent) => {
        if (event.key !== signOut || event.newValue !== accountId) return;
        paused.add(accountId);
        this.forget((owner) => owner.accountId === accountId);
        onSignOut?.();
      };
      if (typeof window === "undefined" || !window.addEventListener) return;
      window.addEventListener("storage", stopSaving);
      return () => window.removeEventListener("storage", stopSaving);
    },
    /** What this tab showed last. It's never in a store. */
    seen,
    /** A list of IDs that all tabs share. */
    list(kind: ListKind, owner: Owner): string[] {
      const found = read(lasting, keyOf(kind, owner));
      return Array.isArray(found)
        ? found.filter((id) => typeof id === "string")
        : [];
    },
    saveList(kind: ListKind, owner: Owner, ids: string[]) {
      if (paused.has(owner.accountId)) return;
      try {
        lasting().setItem(keyOf(kind, owner), JSON.stringify(ids));
      } catch {
        failure();
      }
    },
    reading(owner: Owner, run: string): Reading | null {
      const value = read(
        lasting,
        keyOf("reading", owner, run),
      ) as Reading | null;
      const numbers = (list: unknown) =>
        Array.isArray(list) && list.every(Number.isSafeInteger);
      return value &&
        numbers(value.read) &&
        numbers(value.open) &&
        (value.visited === undefined || numbers(value.visited)) &&
        (value.file === undefined || Number.isSafeInteger(value.file)) &&
        Number.isFinite(value.offset)
        ? value
        : null;
    },
    saveReading(
      owner: Owner,
      run: string,
      { read, open, visited, file, offset }: Reading,
    ) {
      if (paused.has(owner.accountId)) return;
      try {
        lasting().setItem(
          keyOf("reading", owner, run),
          JSON.stringify({ read, open, visited, file, offset }),
        );
      } catch {
        failure();
      }
    },
    /** Keeps something for a page of this tab, also after a reload. The page's state gets the ID. */
    savePage(
      owner: Owner,
      value: unknown,
      id = crypto.getRandomValues(new Uint32Array(3)).join("-"),
    ): string {
      if (paused.has(owner.accountId)) return id;
      const key = keyOf("page", owner, id);
      try {
        ofTab().setItem(key, JSON.stringify(value));
        own.delete(key);
      } catch {
        own.set(key, JSON.stringify(value));
        failure();
      }
      return id;
    },
    /** Keep the address and only the IDs of the filters, never a form or an invitation. */
    savePlace(
      owner: Owner,
      path: string,
      state?: { search?: string; find?: string },
    ) {
      if (!isPlace(owner, path)) return;
      this.savePage(
        owner,
        { path, search: state?.search, find: state?.find },
        "last",
      );
    },
    lastPlace(owner: Owner) {
      const last = read(ofTab, keyOf("page", owner, "last")) as {
        path?: unknown;
        search?: unknown;
        find?: unknown;
      } | null;
      if (!last || !isPlace(owner, last.path)) return;
      return {
        to: last.path,
        state: {
          search: typeof last.search === "string" ? last.search : undefined,
          find: typeof last.find === "string" ? last.find : undefined,
        },
      };
    },
    page(owner: Owner, id: unknown): unknown {
      return typeof id === "string"
        ? read(ofTab, keyOf("page", owner, id))
        : null;
    },
    /** What this tab keeps through a reload, see keptUnsent.ts. */
    unsent: (owner: Owner, part?: "tickets" | "runs" | "skills") =>
      read(ofTab, keyOf("unsent", owner, part)),
    saveUnsent(
      owner: Owner,
      value: unknown,
      part?: "tickets" | "runs" | "skills",
    ) {
      if (paused.has(owner.accountId)) return;
      const key = keyOf("unsent", owner, part);
      const save = () => {
        if (value === undefined) ofTab().removeItem(key);
        else ofTab().setItem(key, JSON.stringify(value));
      };
      try {
        save();
      } catch {
        // Without the storage, or if it's still full, the page itself has everything.
        try {
          makeRoom();
          save();
        } catch {
          failure();
        }
      }
    },
    /** Deletes what belongs to these owners. */
    forget(isGone: (owner: Owner) => boolean) {
      seen.forget(isGone);
      const goes = (key: string) => {
        const [, accountId, workspaceId] = pattern.exec(key) ?? [];
        return accountId !== undefined && workspaceId !== undefined
          ? isGone({ accountId, workspaceId })
          : key === before;
      };
      for (const key of own.keys()) if (goes(key)) own.delete(key);
      for (const store of [lasting, ofTab])
        try {
          const all = store();
          const keys = Array.from({ length: all.length }, (_, n) => all.key(n));
          for (const key of keys)
            if (key !== null && goes(key)) all.removeItem(key);
        } catch {
          // The same.
        }
    },
  };
}

// Setup pages such as the example lead back to the workspace root themselves.
function isPlace(owner: Owner, path: unknown): path is string {
  const base = `/w/${owner.workspaceId}/`;
  return (
    typeof path === "string" &&
    path.startsWith(base) &&
    /^(?!example\b|invite\b)[a-z0-9_-]+(?:\/[a-z0-9_-]+)*\/?(?:\?[^#]*)?$/i.test(
      path.slice(base.length),
    )
  );
}

export const remembered = createRemembered();
