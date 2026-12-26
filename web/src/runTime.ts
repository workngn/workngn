import { localFormat } from "./localTime";

/**
 * The time of something inside a run, whose day stands above it. A run can cross New Year, even
 * between two events in the same log. For anything else, see sentWhen.
 */
export function runTime(text: string, style: "time" | "log" = "time") {
  const when = new Date(text);
  const sameYear = when.getFullYear() === new Date().getFullYear();
  const clock = style === "log" ? "log" : "clock";
  return localFormat(sameYear ? clock : "year").format(when);
}
