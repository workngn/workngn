import { expect, test } from "vitest";
import { readTheme, saveTheme } from "./theme";

/** A small stand-in for the browser's own storage. */
function storage(values: Record<string, string> = {}) {
  return {
    getItem: (key: string) => values[key] ?? null,
    setItem: (key: string, value: string) => {
      values[key] = value;
    },
  };
}

test("it follows the system until someone chooses", () => {
  expect(readTheme(storage())).toBe("system");
  expect(readTheme(storage({ theme: "purple" }))).toBe("system");
});

test("a choice is remembered", () => {
  const store = storage();
  saveTheme("dark", store);
  expect(readTheme(store)).toBe("dark");
});

test("blocked storage doesn't break the page", () => {
  const blocked = {
    getItem: () => {
      throw new Error("blocked");
    },
    setItem: () => {
      throw new Error("blocked");
    },
  };
  expect(readTheme(blocked)).toBe("system");
  expect(() => saveTheme("dark", blocked)).not.toThrow();
});
