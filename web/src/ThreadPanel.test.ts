import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { ThreadPanel } from "./ThreadPanel";

test("only a low window puts the thread title and summary inside the scrolling body", () => {
  function panel(low: boolean) {
    vi.stubGlobal("matchMedia", () => ({ matches: low }));
    const props = {
      title: "Thread",
      opened: "1",
      onClose: () => {},
      top: "Summary",
      children: () => null,
    };
    return renderToStaticMarkup(
      createElement(MemoryRouter, null, createElement(ThreadPanel, props)),
    );
  }
  try {
    expect(panel(false)).toMatch(/w-panel-head.*Summary.*w-panel-body/);
    expect(panel(true)).toMatch(/w-panel-body.*w-panel-head.*Summary/);
  } finally {
    vi.unstubAllGlobals();
  }
});
