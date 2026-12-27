import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { ShortcutWindow } from "./ShortcutWindow";

vi.mock("./useOpenOverPage", () => ({ useOpenOverPage: () => [true] }));
vi.mock("react-dom", async (load) => ({
  ...(await load<typeof import("react-dom")>()),
  createPortal: (children: unknown) => children,
}));

afterEach(() => {
  vi.unstubAllGlobals();
});

const mac = "Mozilla/5.0 (Macintosh; Intel Mac OS X) AppleWebKit/605.1.15";
function shortcuts(userAgent: string, app = false) {
  vi.stubGlobal("navigator", { userAgent });
  vi.stubGlobal("window", app ? { __TAURI_INTERNALS__: {} } : {});
  vi.stubGlobal("document", { body: {} });
  return renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(ShortcutWindow, { menuOpen: false }),
    ),
  );
}

test("the Mac app and Safari explain how to reach links and buttons", () => {
  const tip = "Press Option+Tab to reach links and buttons.";
  expect(shortcuts(mac, true)).toContain(tip);
  expect(shortcuts(mac + " Version/18.0 Safari/605.1.15")).toContain(tip);
});

test("other browsers and the Windows app leave out the Mac tip", () => {
  for (const agent of [
    " Chrome/130 Safari/537.36",
    " Firefox/130",
    " Chrome/130 Safari/537.36 Edg/130",
  ]) {
    expect(shortcuts(mac + agent)).not.toContain("Option+Tab");
  }
  expect(shortcuts("Windows NT", true)).not.toContain("Option+Tab");
});
