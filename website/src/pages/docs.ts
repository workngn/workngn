import { type Doc, type DocGroup, docGroups } from "../entries.ts";
import { type Html, html } from "../html.ts";
import { site } from "../site.ts";
import type { Page } from "./layout.ts";

// The guides. Each one tells only what works today, in the words of the pages themselves.

const groups = Object.keys(docGroups) as DocGroup[];

/** In the order of the list: first the group, then the number in the file. */
export const inReadingOrder = (docs: Doc[]) =>
  [...docs].sort(
    (a, b) =>
      groups.indexOf(a.group) - groups.indexOf(b.group) || a.order - b.order,
  );

export function docsPage(docs: Doc[]): Page {
  return {
    path: "/docs/",
    title: "Docs",
    description: `Guides for ${site.name}: first steps, chat, tickets and agents for people in a workspace, and installing and running the server.`,
    main: html`<div class="wide opening">
<h1>Docs</h1>
<p>Guides for what works today. ${site.name} is in early development. You can <a href="/docs/install/">build and start it yourself</a>, but there is no release yet, so don't use it for important data. The <a href="/features/">features</a> say what is planned.</p>
</div>
${groups.map((group) => {
  const inGroup = inReadingOrder(docs).filter((doc) => doc.group === group);
  return (
    inGroup.length > 0 &&
    html`<section class="wide" aria-labelledby="${group}">
<h2 id="${group}">${docGroups[group]}</h2>
<ul class="guides">${inGroup.map((doc) => html`<li><a href="/docs/${doc.slug}/">${doc.title}</a><span>${doc.summary}</span></li>`)}</ul>
</section>`
  );
})}`,
  };
}

export function docPage(doc: Doc, body: Html, docs: Doc[]): Page {
  const all = inReadingOrder(docs);
  const at = all.findIndex((one) => one.slug === doc.slug);
  const link = (name: string, to?: Doc) =>
    to && html`<p>${name}<br><a href="/docs/${to.slug}/">${to.title}</a></p>`;
  return {
    path: `/docs/${doc.slug}/`,
    title: doc.title,
    description: doc.summary,
    main: html`<article class="narrow">
<p><a href="/docs/">All guides</a></p>
<h1>${doc.title}</h1>
<p class="about">${docGroups[doc.group]}</p>
<div class="text">${body}</div>
</article>
<nav class="narrow near" aria-label="Other guides">${link("Before", all[at - 1])}${link("Next", all[at + 1])}</nav>`,
  };
}
