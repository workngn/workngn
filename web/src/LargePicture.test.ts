import { type ContextType, createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { LargePicture, OpenPicture } from "./LargePicture";

test("opening a picture adds one Back step and keeps the thread's history state", () => {
  const state = { key: "thread", usr: { fromChannel: true }, idx: 2 };
  const history = { state, pushState: vi.fn() };
  vi.stubGlobal("window", { history });
  vi.stubGlobal("document", { activeElement: null });
  try {
    let open: ContextType<typeof OpenPicture>;
    const capture = (show: ContextType<typeof OpenPicture>) => {
      open = show;
      return null;
    };
    const consumer = { children: capture };
    const children = createElement(OpenPicture.Consumer, consumer);
    const props = { groups: [], children };
    renderToStaticMarkup(createElement(LargePicture, props));
    open?.("sketch");
    expect(history.pushState).toHaveBeenCalledTimes(1);
    expect(history.pushState.mock.calls[0]?.[0]).toMatchObject(state);
  } finally {
    vi.unstubAllGlobals();
  }
});
