import { expect, test } from "vitest";
import { checkMessage } from "./excess";

test("Only the characters the server keeps count toward the message limit", () => {
  const full = `${"a".repeat(9_997)}\nb😀`;
  const typed = `\n\r\n${full.replaceAll("\n", "\r\n")} \t\u0085`;
  expect(checkMessage(typed).text).toBe(full);
  expect(checkMessage(typed).tooLong).toBeUndefined();
  // The server keeps indentation and a final byte order mark.
  for (const text of [`\n ${full}\n`, `${full}\uFEFF`]) {
    expect(checkMessage(text).tooLong).toBe(
      `That's ${(10_001).toLocaleString()} characters. A message can have ${(10_000).toLocaleString()}.`,
    );
  }
});
