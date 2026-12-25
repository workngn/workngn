import { createElement, type KeyboardEvent } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { inColumns } from "./board";
import type { Ticket } from "./tickets";
import { useKeyboardMoves } from "./useKeyboardMoves";

function Board({
  focus,
}: Pick<Parameters<typeof useKeyboardMoves>[0], "focus">) {
  const columns = inColumns(
    [
      { id: "a", status: "todo", place: "a" },
      { id: "b", status: "done", place: "a" },
    ] as Ticket[],
    [],
  );
  const { onKeyDown } = useKeyboardMoves({
    columns,
    visible: (all) => all,
    say: vi.fn(),
    nameOf: vi.fn(),
    whereIs: vi.fn(),
    drop: vi.fn(),
    focus,
    open: vi.fn(),
    readOnly: false,
  });
  const arrow = (key: string) =>
    ({ key, preventDefault: vi.fn() }) as unknown as KeyboardEvent<HTMLElement>;
  onKeyDown(arrow("ArrowRight"), "a");
  onKeyDown(arrow("ArrowLeft"), "b");
  return null;
}

test("arrow keys tell the board which column to show with the next card", () => {
  const focus = vi.fn();
  renderToStaticMarkup(createElement(Board, { focus }));
  expect(focus.mock.calls).toEqual([
    ["b", "done"],
    ["a", "todo"],
  ]);
});
