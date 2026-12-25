import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { designFonts, designScenes, designStyles, logoFile } from "./design.ts";
import {
  byVersion,
  type Entry,
  inOrder,
  readDoc,
  readEntry,
  readRelease,
} from "./entries.ts";
import { type FeedItem, makeFeed } from "./feed.ts";
import { Html } from "./html.ts";
import { findBrokenLinks } from "./links.ts";
import { renderMarkdown } from "./markdown.ts";
import { changelogPage, entryPage } from "./pages/changelog.ts";
import { docPage, docsPage } from "./pages/docs.ts";
import { homePage } from "./pages/home.ts";
import { layout, type Page } from "./pages/layout.ts";
import { morePages } from "./pages/more.ts";
import { notFoundPage } from "./pages/notFound.ts";
import { releasePage, releasesPage } from "./pages/releases.ts";
import { type Pictures, showPicture } from "./pictures.ts";
import { site } from "./site.ts";

export type Files = Map<string, string | Uint8Array>;

/** Everything people edit. Entries are texts by file name. */
export type Content = {
  changelog: Record<string, string>;
  releases: Record<string, string>;
  docs: Record<string, string>;
  pictures: Pictures;
  others: Record<string, string | Uint8Array>; // copied as they are
};

const root = join(import.meta.dirname, "..");

export function readContent(): Content {
  const read = (folder: string, end: string) =>
    readdirSync(join(root, folder)).filter((name) => name.endsWith(end));
  const texts = (folder: string) =>
    Object.fromEntries(
      read(folder, ".md").map((name) => [
        name,
        readFileSync(join(root, folder, name), "utf8"),
      ]),
    );
  const bytes = (folder: string, names: string[]) =>
    Object.fromEntries(
      names.map((name) => [name, readFileSync(join(root, folder, name))]),
    );
  return {
    changelog: texts("content/changelog"),
    releases: texts("content/releases"),
    docs: texts("content/docs"),
    pictures: bytes("content/pictures", read("content/pictures", ".png")),
    others: {
      "style.css": `${designStyles()}\n${readFileSync(join(root, "public/style.css"), "utf8")}`,
      "icon.svg": logoFile(),
      ...bytes("public", read("public", ".png")),
      ...designScenes(["desk-by-window-strip"]),
      ...Object.fromEntries(
        Object.entries(designFonts()).map(([name, font]) => [
          `fonts/${name}`,
          font,
        ]),
      ),
    },
  };
}

/** Makes every file of the site. Throws if an entry is wrong or a link is broken. */
export function makeSite(content: Content): Files {
  const { pictures } = content;
  const entries = inOrder(
    Object.entries(content.changelog).map(([name, text]) =>
      named("changelog", () => readEntry(name, text)),
    ),
  );
  const releases = byVersion(
    Object.entries(content.releases).map(([name, text]) =>
      named("releases", () => readRelease(name, text)),
    ),
  );

  const docs = Object.entries(content.docs).map(([name, text]) =>
    named("docs", () => readDoc(name, text)),
  );

  const render = (file: string, body: string, headings: 2 | 3) =>
    renderMarkdown(body, {
      file,
      headings,
      address: "",
      picture: (name, alt) => showPicture(pictures, file, name, alt).text,
    });
  // Feed readers don't know our styles, so they get the plain light picture.
  const renderForFeed = (file: string, body: string) =>
    renderMarkdown(body, {
      file,
      headings: 2,
      address: site.address,
      picture: (name, alt) =>
        new Html(
          `<p><img src="${site.address}/pictures/${name}-light.png" alt="${alt.replaceAll('"', "&quot;")}"></p>`,
        ).text,
    });
  const fileOf = (entry: Entry) => `changelog/${entry.date}-${entry.slug}.md`;

  const pages: Page[] = [
    homePage(entries),
    ...morePages(),
    docsPage(docs),
    ...docs.map((doc) =>
      docPage(doc, render(`docs/${doc.slug}.md`, doc.body, 2), docs),
    ),
    changelogPage(
      entries.map((entry) => ({
        entry,
        body: render(fileOf(entry), entry.body, 3),
      })),
      releases.length > 0,
    ),
    ...entries.map((entry, i) =>
      entryPage(entry, render(fileOf(entry), entry.body, 2), {
        newer: entries[i - 1],
        older: entries[i + 1],
      }),
    ),
    releasesPage(
      releases.map((release) => ({
        release,
        body: render(`releases/${release.version}.md`, release.body, 3),
      })),
    ),
    ...releases.map((release) =>
      releasePage(
        release,
        render(`releases/${release.version}.md`, release.body, 2),
      ),
    ),
    notFoundPage(),
  ];

  const items: FeedItem[] = [
    ...releases.map((one) => ({
      title: `${site.name} ${one.version}`,
      address: `${site.address}/releases/${one.version}/`,
      date: one.date,
      labels: ["Release"],
      summary: one.summary,
      body: renderForFeed(`releases/${one.version}.md`, one.body),
    })),
    ...entries.map((one) => ({
      title: one.title,
      address: `${site.address}/changelog/${one.slug}/`,
      date: one.date,
      labels: one.labels,
      summary: one.summary,
      body: renderForFeed(fileOf(one), one.body),
    })),
  ].sort((a, b) => b.date.localeCompare(a.date));

  const files: Files = new Map(Object.entries(content.others));
  for (const [name, bytes] of Object.entries(pictures))
    files.set(`pictures/${name}`, bytes);
  for (const page of pages)
    files.set(
      page.path.endsWith("/")
        ? `${page.path}index.html`.slice(1)
        : page.path.slice(1),
      layout(page).text,
    );
  files.set(
    "changelog/feed.xml",
    makeFeed(items, `${site.address}/changelog/feed.xml`),
  );
  files.set("sitemap.xml", sitemap(pages));
  files.set(
    "robots.txt",
    `User-agent: *\nAllow: /\n\nSitemap: ${site.address}/sitemap.xml\n`,
  );
  const broken = findBrokenLinks(files, site.address);
  if (broken.length > 0) throw new Error(`Broken links:\n${broken.join("\n")}`);
  return files;
}

/** Puts the folder before the file's name in a message. */
function named<T>(folder: string, read: () => T): T {
  try {
    return read();
  } catch (error) {
    throw problemIn(folder, error);
  }
}
const problemIn = (folder: string, error: unknown) =>
  new Error(`${folder}/${error instanceof Error ? error.message : error}`);

const sitemap = (pages: Page[]) => `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${pages
  .filter((page) => page.path.endsWith("/"))
  .map((page) => `  <url><loc>${site.address}${page.path}</loc></url>`)
  .join("\n")}
</urlset>
`;
