import { expect, test } from "vitest";
import { pretendDesktop } from "./pretendDesktop";

test("Backups says what stays on the Mac before the owner saves", () => {
  const note = pretendDesktop()
    .parts.filter((part) => part.page === "backups")
    .map((part) => part.textContent)
    .join(" ");
  expect(note).toMatch(/email address and password.*Save a backup/);
  expect(note).toMatch(/drafts.*Save a backup/);
  expect(note).toMatch(/AI services and connected tools/);
  expect(note).toMatch(/Connect your computer again/);
  expect(note).toMatch(/Waiting and paused runs/);
});
