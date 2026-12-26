import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test, vi } from "vitest";
import { NamePage } from "./NamePage";

test("Your name shows one field with the current name and explains what stays", () => {
  const html = renderToStaticMarkup(
    createElement(NamePage, {
      name: "Bo",
      send: vi.fn(),
      onSaved: vi.fn(),
    }),
  );
  expect(html).toContain("<h1>Your name</h1>");
  expect(html.match(/<input /g)).toHaveLength(1);
  expect(html).toContain('value="Bo"');
  expect(html).toContain("Save name");
  expect(html).toMatch(/notices.*inbox.*earlier runs.*old name/i);
});
