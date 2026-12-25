import type { Entry } from "../entries.ts";
import { type Html, html } from "../html.ts";
import { site } from "../site.ts";
import { type Page, showDate } from "./layout.ts";
import { labelList } from "./states.ts";

/** Every entry in full, newest first. Entries of the same day share one date. */
export function changelogPage(
  all: { entry: Entry; body: Html }[],
  released: boolean,
): Page {
  const days = [...new Set(all.map(({ entry }) => entry.date))];
  return {
    path: "/changelog/",
    title: "Changelog",
    description: `What people can do with ${site.name} now, newest first.`,
    main: html`<div class="wide opening">
<h1>Changelog</h1>
<p>What you can do with ${site.name} now, newest first.${!released && " There's no public release yet, so this is what works in the version we're building."}</p>
<p><a href="/changelog/feed.xml">Follow it with RSS</a></p>
</div>
<div class="wide days">${days.map(
      (day) => html`
<section class="day" aria-label="${dayName(day)}">
<p class="date">${showDate(day)}</p>
<div>${all
        .filter(({ entry }) => entry.date === day)
        .map(
          ({ entry, body }) => html`
<article>
<h2><a href="/changelog/${entry.slug}/">${entry.title}</a></h2>
${labelList(entry.labels)}
<div class="text">${body}</div>
</article>`,
        )}</div>
</section>`,
    )}</div>`,
  };
}

const dayName = (day: string) => `Changes of ${day}`;

/** One entry at its permanent address. */
export function entryPage(
  entry: Entry,
  body: Html,
  near: { newer?: Entry | undefined; older?: Entry | undefined },
): Page {
  const link = (name: string, to?: Entry) =>
    to &&
    html`<p>${name}<br><a href="/changelog/${to.slug}/">${to.title}</a></p>`;
  return {
    path: `/changelog/${entry.slug}/`,
    title: entry.title,
    description: entry.summary,
    main: html`<article class="narrow">
<p><a href="/changelog/">All changes</a></p>
<h1>${entry.title}</h1>
<p class="about">${showDate(entry.date)}${labelList(entry.labels)}</p>
<div class="text">${body}</div>
</article>
<nav class="narrow near" aria-label="Other changes">${link("Newer", near.newer)}${link("Older", near.older)}</nav>`,
  };
}
