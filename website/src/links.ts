/** Finds links to pages, parts of pages and files that don't exist, and anything loaded from elsewhere. */
export function findBrokenLinks(
  files: Map<string, string | Uint8Array>,
  address: string, // of the site, such as https://example.com
): string[] {
  const problems: string[] = [];
  for (const [name, body] of files) {
    if (typeof body !== "string") continue;
    const say = (text: string) => problems.push(`/${name}: ${text}`);
    if (/<script/i.test(body)) say("the site works without scripts");

    for (const [, kind, link] of body.matchAll(
      /\b(href|src|srcset)="([^"]*)"/g,
    )) {
      if (link === undefined) continue;
      if (link.startsWith(address)) continue; // checked below
      if (/^[a-z]+:/.test(link)) {
        if (kind !== "href") say(`${link} is loaded from another site`);
        else if (!link.startsWith("https://")) say(`${link} must use https`);
      } else if (!/^[/#]/.test(link)) say(`${link} must start with /`);
      else check(link);
    }
    for (const [, link] of body.matchAll(/url\("?([^")]+)"?\)/g))
      if (link) check(link);
    // Complete addresses of our own pages, in the feed, the sitemap and the head of a page.
    const own = new RegExp(
      `${address.replaceAll(".", "\\.")}([^\\s"<&\\]]*)`,
      "g",
    );
    for (const [link, path] of body.matchAll(own)) check(path || "/", link);

    function check(link: string, shown = link) {
      const [path = "", part] = link.split("#");
      const target = path ? toFile(path) : name;
      const found = files.get(target);
      if (found === undefined) {
        if (files.has(`${target}/index.html`))
          say(`${shown} needs a / at the end`);
        else say(`${shown} doesn't exist`);
      } else if (part && !String(found).includes(` id="${part}"`))
        say(`${shown} has no such part`);
    }
  }
  return problems;
}

/** The file behind an address: "/changelog/" is changelog/index.html. */
export const toFile = (path: string) =>
  path.slice(1) + (path.endsWith("/") ? "index.html" : "");
