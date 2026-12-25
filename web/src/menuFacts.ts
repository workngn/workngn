/** One line of the menu, as the bar on a phone needs it. */
export type MenuRow = {
  /** Marked as a place with something new, like a channel with unread messages. */
  unread: boolean;
  /** Shows a number of things that wait for the person, like the inbox. */
  counted: boolean;
};

/**
 * How many places of the menu have something new. This is the number beside "Menu" on a
 * phone. The lines marked as unread count. The inbox repeats what is new in them, so it
 * counts only when no line is marked: then it is one place, however much waits in it.
 * That is the case for a mention in a muted channel, which shows only in the inbox.
 */
export function placesWithNews(rows: MenuRow[]) {
  const unread = rows.filter((row) => row.unread).length;
  if (unread > 0) return unread;
  return rows.some((row) => row.counted) ? 1 : 0;
}
