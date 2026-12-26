import type { KeyboardEvent } from "react";
import { afterEach, expect, test, vi } from "vitest";
import { sendOnEnter } from "./MessageRow";

afterEach(() => vi.unstubAllGlobals());

function pressEnter(shiftKey = false) {
  const preventDefault = vi.fn();
  const requestSubmit = vi.fn();
  sendOnEnter({
    key: "Enter",
    shiftKey,
    nativeEvent: {},
    preventDefault,
    currentTarget: { form: { requestSubmit } },
  } as unknown as KeyboardEvent<HTMLTextAreaElement>);
  return { preventDefault, requestSubmit };
}

test("Return leaves the line break to the browser on a touch-only screen", () => {
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: query === "(pointer: coarse) and (any-hover: none)",
  }));
  const enter = pressEnter();
  expect(enter.requestSubmit).not.toHaveBeenCalled();
  expect(enter.preventDefault).not.toHaveBeenCalled();
});

test("with a mouse Enter sends and Shift+Enter adds a line", () => {
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
  const enter = pressEnter();
  expect(enter.requestSubmit).toHaveBeenCalledOnce();
  expect(enter.preventDefault).toHaveBeenCalledOnce();
  const shiftEnter = pressEnter(true);
  expect(shiftEnter.requestSubmit).not.toHaveBeenCalled();
  expect(shiftEnter.preventDefault).not.toHaveBeenCalled();
});
