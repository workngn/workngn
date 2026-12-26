export function projectPrefix(name: string, projects: { prefix: string }[]) {
  const words = name
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .split(/\s+/)
    .map((word) => word.replace(/[^a-zA-Z]/g, ""))
    .filter(Boolean);
  const letters =
    words.length > 1
      ? words
          .map((word) => word[0])
          .join("")
          .slice(0, 6)
      : (words[0] ?? "").slice(0, 3);
  const prefix = letters.toUpperCase();
  return prefix.length < 2 || projects.some((one) => one.prefix === prefix)
    ? ""
    : prefix;
}
