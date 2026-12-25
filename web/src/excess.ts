// Match cleanText in internal/messages, including Go's Unicode whitespace.
export function checkMessage(stored: string) {
  const text = stored
    .replaceAll("\r\n", "\n")
    .replace(/^\n+/, "")
    .replace(/\p{White_Space}+$/u, "");
  return { text, tooLong: excess(text, "A message", 10_000, []) };
}

export function excess(
  text: string,
  what: string,
  limit: number,
  locale: string | string[] = "en",
) {
  const length = [...text].length; // an emoji counts as one, as on the server
  if (length <= limit) return undefined;
  return `That's ${length.toLocaleString(locale)} characters. ${what} can have ${limit.toLocaleString(locale)}.`;
}
