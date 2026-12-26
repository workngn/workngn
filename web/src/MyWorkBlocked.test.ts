import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import type { Live } from "./live";
import { MyWorkPage } from "./MyWorkPage";
import type { Tickets } from "./tickets";

vi.mock("./useAnswer", () => ({
  useAnswer: () => [
    {
      ok: true,
      runs: [],
      tickets: [
        {
          id: "t",
          projectId: "p",
          title: "Print receipt",
          status: "todo",
          priority: "none",
          blocked: true,
        },
      ],
    },
  ],
}));

test("My work marks an assigned ticket as blocked without opening it", () => {
  const html = renderToStaticMarkup(
    createElement(
      MemoryRouter,
      null,
      createElement(MyWorkPage, {
        base: "/w/123",
        projects: undefined,
        api: {} as Tickets,
        live: {} as Live,
      }),
    ),
  );
  expect(html).toContain("Print receipt");
  expect(html).toContain("Blocked");
});
