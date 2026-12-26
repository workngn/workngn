import { expect, test } from "vitest";

// Like the design tests, keep the builder's Node types out of the page.
const builder = "vite";
type Asset = { fileName: string; source?: string };

test("startup help waits eight seconds inside React's root", async () => {
  const { build } = (await import(builder)) as {
    build(options: object): Promise<{ output: Asset[] }>;
  };
  const { output } = await build({
    mode: "production",
    logLevel: "silent",
    build: { write: false },
  });
  const html =
    output.find((file) => file.fileName === "index.html")?.source ?? "";
  const root = html.match(/<div id="root">([\s\S]*?)<\/div>/)?.[1] ?? "";
  expect(root).toContain('<main id="before-start"');
  expect(root).toContain("</main>");
  expect(html.replace(root, "")).not.toContain('id="before-start"');
  expect(root).toMatch(/<noscript>[\s\S]*JavaScript is off[\s\S]*Turn it on/);
  expect(root).toMatch(/downloading[\s\S]*too old/);
  expect(root).toContain("Check your connection and reload");
  expect(root).toContain("update your browser");
  expect(html).not.toMatch(/<style\b| style=|<script(?![^>]* src=)/);

  const css = output
    .filter(
      (file) => file.fileName.endsWith(".css") && html.includes(file.fileName),
    )
    .map((file) => file.source)
    .join("");
  const rule = css.match(/#before-start\s*\{([^}]*)\}/)?.[1] ?? "";
  expect(rule).toMatch(/animation:[^;}]*\b0s\s+8s\b/);
  expect(rule).toContain("backwards");
  expect(rule).toContain("show-start-help");
  expect(css).toMatch(
    /@keyframes show-start-help\s*\{\s*(from|0%)\s*\{\s*visibility:\s*hidden/,
  );
}, 30_000);
