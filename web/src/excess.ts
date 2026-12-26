// Match cleanText in internal/messages, including Go's Unicode whitespace.
export function checkMessage(stored: string) {
  const text = stored
    .replaceAll("\r\n", "\n")
    .replace(/^\n+/, "")
    .replace(/\p{White_Space}+$/u, "");
  return { text, tooLong: excess(text, "A message", 10_000, []) };
}

// Go's TrimSpace also counts U+0085 and leaves U+FEFF alone.
// Scan from the ends so long runs of spaces inside a draft stay cheap.
export function trimSpace(text: string, keepStart = false) {
  let start = 0;
  let end = text.length;
  const space = /\p{White_Space}/u;
  if (!keepStart) while (start < end && space.test(text.charAt(start))) start++;
  while (end > start && space.test(text.charAt(end - 1))) end--;
  return text.slice(start, end);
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

// HTML maxlength counts a character like 🙂 twice. The server counts it once.
export function firstCharacters(text: string, limit: number) {
  if (text.length <= limit) return text;
  // Even a long paste needs at most two UTF-16 units per character we keep.
  return [...text.slice(0, limit * 2)].slice(0, limit).join("");
}

export function limitInput(
  input: Pick<HTMLInputElement, "value" | "selectionEnd" | "setRangeText">,
  limit: number,
) {
  if (input.value.length <= limit) return input.value;
  // Keep the text after the cursor when someone pastes in the middle.
  const end = input.selectionEnd ?? input.value.length;
  const rest = input.value.slice(end);
  const room = Math.max(0, limit - [...rest].length);
  const start = firstCharacters(input.value.slice(0, end), room);
  if (start.length < end) input.setRangeText("", start.length, end, "end");
  return input.value;
}
