import { excess } from "./excess";

export function nameProblem(name: string) {
  return excess(name.trim(), "A name", 80);
}

export function channelNameProblem(name: string) {
  return nameProblem(name.trimStart().replace(/^#/, ""));
}

export function skillNameProblem(name: string) {
  return excess(name, "A name", 64);
}
