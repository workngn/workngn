import { expect, test } from "vitest";
import { renderMarkdown } from "../src/markdown.ts";

const options = {
  file: "a.md",
  headings: 3 as const,
  address: "",
  picture: (name: string, alt: string) => `[${name}: ${alt}]`,
};
const render = (text: string, more = {}) =>
  renderMarkdown(text, { ...options, ...more }).text.trim();

test("text, lists and links become HTML", () => {
  expect(render("Say **hi**.")).toBe("<p>Say <strong>hi</strong>.</p>");
  expect(render("- one\n- two")).toContain("<li>one</li>");
  expect(render("[Changelog](/changelog/)")).toContain(
    '<a href="/changelog/">Changelog</a>',
  );
});

test("headings go below the title of the page", () => {
  expect(render("## Improved")).toBe("<h3>Improved</h3>");
  expect(render("### Small")).toBe("<h4>Small</h4>");
  expect(() => render("# Title")).toThrow('a.md: use "##" for headings');
});

test("a picture stands alone, without a paragraph around it", () => {
  expect(render("![Two people](members)")).toBe("[members: Two people]");
});

test("a picture needs a description", () => {
  expect(() => render("![](members)")).toThrow(
    'a.md: the picture "members" needs a description',
  );
});

test("HTML is refused, because a mistake in it could break the page", () => {
  expect(() => render("<script>x</script>")).toThrow("a.md: HTML isn't");
  expect(() => render("Hello <b>you</b>")).toThrow("a.md: HTML isn't");
});

test("only safe addresses can be linked", () => {
  expect(() => render("[x](javascript:alert)")).toThrow("a.md: the link");
});

test("special characters are shown as they are", () => {
  expect(render("Fish & `<chips>`")).toBe(
    "<p>Fish &amp; <code>&lt;chips&gt;</code></p>",
  );
});

test("in the feed, links to our own pages are complete", () => {
  expect(render("[a](/a/)", { address: "https://example.com" })).toContain(
    'href="https://example.com/a/"',
  );
});

test("a message about a mistake doesn't send people to the makers of marked", () => {
  expect(() => render("# Title")).not.toThrow("report this");
});
