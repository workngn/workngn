import { describe, expect, test } from "vitest";
import {
  type Chosen,
  choose,
  follow,
  inCode,
  toBox,
  toldBy,
  toStored,
  typedOutsiders,
} from "./naming";

const bo = "0199a7c2-1f3e-7abc-8def-0123456789ab";
const otherBo = "0199a7c2-1f3e-7abc-8def-0123456789ac";
const at = (start: number, id = bo, name = "Bo"): Chosen => ({
  start,
  id,
  name,
});

describe("a chosen name while somebody goes on typing", () => {
  test.each<[string, string, Chosen[], string, number, Chosen[]]>([
    ["text after it", "@Bo ", [at(0)], "@Bo hi", 6, [at(0)]],
    ["text before it", "@Bo ", [at(0)], "Hi @Bo ", 3, [at(3)]],
    ["a sign right after it", "@Bo", [at(0)], "@Bo,", 4, [at(0)]],
    ["a letter inside it", "@Bo ", [at(0)], "@Bio ", 3, []],
    ["a letter right after it", "@Bo", [at(0)], "@Bob", 4, []],
    ["a letter right before it", "@Bo", [at(0)], "x@Bo", 1, []],
    ["an accent after it", "@Bo", [at(0)], "@Bo\u0301", 4, []],
    ["an accent before it", "@Bo", [at(0)], "\u0301@Bo", 1, []],
    ["a Chinese letter after it", "@Bo", [at(0)], "@Bo𠀀", 5, []],
    ["a Chinese letter before it", "@Bo", [at(0)], "𠀀@Bo", 2, []],
    ["a digit after it", "@Bo", [at(0)], "@Bo𝟙", 5, []],
    ["its last letter deleted", "@Bo", [at(0)], "@B", 2, []],
    ["everything replaced", "@Bo hi", [at(0)], "x", 1, []],
    [
      "the first of two with the same name deleted",
      "@Bo @Bo ",
      [at(0), at(4, otherBo)],
      "@Bo ",
      0,
      [at(0, otherBo)],
    ],
    [
      "the second of two with the same name deleted",
      "@Bo @Bo ",
      [at(0), at(4, otherBo)],
      "@Bo ",
      4,
      [at(0)],
    ],
  ])("%s", (_, before, names, after, caret, wanted) => {
    expect(follow(names, before, after, caret)).toEqual(wanted);
  });
});

test("choosing remembers the ID and the place", () => {
  // The box has "Hi @b", and becomes "Hi @Bo " with the cursor at its end.
  expect(choose([], { id: bo, name: "Bo" }, 7)).toEqual([at(3)]);
});

test("only chosen names are sent as a mention", () => {
  const names = [at(0), { start: 11, name: "channel" }];
  expect(toStored("@Bo and Bo @channel @Bo", names)).toBe(
    `<@person:${bo}> and Bo <@channel> @Bo`,
  );
});

test("a message to edit shows names, and keeps its IDs", () => {
  const stored = `Hi <@person:${bo}>, <@channel> \`<@person:${otherBo}>\``;
  const box = toBox(stored, [{ id: bo, name: "Bo" }]);
  // Nobody here has the other ID, so it stays as it was typed.
  expect(box.text).toBe(`Hi @Bo, @channel \`<@person:${otherBo}>\``);
  expect(toStored(box.text, box.names)).toBe(stored);
});

test("who will be told, each one once", () => {
  const names = [at(0), at(4, otherBo), at(8), { start: 12, name: "channel" }];
  expect(toldBy(names)).toEqual({
    agents: [],
    everyone: true,
    people: [
      { id: bo, name: "Bo" },
      { id: otherBo, name: "Bo" },
    ],
  });
});

test.each([
  ["@ty", false],
  ["`npm i @ty", true],
  ["`npm i` @ty", false],
  ["```\nnpm i @ty", true],
  ["```\nnpm i\n```\n@ty", false],
])("%j is in code: %s", (text, wanted) => {
  expect(inCode(text)).toBe(wanted);
});

describe("a name typed by hand of somebody who can't see the place", () => {
  const outside = [
    { id: "1", name: "Bo Larsen" },
    { id: "2", name: "Cy" },
  ];
  const found = (text: string, names: Chosen[] = [], inside = ["Dee Ray"]) =>
    typedOutsiders(
      { text, names },
      outside,
      inside.map((name) => ({ name })),
    ).map(({ name }) => name);

  test.each([
    ["Can @Cy look?", ["Cy"]],
    ["@bo larsen, can you look?", ["Bo Larsen"]],
    ["@Bo and @Cy, and @Bo again", ["Bo Larsen", "Cy"]],
    ["@Cyril isn't here", []],
    ["mail@cy.example.com", []],
    ["`npm i @cy`", []],
    ["Cy can look", []],
    ["@Dee can look", []],
  ])("%s", (text, names) => {
    expect(found(text)).toEqual(names);
  });

  test("a first name that somebody inside has too can mean them", () => {
    expect(found("@Bo", [], ["Bo Smith"])).toEqual([]);
    expect(found("@Bo Larsen", [], ["Bo Smith"])).toEqual(["Bo Larsen"]);
  });

  test("a chosen name is somebody else", () => {
    expect(found("@Cy", [at(0, otherBo, "Cy")])).toEqual([]);
  });
});

test("an agent's name is no person, so nobody is told", () => {
  const names = [at(0), { ...at(4, otherBo, "Claude"), agent: true as const }];
  const stored = `<@person:${bo}> <@agent:${otherBo}> where?`;
  expect(toStored("@Bo @Claude where?", names)).toBe(stored);
  const both = [
    { id: bo, name: "Bo" },
    { id: otherBo, name: "Claude" },
  ];
  expect(toBox(stored, both).names).toEqual(names);
  expect(toldBy(names)).toMatchObject({
    people: [{ id: bo, name: "Bo" }],
    agents: [{ id: otherBo, name: "Claude" }],
  });
});

test("typing the stored channel mention also tells everyone", () => {
  expect(toldBy([], "Hello <@channel>").everyone).toBe(true);
  expect(toldBy([], "Hello @channel").everyone).toBe(false);
});
