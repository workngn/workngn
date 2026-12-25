import { expect, test } from "vitest";
import { labelEdit } from "./labelEdits";
import type { TicketLabel } from "./labels";

const bug: TicketLabel = { id: "one", name: "Bug", color: "blue" };

test("saving a color leaves a new name alone", () => {
  const edit = labelEdit(bug, { ...bug, name: "Defect" }, { color: "purple" });
  expect(edit.name).toBe("Defect");
  expect(edit.changes).toEqual({ color: "purple" });
});

test("saving a name leaves a new color alone", () => {
  const edit = labelEdit(bug, { ...bug, color: "purple" }, { name: "Fix" });
  expect(edit.color).toBe("purple");
  expect(edit.changes).toEqual({ name: "Fix" });
});

test("a deleted label keeps the draft and explains why it cannot save", () => {
  const edit = labelEdit(bug, undefined, { name: "Fix" });
  expect(edit.name).toBe("Fix");
  expect(edit.problem).toMatch(/deleted.*copy/i);
  expect(edit.changes).toBeUndefined();
});

test("long names stay whole and an emoji counts once", () => {
  const name = `${"a".repeat(29)}🐛`;
  for (const label of [undefined, bug]) {
    const edit = labelEdit(label, label, { name: `${name}x` });
    expect(edit.name).toBe(`${name}x`);
    expect(edit.problem).toContain("30");
    expect(edit.changes).toBeUndefined();
    expect(labelEdit(label, label, { name }).changes?.name).toBe(name);
  }
});
