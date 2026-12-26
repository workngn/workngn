import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { TagChoice, type TagOne, tagOrder, tagSearch } from "./tags";

const tags: TagOne[] = ["Zebra", "Café", "Application", "Apple"].map(
  (name) => ({ id: name, name, color: "blue" }),
);

test("finds part of a label without case or accents", () => {
  expect(tagSearch(tags, " AFÉ ").matches).toEqual([tags[1]]);
  expect(tagSearch(tags, "afe").matches).toEqual([tags[1]]);
});

test("opens with chosen labels first and keeps positions across live changes", () => {
  const order = tagOrder(tags, ["Zebra", "Café"]);
  expect(order).toEqual(["Café", "Zebra", "Apple", "Application"]);
  const added: TagOne = { id: "a", name: "A", color: "blue" };
  expect(tagOrder([added, ...tags.slice(1)], ["Apple"], order)).toEqual([
    "Café",
    "Apple",
    "Application",
    "a",
  ]);
});

test("offers the typed spelling for partial and missing names but not an exact match", () => {
  expect(tagSearch(tags, "  App ").offer).toBe("App");
  expect(tagSearch(tags, "New").offer).toBe("New");
  expect(tagSearch(tags, "CAFÉ").offer).toBe("");
  expect(tagSearch(tags, "  ").offer).toBe("");
});

test("the tenth label adds search and puts the ticked label first", () => {
  const draw = (count: number) =>
    renderToStaticMarkup(
      createElement(TagChoice, {
        name: "Labels",
        all: Array.from({ length: count }, (_, i) => ({
          id: String(i),
          name: `Group ${i}`,
          color: "blue" as const,
        })),
        chosen: ["7"],
        startOpen: true,
        onChange: () => {},
      }),
    );
  const short = draw(9);
  expect(short).not.toContain("Find a label");
  expect(short.indexOf("Group 0")).toBeLessThan(short.indexOf("Group 7"));
  const long = draw(10);
  expect(long).toContain("Find a label");
  expect(long.indexOf("Group 7")).toBeLessThan(long.indexOf("Group 0"));
  expect(long).toContain('checked=""');
});
