import { drawing } from "../design.ts";
import type { Release } from "../entries.ts";
import { type Html, html } from "../html.ts";
import { site } from "../site.ts";
import { type Page, showDate } from "./layout.ts";

/** What the first release needs: all of phases 0 to 8 in docs/roadmap.md, without what works already. */
const before = [
  [
    "Agent runs",
    "Claude Code takes a ticket and works on it, on your own computer.",
  ],
  [
    "Review",
    "You read an agent's work, answer its questions, and accept the result or send it back.",
  ],
  ["More coding tools", "Codex and OpenCode, with the same steps and limits."],
  [
    "Connected tools and secrets",
    "Agents use other software, such as Figma or Sentry, and keys that you give them. You choose which agent gets what.",
  ],
  [
    "Agents in the workspace",
    "They search what they may see, comment, create tickets and suggest changes to others. In a channel, you can ask one a question.",
  ],
  [
    "Desktop app",
    "One signed download for macOS, Windows and Linux, with the program for agents inside. It updates itself.",
  ],
  [
    "Public release",
    "A version with a number, made to be installed and updated, and an independent security review.",
  ],
] as const;

export function releasesPage(all: { release: Release; body: Html }[]): Page {
  const none = all.length === 0;
  return {
    path: "/releases/",
    title: "Releases",
    description: none
      ? `${site.name} has no public release yet. Versions, notes and downloads will be here.`
      : `Every version of ${site.name}, with notes and downloads.`,
    main: html`<div class="wide opening">
<h1>Releases</h1>
<p>${
      none
        ? "Every version will be here, with its notes and downloads."
        : "Every version, with its notes and downloads. The newest is first."
    }</p>
</div>
${none ? nothingYet : list(all)}`,
  };
}

const nothingYet = html`<div class="wide">
<div class="w-card w-card-soft empty">
${drawing("nothing-waits")}
<div>
<h2>There is no release yet</h2>
<p>The first one will be version 0.1. We don't promise a date. Until then, you can <a href="/docs/install/">build it yourself</a> from the public code, but not for important data. The <a href="/changelog/">changelog</a> shows what already works, and its <a href="/changelog/feed.xml">RSS feed</a> will announce new versions.</p>
</div>
</div>
</div>
<section class="wide" aria-labelledby="before">
<h2 id="before">What comes before 0.1</h2>
<p class="lead">Chat, tickets and AI help already work. The first version waits for all of these parts too, and some of them are partly built.</p>
<ol class="before">${before.map(([name, text]) => html`<li><strong>${name}.</strong> ${text}</li>`)}</ol>
</section>`;

const list = (all: { release: Release; body: Html }[]) =>
  html`<div class="wide days">${all.map(
    ({ release, body }) => html`
<section class="day" aria-labelledby="v${release.version}">
<p class="date">${showDate(release.date)}</p>
<article>
<h2 id="v${release.version}"><a href="/releases/${release.version}/">${site.name} ${release.version}</a></h2>
${downloads(release)}
<div class="text">${body}</div>
</article>
</section>`,
  )}</div>`;

export const releasePage = (release: Release, body: Html): Page => ({
  path: `/releases/${release.version}/`,
  title: `Version ${release.version}`,
  description: release.summary,
  main: html`<article class="narrow">
<p><a href="/releases/">All releases</a></p>
<h1>${site.name} ${release.version}</h1>
<p class="about">${showDate(release.date)}</p>
${downloads(release)}
<div class="text">${body}</div>
</article>`,
});

const downloads = ({ version, downloads: files }: Release) =>
  files.length > 0 &&
  html`<ul class="downloads" aria-label="Downloads of ${version}">${files.map(
    ({ name, address }) =>
      html`<li><a class="w-button w-button-main" href="${address}">Download for ${name}</a></li>`,
  )}</ul>`;
