import { expect, test } from "vitest";
import { type Content, makeSite, readContent } from "../src/makeSite.ts";
import { searchFeatures } from "../src/pages/features.ts";
import { site } from "../src/site.ts";

const now = readContent();
const page = (files: Map<string, string | Uint8Array>, name: string) =>
  String(files.get(name));

const release = (more = "") =>
  `---\ndate: 2027-06-01\nsummary: S & T\nchange: A & <b> | One.\n${more}---\nNotes`;
const content: Content = {
  ...now,
  releases: { "0.9.0.md": release(), "0.10.0.md": release() },
};

test("the real site has all its pages", () => {
  const files = makeSite(now);
  for (const name of [
    "index.html",
    "changelog/index.html",
    "changelog/feed.xml",
    "404.html",
    "sitemap.xml",
    "robots.txt",
  ])
    expect(files.has(name), name).toBe(true);
});

test("both pages list search and the quick switcher as working today", () => {
  const files = makeSite(now);
  for (const name of ["index.html", "features/index.html"]) {
    const today = page(files, name)
      .split('class="w-card now">')[1]
      ?.split("</dl>")[0];
    for (const [title, description] of searchFeatures) {
      expect(today, name).toContain(`${title}</dt><dd>${description}</dd>`);
    }
  }
});

test("the guides are in their groups, and each leads to the next", () => {
  const files = makeSite(now);
  const all = page(files, "docs/index.html");
  expect(all.indexOf("Start here")).toBeLessThan(
    all.indexOf("For whoever runs the server"),
  );
  expect(page(files, "docs/first-steps/index.html")).toContain(
    'Next<br><a href="/docs/chat/">',
  );
  expect(() =>
    makeSite({
      ...now,
      docs: { "a.md": "---\ntitle: A\nsummary: S\ngroup: x\norder: 1\n---\nB" },
    }),
  ).toThrow('docs/a.md: "x" isn\'t a group');
});

test("every page has its own title and description, and one main heading", () => {
  const titles = new Set<string>();
  for (const [name, body] of makeSite(now)) {
    if (!name.endsWith(".html")) continue;
    const title = /<title>(.+)<\/title>/.exec(String(body))?.[1] ?? "";
    expect(title, name).toContain(site.name);
    expect(titles.has(title), `${name}: ${title}`).toBe(false);
    titles.add(title);
    expect(String(body), name).toMatch(/<meta name="description" content=".+"/);
    expect(String(body).match(/<h1/g), name).toHaveLength(1);
  }
});

test("the feed has each release with its address, newest first, as valid text", () => {
  const feed = page(makeSite(content), "changelog/feed.xml");
  const links = [...feed.matchAll(/<guid.*?>(.*?)</g)].map((one) => one[1]);
  expect(links).toEqual([
    `${site.address}/changelog/0.10.0/`,
    `${site.address}/changelog/0.9.0/`,
  ]);
  expect(feed).toContain("<description>S &amp; T</description>");
  expect(feed).toContain("<pubDate>Tue, 01 Jun 2027 00:00:00 GMT</pubDate>");
  expect(feed).toContain("A &amp;amp; &amp;lt;b&amp;gt;");
});

test("without a release the page says so, and the feed is there without an item", () => {
  const files = makeSite({ ...now, releases: {} });
  const list = page(files, "changelog/index.html");
  expect(list).toContain("There is no release yet");
  expect(list).toContain('href="/features/"');
  const feed = page(files, "changelog/feed.xml");
  expect(feed).not.toContain("<item>");
  // RSS asks for these three.
  for (const part of ["title", "link", "description"])
    expect(feed).toMatch(new RegExp(`<${part}>[^<]+</${part}>`));
});

test("a release is in the list with its key changes, and has its own page", () => {
  const files = makeSite({
    ...now,
    releases: {
      "0.1.0.md": release("download: macOS | https://example.com/a.dmg\n"),
    },
  });
  const list = page(files, "changelog/index.html");
  const own = page(files, "changelog/0.1.0/index.html");
  expect(list).not.toContain("There is no release yet");
  expect(list).toContain('href="/changelog/0.1.0/"');
  for (const one of [list, own]) {
    expect(one).toContain('href="https://example.com/a.dmg"');
    expect(one).toContain("A &amp; &lt;b&gt;</h");
    expect(one).not.toContain("A & <b>");
  }
  expect(list).not.toContain("Notes");
  expect(own).toContain("Notes");
});

test("a newer version comes first, also from 0.9 to 0.10", () => {
  const list = page(makeSite(content), "changelog/index.html");
  expect(list.indexOf("/changelog/0.10.0/")).toBeLessThan(
    list.indexOf("/changelog/0.9.0/"),
  );
});

test("a broken release stops the whole build", () => {
  const broken = (text: string) => () =>
    makeSite({ ...now, releases: { "0.1.0.md": text } });
  expect(broken("no header")).toThrow("releases/0.1.0.md: ");
  for (const text of [
    `${release()}\n\n![A map](missing)`,
    release("picture: missing | A map\n"),
  ])
    expect(broken(text)).toThrow(
      'releases/0.1.0.md: the picture "missing" needs content/pictures/missing-light.png',
    );
  expect(broken(`${release()} [x](/nowhere/)`)).toThrow(
    "/nowhere/ doesn't exist",
  );
});

test("the agents overview and guide have different link names", () => {
  for (const [file, body] of makeSite(now)) {
    if (!file.endsWith(".html")) continue;
    const names = (path: string) =>
      [...String(body).matchAll(/<a [^>]*href="([^"]+)"[^>]*>([^<]+)<\/a>/g)]
        .filter((link) => link[1] === path)
        .map((link) => link[2]?.toLowerCase());
    const overview = names("/agents/");
    for (const name of names("/docs/agents/"))
      expect(overview, file).not.toContain(name);
  }
});

test("a link names the reset command", () => {
  const files = makeSite(now);
  expect(page(files, "docs/settings/index.html")).toMatch(
    /href="\/docs\/commands\/">[^<]*password reset[^<]*<\/a>/,
  );
});
