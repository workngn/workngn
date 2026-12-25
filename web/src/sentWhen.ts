const day = {
  day: "numeric",
  month: "short",
  hour: "numeric",
  minute: "2-digit",
} as const;
const formats = {
  today: new Intl.DateTimeFormat(undefined, { timeStyle: "short" }),
  thisYear: new Intl.DateTimeFormat(undefined, day),
  before: new Intl.DateTimeFormat(undefined, { ...day, year: "numeric" }),
};

/**
 * Today only the time, otherwise the day too. The line with the day is often out of view, and a
 * single message has none, so an old question would look like one from today.
 */
export function sentWhen(at: Date, now = new Date()) {
  const which =
    at.toDateString() === now.toDateString()
      ? "today"
      : at.getFullYear() === now.getFullYear()
        ? "thisYear"
        : "before";
  return formats[which].format(at);
}
