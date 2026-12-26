import { localFormat } from "./localTime";

/**
 * Today only the time, otherwise the day too. The line with the day is often out of view, and a
 * single message has none, so an old question would look like one from today.
 */
export function sentWhen(at: Date, now = new Date()) {
  const which =
    at.toDateString() === now.toDateString()
      ? "time"
      : at.getFullYear() === now.getFullYear()
        ? "thisYear"
        : "year";
  return localFormat(which).format(at);
}
