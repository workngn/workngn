import { expect, test } from "vitest";
import { type Content, makeSite, readContent } from "../src/makeSite.ts";
import { searchFeatures } from "../src/pages/features.ts";
import { site } from "../src/site.ts";

const now = readContent();
const page = (files: Map<string, string | Uint8Array>, name: string) =>
  String(files.get(name));

const text = "---\ntitle: A & <b>\nlabels: Fixed\nsummary: S & T\n---\nBody";
const content: Content = {
  ...now,
  changelog: { "2027-01-05-newer.md": text, "2027-01-04-older.md": text },
  releases: {},
};

test("the real site has all its pages", () => {
  const files = makeSite(now);
  for (const name of [
    "index.html",
    "changelog/index.html",
    "changelog/feed.xml",
    "releases/index.html",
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

test("the feed has each entry with its address, newest first, as valid text", () => {
  const feed = page(makeSite(content), "changelog/feed.xml");
  const links = [...feed.matchAll(/<guid.*?>(.*?)</g)].map((one) => one[1]);
  expect(links).toEqual([
    `${site.address}/changelog/newer/`,
    `${site.address}/changelog/older/`,
  ]);
  expect(feed).toContain("<title>A &amp; &lt;b&gt;</title>");
  expect(feed).toContain("<pubDate>Tue, 05 Jan 2027 00:00:00 GMT</pubDate>");
});

test("entries link to the one before and after", () => {
  const files = makeSite(content);
  expect(page(files, "changelog/newer/index.html")).toContain(
    'href="/changelog/older/"',
  );
  expect(page(files, "changelog/older/index.html")).toContain(
    'href="/changelog/newer/"',
  );
});

test("a title can't become HTML", () => {
  expect(page(makeSite(content), "changelog/index.html")).not.toContain(
    "A & <b>",
  );
});

test("without a release the page says so, and with one it shows the download", () => {
  const before = page(makeSite(content), "releases/index.html");
  expect(before).toContain("There is no release yet");
  const release =
    "---\ndate: 2027-06-01\nsummary: First.\ndownload: macOS | https://example.com/a.dmg\n---\nNotes";
  const files = makeSite({ ...content, releases: { "0.1.0.md": release } });
  const after = page(files, "releases/index.html");
  expect(after).not.toContain("There is no release yet");
  expect(after).toContain('href="https://example.com/a.dmg"');
  expect(files.has("releases/0.1.0/index.html")).toBe(true);
  expect(page(files, "changelog/feed.xml")).toContain("/releases/0.1.0/");
});

test("a newer version comes first, also from 0.9 to 0.10", () => {
  const release = "---\ndate: 2027-06-01\nsummary: S.\n---\nNotes";
  const files = makeSite({
    ...content,
    releases: { "0.9.0.md": release, "0.10.0.md": release },
  });
  const list = page(files, "releases/index.html");
  expect(list.indexOf("/releases/0.10.0/")).toBeLessThan(
    list.indexOf("/releases/0.9.0/"),
  );
});

test("a broken entry stops the whole build", () => {
  const broken = (body: string) => () =>
    makeSite({ ...content, changelog: { "2027-01-05-newer.md": body } });
  expect(broken("no header")).toThrow("changelog/2027-01-05-newer.md: ");
  expect(broken(`${text}\n\n![A map](missing)`)).toThrow(
    'changelog/2027-01-05-newer.md: the picture "missing" needs content/pictures/missing-light.png',
  );
  expect(broken(`${text} [x](/nowhere/)`)).toThrow("/nowhere/ doesn't exist");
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

test("links name the reset command and AI help in private channels", () => {
  const files = makeSite(now);
  expect(page(files, "docs/settings/index.html")).toMatch(
    /href="\/docs\/commands\/">[^<]*password reset[^<]*<\/a>/,
  );
  expect(page(files, "changelog/summaries/index.html")).toMatch(
    /href="\/changelog\/ai-in-private-channels\/">[^<]*AI help in private channels<\/a>/,
  );
});
