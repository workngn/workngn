import { expect, test } from "vitest";
import { findBrokenLinks } from "../src/links.ts";

const address = "https://example.com";
const check = (home: string, more: Record<string, string> = {}) =>
  findBrokenLinks(
    new Map(
      Object.entries({
        "index.html": home,
        "changelog/index.html": '<h2 id="day">x</h2>',
        "icon.svg": "",
        ...more,
      }),
    ),
    address,
  );

test("links that work are fine", () => {
  expect(
    check(
      `<a href="/changelog/">a</a><a href="/changelog/#day">b</a>
       <img src="/icon.svg"><a href="https://example.org/">c</a>
       <meta content="${address}/icon.svg">`,
    ),
  ).toEqual([]);
});

test.each([
  ['<a href="/nowhere/">', "/index.html: /nowhere/ doesn't exist"],
  ['<a href="/changelog/#no">', "/index.html: /changelog/#no has no such part"],
  ['<a href="#no">', "/index.html: #no has no such part"],
  ['<a href="/changelog">', "/index.html: /changelog needs a / at the end"],
  ['<a href="changelog/">', "/index.html: changelog/ must start with /"],
  ['<a href="http://example.org/">', "http://example.org/ must use https"],
  ['<img src="/no.png">', "/index.html: /no.png doesn't exist"],
  ['<source srcset="/no.png">', "/index.html: /no.png doesn't exist"],
  [
    `<meta content="${address}/no.png">`,
    `/index.html: ${address}/no.png doesn't exist`,
  ],
  [
    '<img src="https://example.org/a.png">',
    "https://example.org/a.png is loaded from another site",
  ],
  ["<script>x</script>", "/index.html: the site works without scripts"],
])("%s is reported", (home, problem) => {
  expect(check(home).join("\n")).toContain(problem);
});

test("the feed, the sitemap and the styles are checked too", () => {
  expect(
    check("", {
      "feed.xml": `<link>${address}/gone/</link>`,
      "style.css": 'a { src: url("/no.woff2") }',
    }),
  ).toEqual([
    `/feed.xml: ${address}/gone/ doesn't exist`,
    "/style.css: /no.woff2 doesn't exist",
  ]);
});
