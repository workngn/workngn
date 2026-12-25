import { type Html, safe } from "./html.ts";
import { site } from "./site.ts";

export type FeedItem = {
  title: string;
  address: string;
  date: string;
  labels: string[];
  summary: string;
  body: Html;
};

/** The RSS feed that people follow the changelog and the releases with. */
export function makeFeed(items: FeedItem[], ownAddress: string): string {
  const item = (one: FeedItem) => `
    <item>
      <title>${safe(one.title)}</title>
      <link>${one.address}</link>
      <guid isPermaLink="true">${one.address}</guid>
      <pubDate>${new Date(one.date).toUTCString()}</pubDate>${one.labels
        .map((label) => `\n      <category>${safe(label)}</category>`)
        .join("")}
      <description>${safe(one.summary)}</description>
      <content:encoded>${safe(one.body.text)}</content:encoded>
    </item>`;
  return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:content="http://purl.org/rss/1.0/modules/content/">
  <channel>
    <title>${safe(site.name)} changelog</title>
    <link>${site.address}/changelog/</link>
    <atom:link href="${ownAddress}" rel="self" type="application/rss+xml"/>
    <description>What people can do now, and new versions.</description>
    <language>en</language>${items.map(item).join("")}
  </channel>
</rss>
`;
}
