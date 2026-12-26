import { type ComponentProps, createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test } from "vitest";
import { Frame } from "./Frame";
import { createSession } from "./session";

test("a new workspace frame honors a phone menu opened during loading", () => {
  const props: ComponentProps<typeof Frame> = {
    account: { id: "bo", name: "Bo", email: "" },
    session: createSession("https://example.com"),
    workspaces: [{ id: "a", name: "Acme", role: "member", files: true }],
    phoneMenu: {
      menuOpen: true,
      setMenuOpen: () => {},
      lastVisit: { current: "default" },
      closeMenu: () => {},
      menuButton: { current: null },
      hadFocus: { current: false },
    },
    onSignedOut: () => {},
    onSignOutRefused: () => {},
    late: false,
    children: null,
  };
  const frame = createElement(Frame, props);
  const html = renderToStaticMarkup(
    createElement(MemoryRouter, { initialEntries: ["/w/a"] }, frame),
  );
  expect(html).toContain("w-phone-menu-open");
  expect(html).toContain('<main id="page" inert');
});

test("when live updates stay away, the page says what to check", () => {
  const props: ComponentProps<typeof Frame> = {
    account: { id: "bo", name: "Bo", email: "" },
    session: createSession("https://example.com"),
    workspaces: [],
    phoneMenu: {
      menuOpen: false,
      setMenuOpen: () => {},
      closeMenu: () => {},
      menuButton: { current: null },
      hadFocus: { current: false },
      lastVisit: { current: "default" },
    },
    onSignedOut: () => {},
    onSignOutRefused: () => {},
    late: true,
    children: null,
  };
  const frame = createElement(Frame, props);
  const html = renderToStaticMarkup(createElement(MemoryRouter, null, frame));
  expect(html).toContain("New messages may be late. Connecting again…");
  expect(html).toContain("let WebSocket connections through");
});
