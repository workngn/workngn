const clock = { hour: "numeric", minute: "2-digit" } as const;
const longDay = { day: "numeric", month: "long", ...clock } as const;
const day = { day: "numeric", month: "short" } as const;
const styles = {
  time: { timeStyle: "short" },
  clock,
  seconds: { hour: "numeric", minute: "numeric", second: "numeric" },
  seen: longDay,
  seenYear: { ...longDay, year: "numeric" },
  log: { ...clock, hour: "2-digit" },
  weekday: { weekday: "long" },
  pause: { weekday: "long", ...clock },
  invite: longDay,
  day,
  date: { dateStyle: "medium" },
  long: { dateStyle: "long" },
  full: { dateStyle: "full" },
  thisYear: { ...day, ...clock },
  year: { ...day, ...clock, year: "numeric" },
  history: { dateStyle: "medium", timeStyle: "short" },
  message: { dateStyle: "full", timeStyle: "short" },
  conversation: { dateStyle: "full", timeStyle: "medium" },
} as const;

type Style = keyof typeof styles;
const formats = new Map<Style, Intl.DateTimeFormat>();
let zone: string | undefined;

// A formatter remembers the zone it was created in. Cache it only while
// the shared calendar is watching for a move.
export function watchZone(next?: string) {
  if (next !== zone) formats.clear();
  zone = next;
}

export function localFormat(style: Style, locale?: string) {
  const known = locale === undefined && formats.get(style);
  if (known) return known;
  const format = new Intl.DateTimeFormat(locale, styles[style]);
  if (zone && locale === undefined) formats.set(style, format);
  return format;
}
