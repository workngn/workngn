const clock = { hour: "numeric", minute: "2-digit" } as const;
const formats = {
  time: new Intl.DateTimeFormat(undefined, clock),
  log: new Intl.DateTimeFormat(undefined, { ...clock, hour: "2-digit" }),
  year: new Intl.DateTimeFormat(undefined, {
    day: "numeric",
    month: "short",
    ...clock,
    year: "numeric",
  }),
};

/**
 * The time of something inside a run, whose day stands above it. A run can cross New Year, even
 * between two events in the same log. For anything else, see sentWhen.
 */
export function runTime(text: string, style: "time" | "log" = "time") {
  const when = new Date(text);
  const sameYear = when.getFullYear() === new Date().getFullYear();
  return formats[sameYear ? style : "year"].format(when);
}
