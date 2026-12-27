import { createElement, useContext, useEffect, useState } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, test, vi } from "vitest";
import { LargePicture, OpenPicture } from "./LargePicture";

vi.mock("react", async (load) => {
  const react = await load<typeof import("react")>();
  return { ...react, useState: vi.fn(react.useState), useEffect: vi.fn() };
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
  vi.mocked(useEffect).mockReset();
});

const pictures = Array.from({ length: 8 }, (_, i) => ({
  id: String(i + 1),
  name: `${i + 1}.png`,
  type: "image/png",
  size: 100,
  width: 10,
  height: 10,
}));

function viewer() {
  const history = { state: { largePicture: true }, back: vi.fn() };
  const events = Object.assign(new EventTarget(), { history });
  vi.stubGlobal("window", events);
  vi.mocked(useEffect).mockImplementation((effect) => {
    effect();
  });
  return events;
}

test("losing the open reply releases the picture's Back step and explains why", () => {
  const events = viewer();
  const change = vi.fn();
  vi.mocked(useState).mockReturnValueOnce(["3", change]);
  const props = { groups: [pictures.slice(3)], children: null };
  const html = renderToStaticMarkup(createElement(LargePicture, props));
  expect(events.history.back).toHaveBeenCalledTimes(1);
  expect(html).toContain("The picture you opened is no longer here.");
  events.dispatchEvent(new Event("popstate"));
  vi.mocked(useState).mockReturnValueOnce([change.mock.calls[0]?.[0], change]);
  expect(renderToStaticMarkup(createElement(LargePicture, props))).toContain(
    "The picture you opened is no longer here.",
  );
  expect(events.history.back).toHaveBeenCalledTimes(1);
});

function Tap() {
  useContext(OpenPicture)?.("3");
  return null;
}

test("Back returns to the opening link even when a tap left the writer focused", () => {
  vi.useFakeTimers();
  const events = viewer();
  class Control {
    isConnected = true;
    focus = vi.fn();
    constructor(readonly href: string | null) {}
    getAttribute() {
      return this.href;
    }
  }
  const link = new Control("/3");
  const writer = new Control(null);
  vi.stubGlobal("HTMLElement", Control);
  vi.stubGlobal("document", {
    activeElement: writer,
    querySelectorAll: () => [link],
  });
  vi.mocked(useState).mockReturnValueOnce(["6", vi.fn()]);
  const children = createElement(Tap);
  const html = renderToStaticMarkup(
    createElement(LargePicture, { groups: [pictures], children }),
  );
  expect(html).toContain("6 of 8");
  events.dispatchEvent(new Event("popstate"));
  vi.runAllTimers();
  expect(link.focus).toHaveBeenCalledWith({ preventScroll: true });
  expect(writer.focus).not.toHaveBeenCalled();
});
