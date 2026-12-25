import { expect, test } from "vitest";
import { callsName, endOf } from "./callWords";
import { fieldsOf } from "./questions";
import type { ToolCall } from "./tickets";

const call = (change: Partial<ToolCall>): ToolCall => ({
  number: 1,
  tool: "Sentry",
  action: "close",
  fields: "{}",
  askedAt: "2026-12-25T10:00:00Z",
  state: "done",
  ...change,
});

test("the list says how each call ended, and who decided", () => {
  expect(endOf(call({}))).toBe("done");
  expect(endOf(call({ decidedBy: "Bo" }))).toBe("done, allowed by Bo");
  expect(
    endOf(call({ state: "refused", reason: "person", decidedBy: "Bo" })),
  ).toBe("refused by Bo");
  expect(
    endOf(call({ state: "refused", reason: "changed", decidedBy: "Bo" })),
  ).toBe("the tool changed the action after the question, allowed by Bo");
  expect(endOf(call({ state: "unknown" }))).toBe(
    "we don't know if this happened",
  );
  expect(callsName("Claude", [call({}), call({ state: "refused" })])).toBe(
    "Claude used connected tools, 2 calls, 1 refused",
  );
});

test("people see each field exactly as it is sent, or the whole JSON", () => {
  expect(fieldsOf('{"id":"E-1","deep":{"n":[1]},"none":null}')).toEqual([
    { name: "id", value: "E-1" },
    { name: "deep", value: '{"n":[1]}' },
    { name: "none", value: "null" },
  ]);
  expect(fieldsOf('{"id":12345678901234567890}')).toEqual([]); // the page would round it
  expect(fieldsOf('{"a":1,"a":2}')).toEqual([]);
  expect(fieldsOf("[")).toEqual([]);
});
