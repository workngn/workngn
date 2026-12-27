import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { ChangesView } from "./ChangesView";
import type { ChangeList } from "./changes";
import { createLive } from "./live";

vi.mock("./useNarrow", () => ({ useNarrow: () => false }));
let changes: ChangeList;
vi.mock("./useAnswer", () => ({
  useAnswer: () => [{ ok: true, changes }],
}));

function review(list: ChangeList) {
  changes = list;
  return renderToStaticMarkup(
    createElement(ChangesView, {
      runId: "1",
      agent: "Claude",
      computer: "Laptop",
      branch: "",
      runner: "workngn-runner",
      api: { list: vi.fn(), file: vi.fn(), remove: vi.fn() },
      live: createLive("", "1", "2", vi.fn()),
    }),
  );
}

test("the deletion notice can receive focus without adding a Tab stop", () => {
  const html = review({ state: "deleted", files: [] });
  expect(html).toMatch(
    /<div role="status" tabindex="-1">.*The changed lines were deleted from this server\./,
  );
});

test("the folder list and each file say which changes began during preparation", () => {
  const files = [1, 2, 3, 4, 5].map((number) => ({
    number,
    name: `src/file-${number}.txt`,
    kind: "changed" as const,
    added: 1,
    removed: 0,
    hidden: 0,
    executable: false,
    ...(number < 3 && { prepared: false }),
  }));
  expect(review({ state: "here", files })).not.toContain("Preparation");
  const marked = files.map((file) =>
    file.number === 2 || file.number === 4 ? { ...file, prepared: true } : file,
  );
  for (const state of ["here", "off"] as const) {
    const html = review({ state, files: marked });
    expect(html.match(/The agent may have changed them too\./g)).toHaveLength(
      1,
    );
    const [index, details] = html.split('class="changes-files"');
    for (const part of [index, details]) {
      expect(part?.match(/>Preparation<\/span>/g)).toHaveLength(2);
      for (const number of [2, 4]) {
        expect(part).toContain(
          `file-${number}.txt</span></span><span class="w-label">Preparation</span>`,
        );
      }
    }
  }
});
