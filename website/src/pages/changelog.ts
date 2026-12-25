import type { Release } from "../content.ts";
import { drawing } from "../design.ts";
import { type Html, html } from "../html.ts";
import { site } from "../site.ts";
import { type Page, showDate } from "./layout.ts";

export type Shown = { release: Release; picture?: Html | undefined };

const addressOf = ({ version }: Release) => `/changelog/${version}/`;

/** Every release with its key changes, newest first. The date stays in view beside them. */
export function changelogPage(all: Shown[]): Page {
  const none = all.length === 0;
  return {
    path: "/changelog/",
    title: "Changelog",
    description: none
      ? `${site.name} has no release yet. Every version will be here, with its key changes.`
      : `Every version of ${site.name} with its key changes, newest first.`,
    main: html`<div class="wide opening">
<h1>Changelog</h1>
${!none && html`<p>Every version with its key changes, newest first. <a href="/changelog/feed.xml">Follow it with RSS</a></p>`}
</div>
${none ? nothingYet : html`<div class="wide">${all.map(entry)}</div>`}`,
  };
}

const nothingYet = html`<div class="wide">
<div class="w-card w-card-soft empty">
${drawing("nothing-waits")}
<div>
<h2>There is no release yet</h2>
<p>The first one will be version 0.1. We don't promise a date, but the <a href="/changelog/feed.xml">RSS feed</a> will announce it. Until then, see <a href="/features/">what works today</a>, or read the <a href="${site.code}">code on GitHub</a>.</p>
</div>
</div>
</div>`;

const entry = ({ release, picture }: Shown) => html`
<section class="release" aria-labelledby="v${release.version}">
<p class="date">${showDate(release.date)}</p>
<div>
<h2 id="v${release.version}"><a href="${addressOf(release)}">${site.name} ${release.version}</a></h2>
<p class="lead">${release.summary}</p>
${downloads(release)}
${picture}
${keyChanges(release, "h3")}
<p class="more"><a href="${addressOf(release)}">Read more about ${release.version}</a></p>
</div>
</section>`;

/** One release at its permanent address, with the longer text. */
export const releasePage = ({ release, picture }: Shown, body: Html): Page => ({
  path: addressOf(release),
  title: `Version ${release.version}`,
  description: release.summary,
  main: html`<article class="narrow">
<p><a href="/changelog/">All releases</a></p>
<h1>${site.name} ${release.version}</h1>
<p class="about">${showDate(release.date)}</p>
<p class="lead">${release.summary}</p>
${downloads(release)}
${picture}
${keyChanges(release, "h2")}
<div class="text longer">${body}</div>
</article>`,
});

const keyChanges = ({ version, changes }: Release, level: "h2" | "h3") =>
  html`<ul class="changes" aria-label="Key changes of ${version}">${changes.map(
    ({ title, text }) =>
      html`<li>${level === "h2" ? html`<h2>${title}</h2>` : html`<h3>${title}</h3>`}<p>${text}</p></li>`,
  )}</ul>`;

const downloads = ({ version, downloads: files }: Release) =>
  files.length > 0 &&
  html`<ul class="downloads" aria-label="Downloads of ${version}">${files.map(
    ({ name, address }) =>
      html`<li><a class="w-button w-button-main" href="${address}">Download for ${name}</a></li>`,
  )}</ul>`;
