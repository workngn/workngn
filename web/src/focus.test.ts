import { expect, test, vi } from "vitest";
import { followFocus, neighborOf, onFocusLost } from "./focus";

test("only replace focus when the focused button disappears", async () => {
  const body = {};
  const ownerDocument = { body, activeElement: body };
  const button = { ownerDocument, isConnected: true };
  const move = vi.fn();
  const detach = onFocusLost(button as HTMLButtonElement, move);

  ownerDocument.activeElement = button;
  detach?.();
  await Promise.resolve();
  expect(move).not.toHaveBeenCalled();

  detach?.();
  button.isConnected = false;
  ownerDocument.activeElement = {};
  await Promise.resolve();
  expect(move).not.toHaveBeenCalled();

  ownerDocument.activeElement = button;
  detach?.();
  ownerDocument.activeElement = body;
  await Promise.resolve();
  expect(move).toHaveBeenCalledOnce();
});

test("when a row goes away the keyboard continues below, then above", () => {
  const rows = ["first", "middle", "last"];
  expect(neighborOf(rows, "middle")).toBe("last");
  expect(neighborOf(rows, "last")).toBe("middle");
  expect(neighborOf(["only"], "only")).toBeUndefined();
  expect(neighborOf(rows, "elsewhere")).toBeUndefined();
});

test("only a focused control passes focus to its replacement", () => {
  const body = {};
  const page = { body, activeElement: body };
  const control = () =>
    ({ ownerDocument: page, focus: vi.fn() }) as unknown as HTMLElement;
  const first = control();
  const next = control();
  const follow = followFocus();
  const remove = follow(first);
  expect(first.focus).not.toHaveBeenCalled();
  page.activeElement = first;
  remove?.();
  page.activeElement = body;
  const removeNext = follow(next);
  expect(next.focus).toHaveBeenCalledOnce();

  page.activeElement = next;
  removeNext?.();
  page.activeElement = control(); // the answer took a while
  const leave = follow(first);
  expect(first.focus).not.toHaveBeenCalled();
  leave?.();
  page.activeElement = body;
  follow(next);
  expect(next.focus).toHaveBeenCalledOnce();
});
