import { drawing } from "../design.ts";
import { type Html, html } from "../html.ts";
import { nameAndTagline, shortAddress, site } from "../site.ts";

export type Page = {
  path: string; // /changelog/, or /404.html
  title: string;
  description: string;
  main: Html;
};

const menu = [
  ["/features/", "Features"],
  ["/agents/", "How agents work"],
  ["/your-server/", "Your server"],
  ["/docs/", "Docs"],
  ["/changelog/", "Changelog"],
  ["/releases/", "Releases"],
] as const;

/** The frame around every page. */
export function layout(page: Page): Html {
  const { path } = page;
  const title = path === "/" ? nameAndTagline : `${page.title} – ${site.name}`;
  // The page for wrong addresses has no address of its own.
  const address = path.endsWith("/") && `${site.address}${path}`;
  return html`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${title}</title>
<meta name="description" content="${page.description}">
<meta name="color-scheme" content="light dark">
${
  address
    ? html`<link rel="canonical" href="${address}">
<meta property="og:url" content="${address}">`
    : html`<meta name="robots" content="noindex">`
}
<meta property="og:type" content="website">
<meta property="og:site_name" content="${site.name}">
<meta property="og:title" content="${title}">
<meta property="og:description" content="${page.description}">
<meta property="og:image" content="${site.address}/sharing.png">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta property="og:image:alt" content="${nameAndTagline}">
<meta name="twitter:card" content="summary_large_image">
<link rel="icon" href="/icon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/touch-icon.png">
<link rel="alternate" type="application/rss+xml" title="${site.name} changelog" href="/changelog/feed.xml">
<link rel="preload" href="/fonts/InterVariable.woff2" as="font" type="font/woff2" crossorigin>
<link rel="stylesheet" href="/style.css">
</head>
<body>
<a class="skip" href="#content">Skip to the content</a>
<header>
<div class="wide bar">
<a class="w-wordmark" href="/"${path === "/" && html` aria-current="page"`}>${drawing("logo")}${site.name}</a><span class="address">${shortAddress}</span>
<nav aria-label="Main">${menu.map(
    ([href, name]) =>
      html`<a class="w-row" href="${href}"${
        path === href
          ? html` aria-current="page"`
          : path.startsWith(href) && html` aria-current="true"`
      }>${name}</a>`,
  )}<a class="w-button w-button-main" href="/#today">See what works today</a></nav>
</div>
</header>
<main id="content" tabindex="-1">
${page.main}
</main>
<footer>
<div class="wide">
<p><strong>${site.name}</strong> is in early development. The code is public, and there is no release yet. Don't use it for important data.</p>
<p>This site has no cookies, no scripts and no tracking.</p>
<nav aria-label="More"><a href="/features/">Features</a><a href="/agents/">How agents work</a><a href="/your-server/">Your server</a><a href="/docs/">Docs</a><a href="/open-source/">Open source</a><a href="${site.code}">Code on GitHub</a><a href="/changelog/">Changelog</a><a href="/releases/">Releases</a><a href="/changelog/feed.xml">RSS feed</a></nav>
</div>
</footer>
</body>
</html>
`;
}

/** 24 December 2026 */
export const showDate = (date: string) =>
  html`<time datetime="${date}">${new Date(date).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  })}</time>`;
