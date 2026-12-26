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
