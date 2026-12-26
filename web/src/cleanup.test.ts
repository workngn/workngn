import { expect, test } from "vitest";
import { sectionPlace } from "./useListPlace";

test("five channels leave the keyboard at the same place, then one comes back", () => {
  const active = Array.from({ length: 40 }, (_, i) => ({ id: String(i) }));
  const archived: { id: string }[] = [];
  for (let i = 15; i < 20; i++) {
    const place = { row: String(i), archived: false, sectionIndex: 15 };
    expect(sectionPlace(place, active, archived)?.row).toBe(String(i));
    archived.push(...active.splice(15, 1));
    expect(sectionPlace(place, active, archived)?.row).toBe(String(i + 1));
  }
  active.push(...archived.splice(1, 1));
  const place = { row: "16", archived: true, sectionIndex: 1 };
  expect(sectionPlace(place, active, archived)?.row).toBe("17");
});

test("archiving the last active agent keeps focus above the expanded archive", () => {
  const active = Array.from({ length: 6 }, (_, i) => ({ id: String(i) }));
  const archived = [{ id: "6" }, { id: "7" }];
  const place = { row: "6", archived: false, sectionIndex: 6 };
  expect(sectionPlace(place, active, archived)?.row).toBe("5");
});
