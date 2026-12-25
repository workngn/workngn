import { isMessage, type Place } from "./messages";
import type { Draft, Edit, Outgoing } from "./outbox";
import { type Owner, remembered } from "./remembered";
import type { KeptFiles } from "./uploads";

/** What someone wrote in one workspace and that isn't sent. */
export type Unsent = {
  entries: Outgoing[];
  edits?: Edit[];
  drafts: (Draft & { place: Place })[];
  waiting: KeptFiles[]; // files that aren't in a message yet
};
export type Keeper = {
  read: () => Unsent;
  write: (unsent: Unsent) => void;
};

const isPlace = (value: Partial<Place> | undefined) =>
  typeof value?.channelId === "string" &&
  ["string", "undefined"].includes(typeof value.threadId);

const listFrom = <T>(value: T[] | undefined) =>
  Array.isArray(value) ? value : [];

/**
 * Keeps what isn't sent through a reload. A phone throws the page away while it sleeps, and loads
 * it again later. The browser's storage for this one tab ends with the tab, and remembered.ts
 * clears it when the session ends. "isKept" says whether the writer's page is still open: after
 * that, a late answer must not bring anything back.
 */
export function createKeeper(
  owner: Owner,
  isKept: () => boolean,
  store: Pick<typeof remembered, "unsent" | "saveUnsent"> = remembered,
): Keeper {
  return {
    read() {
      const kept = store.unsent(owner) as Partial<Unsent> | null;
      return {
        entries: listFrom(kept?.entries).filter(
          (one) =>
            isPlace(one) &&
            typeof one.id === "string" &&
            typeof one.text === "string",
        ),
        drafts: listFrom(kept?.drafts).filter(
          (one) => isPlace(one?.place) && typeof one.text === "string",
        ),
        edits: listFrom(kept?.edits).filter(
          (one) =>
            isPlace(one?.place) &&
            typeof one.text === "string" &&
            typeof one.seen === "string" &&
            Array.isArray(one.names) &&
            one.names.every(
              (name) =>
                typeof name?.name === "string" && Number.isInteger(name.start),
            ) &&
            isMessage(one.original) &&
            one.original.author.id === owner.accountId &&
            Number.isFinite(Date.parse(one.original.sentAt)),
        ),
        waiting: listFrom(kept?.waiting).filter(
          (one) =>
            isPlace(one?.place) &&
            Array.isArray(one.files) &&
            one.files.every((file) => typeof file?.name === "string"),
        ),
      };
    },
    write(unsent) {
      if (!isKept()) return;
      const isEmpty = [
        unsent.entries,
        unsent.drafts,
        unsent.edits ?? [],
        unsent.waiting,
      ].every((list) => list.length === 0);
      store.saveUnsent(owner, isEmpty ? undefined : unsent);
    },
  };
}
