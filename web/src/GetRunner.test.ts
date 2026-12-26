import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { GetRunner } from "./GetRunner";
import { useHealth } from "./useHealth";

vi.mock("./useHealth", () => ({ useHealth: vi.fn() }));

function instructions(version: string) {
  vi.mocked(useHealth).mockReturnValue({ kind: "ok", version });
  return renderToStaticMarkup(createElement(GetRunner));
}

test.each([
  ["0.1.0", "v0.1.0"],
  ["0.1.0-beta.3", "beta-0.1.0-3"],
])(
  "the runner files and release link match server version %s",
  (version, tag) => {
    const html = instructions(version);
    expect(html).toContain(
      `href="https://github.com/workngn/workngn/releases/tag/${tag}"`,
    );
    expect(html).toContain(`workngn-runner-${version}-linux-amd64.tar.gz`);
    expect(html).not.toContain("Ask the person who runs your server");
  },
);

test("a server without a version keeps the build instructions", () => {
  const html = instructions("");
  expect(html).toContain("go build -o bin/workbench-runner ./cmd/runner");
  expect(html).not.toContain("/releases/tag/");
});
