import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { byVersion, type Release, readDoc, readRelease } from "./content.ts";
import { designFonts, designScenes, designStyles, logoFile } from "./design.ts";
import { type FeedItem, makeFeed } from "./feed.ts";
import { Html, html } from "./html.ts";
import { findBrokenLinks } from "./links.ts";
import { renderMarkdown } from "./markdown.ts";
import { changelogPage, releasePage, type Shown } from "./pages/changelog.ts";
import { docPage, docsPage } from "./pages/docs.ts";
import { homePage } from "./pages/home.ts";
import { layout, type Page } from "./pages/layout.ts";
import { morePages } from "./pages/more.ts";
import { notFoundPage } from "./pages/notFound.ts";
import { type Pictures, showPicture } from "./pictures.ts";
import { site } from "./site.ts";

export type Files = Map<string, string | Uint8Array>;

/** Everything people edit. Texts and pictures are by file name. */
export type Content = {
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

/** Makes every file of the site. Throws if a text is wrong or a link is broken. */
export function makeSite(content: Content): Files {
  const { pictures } = content;
  const releases = byVersion(
    Object.entries(content.releases).map(([name, text]) =>
      named("releases", () => readRelease(name, text)),
    ),
  );

  const docs = Object.entries(content.docs).map(([name, text]) =>
    named("docs", () => readDoc(name, text)),
  );

  const render = (file: string, body: string) =>
    renderMarkdown(body, {
      file,
      address: "",
      picture: (name, alt) => showPicture(pictures, file, name, alt).text,
    });
  // Feed readers don't know our styles, so they get the text and the plain light picture.
  const renderForFeed = (file: string, body: string) =>
    renderMarkdown(body, {
      file,
      address: site.address,
      picture: (name, alt) =>
        new Html(
          `<p><img src="${site.address}/pictures/${name}-light.png" alt="${alt.replaceAll('"', "&quot;")}"></p>`,
        ).text,
    });
  const fileOf = (release: Release) => `releases/${release.version}.md`;
  const shown: Shown[] = releases.map((release) => ({
    release,
    picture:
      release.picture &&
      showPicture(
        pictures,
        fileOf(release),
        release.picture.name,
        release.picture.alt,
      ),
  }));

  const pages: Page[] = [
    homePage(),
    ...morePages(),
    docsPage(docs),
    ...docs.map((doc) =>
      docPage(doc, render(`docs/${doc.slug}.md`, doc.body), docs),
    ),
    changelogPage(shown),
    ...shown.map((one) =>
      releasePage(one, render(fileOf(one.release), one.release.body)),
    ),
    notFoundPage(),
  ];

  const items: FeedItem[] = releases.map((one) => ({
    title: `${site.name} ${one.version}`,
    address: `${site.address}/changelog/${one.version}/`,
    date: one.date,
    summary: one.summary,
    body: html`<ul>${one.changes.map(({ title, text }) => html`<li><strong>${title}.</strong> ${text}</li>`)}</ul>
${renderForFeed(fileOf(one), one.body)}`,
  }));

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
