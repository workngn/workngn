import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { ChangesView } from "./ChangesView";
import { createLive } from "./live";

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));
vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: true, changes: { state: "deleted", files: [] } }],
}));

test("the deletion notice can receive focus without adding a Tab stop", () => {
  const html = renderToStaticMarkup(
    createElement(ChangesView, {
      runId: "1",
      agent: "Claude",
      computer: "Laptop",
      branch: "",
      runner: "workbench-runner",
      api: { list: vi.fn(), file: vi.fn(), remove: vi.fn() },
      live: createLive("", "1", "2", vi.fn()),
    }),
  );
  expect(html).toMatch(
    /<div role="status" tabindex="-1">.*The changed lines were deleted from this server\./,
  );
});
