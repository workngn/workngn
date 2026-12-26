import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import type { Live } from "./live";
import { MyWorkPage } from "./MyWorkPage";
import type { Tickets } from "./tickets";

vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: false, message: "Connection lost." }],
}));

test("My work reports a failure to load both tickets and waiting runs once", () => {
  const html = renderToStaticMarkup(
    createElement(MyWorkPage, {
      base: "/w/123",
      projects: undefined,
      api: {} as Tickets,
      live: {} as Live,
    }),
  );
  expect(html.match(/Connection lost\./g)).toHaveLength(1);
  expect(html).toContain("tickets and waiting runs");
});
