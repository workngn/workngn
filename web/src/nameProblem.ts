function excess(name: string, limit: number) {
  const length = [...name].length; // An emoji counts as one, as on the server.
  if (length > limit)
    return `That's ${length.toLocaleString("en")} characters. A name can have ${limit}.`;
}

export function nameProblem(name: string) {
  return excess(name.trim(), 80);
}

export function channelNameProblem(name: string) {
  return nameProblem(name.trimStart().replace(/^#/, ""));
}

export function skillNameProblem(name: string) {
  return excess(name, 64);
}
