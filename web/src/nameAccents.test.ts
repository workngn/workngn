import { expect, test } from "vitest";
import { namesThatFit } from "./design/parts";
import { follow, toStored, typedOutsiders } from "./naming";

const jose = { id: "1", name: "José" };
const split = { id: "2", name: "Jose\u0301" };

test("the picker finds both spellings and ranks word starts first", () => {
  const middle = { id: "3", name: "Ajose" };
  for (const typed of [" JOSE ", "josé", "jose\u0301"]) {
    expect(namesThatFit([middle, split, jose], typed)).toEqual([
      split,
      jose,
      middle,
    ]);
  }
});

test("the picker keeps Japanese voicing marks", () => {
  const voiced = { id: "1", name: "か\u3099" };
  expect(namesThatFit([voiced], "か")).toEqual([]);
  expect(namesThatFit([voiced], "が")).toEqual([voiced]);
});

test("the warning compares whole and first names in either spelling", () => {
  for (const [typed, other] of [
    [split, jose],
    [jose, split],
  ] as const) {
    const box = { text: `@${typed.name}!`, names: [] };
    expect(typedOutsiders(box, [other], [])).toEqual([other]);
    const longer = { ...other, name: `${other.name} Lee` };
    expect(typedOutsiders(box, [longer], [])).toEqual([longer]);
    expect(
      typedOutsiders(box, [longer], [{ name: `${typed.name} Ng` }]),
    ).toEqual([]);
  }
});

test.each(["\u0301", "𐐀", "𞥄"])(
  "adding %s ends a mention and moves the next one",
  (extra) => {
    const before = "@Jose @Jose\u0301";
    const after = `@Jose${extra} @Jose\u0301`;
    const names = follow(
      [
        { ...jose, name: "Jose", start: 0 },
        { ...split, start: 6 },
      ],
      before,
      after,
      5 + extra.length,
    );
    expect(names).toEqual([{ ...split, start: 6 + extra.length }]);
    expect(toStored(after, names)).toBe(`@Jose${extra} <@person:2>`);
  },
);

test("a chosen name keeps its original position after a split accent", () => {
  const text = "Cafe\u0301 @José";
  const box = { text, names: [{ ...jose, start: text.indexOf("@") }] };
  expect(typedOutsiders(box, [split], [])).toEqual([]);
  expect(toStored(box.text, box.names)).toBe("Cafe\u0301 <@person:1>");
});
