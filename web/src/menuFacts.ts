import { nameInList } from "./people";

/** The place comes first, because a long name of a workspace would hide it. */
export const namedPlace = (place: string, workspace?: string) =>
  workspace ? `${place} – ${nameInList(workspace)}` : place;

/** One line of the menu, as the bar on a phone needs it. */
export type MenuRow = {
  /** Marked as a place with something new, like a channel with unread messages. */
  unread: boolean;
  /** How many things wait for the person there. Only the inbox shows a number. */
  waiting: number;
};

/**
 * What stands beside "Menu" on a phone: the same number as beside the inbox, so that it agrees with
 * the computer. Places with something new have no number, only the word, as in the menu itself.
 */
export function newsOf(rows: MenuRow[]) {
  const waiting = rows.reduce((all, row) => all + row.waiting, 0);
  return { waiting, unread: rows.some((row) => row.unread) };
}
