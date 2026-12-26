import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { useRowFocus } from "./useRowFocus";

type Refs = ReturnType<typeof useRowFocus>;
function List({
  lost,
  read,
}: {
  lost: (id: string, next?: string) => void;
  read: (refs: Refs) => void;
}) {
  read(useRowFocus(["a", "b", "c"], (row) => row.focus(), lost));
  return null;
}

function rows() {
  const lost = vi.fn();
  let refs!: Refs;
  renderToStaticMarkup(
    createElement(List, {
      lost,
      read: (value) => {
        refs = value;
      },
    }),
  );
  const body = {};
  const page = { body, activeElement: body };
  function add(id: string) {
    const row = {
      ownerDocument: page,
      isConnected: true,
      focus: vi.fn(),
      contains: () => false,
    };
    const detach = refs.rowRef(id)(row as unknown as HTMLElement);
    return {
      focus: row.focus,
      remove() {
        page.activeElement = row;
        detach?.();
        row.isConnected = false;
        page.activeElement = body;
      },
    };
  }
  return { add, lost, page };
}

test("a filtered row passes focus and reports which ticket left", async () => {
  const { add, lost } = rows();
  const before = add("a");
  const current = add("b");
  const next = add("c");
  current.remove();
  await Promise.resolve();
  expect(next.focus).toHaveBeenCalledOnce();
  expect(before.focus).not.toHaveBeenCalled();
  expect(lost).toHaveBeenCalledWith("b", "c");
});

test("a refused move follows the redrawn card and reports its return", async () => {
  const { add, lost, page } = rows();
  add("b").remove();
  const back = add("b");
  await Promise.resolve();
  expect(back.focus).toHaveBeenCalledOnce();
  expect(lost).toHaveBeenCalledWith("b", "b");
  back.remove();
  const again = add("b");
  page.activeElement = {};
  await Promise.resolve();
  expect(again.focus).not.toHaveBeenCalled();
  expect(lost).toHaveBeenCalledOnce();
});
