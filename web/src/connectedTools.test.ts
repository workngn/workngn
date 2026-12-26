import { expect, test } from "vitest";
import { arrivalFrom, problemOf } from "./connectedTools";

test("only the server's own words behind the # count", () => {
  expect(arrivalFrom("#sign-in=done.a-1")).toEqual({
    how: "done",
    toolId: "a-1",
  });
  for (const other of [
    "",
    "#sign-in=done",
    "#sign-in=else.a-1",
    "#sign-in=done.<b>",
    "#x",
  ])
    expect(arrivalFrom(other)).toBeUndefined();
  expect(problemOf({ how: "done", toolId: "a" }, "Sentry")).toBe("");
  expect(problemOf({ how: "refused", toolId: "a" }, "Sentry")).toContain(
    "Sentry",
  );
});
