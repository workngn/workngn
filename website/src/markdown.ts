import { Marked, type Token, type Tokens } from "marked";
import { problem } from "./entries.ts";
import { Html, safe } from "./html.ts";

type Options = {
  file: string; // for messages
  headings: 2 | 3; // the level that "##" becomes, so that it fits below the page's title
  address: string; // put before links to our own pages: "" on the site, complete in the feed
  picture: (name: string, alt: string) => string;
};

/** Turns the text of an entry or a release into HTML. */
export function renderMarkdown(text: string, options: Options): Html {
  const { file, headings, address, picture } = options;
  const marked = new Marked<string, string>({
    renderer: {
      heading({ tokens, depth }) {
        if (depth === 1)
          throw problem(file, 'use "##" for headings. The title is already #');
        const level = headings + depth - 2;
        return `<h${level}>${this.parser.parseInline(tokens)}</h${level}>\n`;
      },
      link({ href, tokens }) {
        if (!/^(https:\/\/|\/|#)/.test(href))
          throw problem(
            file,
            `the link "${href}" must start with https:// or, for our own pages, with /`,
          );
        const full = href.startsWith("/") ? address + href : href;
        return `<a href="${safe(full)}">${this.parser.parseInline(tokens)}</a>`;
      },
      image({ href, text: alt }) {
        if (!alt.trim())
          throw problem(
            file,
            `the picture "${href}" needs a description: ![What it shows](${href})`,
          );
        return picture(href, alt);
      },
      paragraph({ tokens }) {
        const content = this.parser.parseInline(tokens);
        return isPicture(tokens) ? `${content}\n` : `<p>${content}</p>\n`;
      },
      html({ text: found }: Tokens.HTML | Tokens.Tag) {
        throw problem(
          file,
          `HTML isn't allowed. Write "${found.trim()}" as text or Markdown`,
        );
      },
    },
  });
  try {
    return new Html(marked.parse(text, { async: false }));
  } catch (error) {
    // marked adds a request to report the mistake to its makers, but the mistake is ours.
    const message = error instanceof Error ? error.message : String(error);
    throw new Error(message.replace(/\nPlease report this to .*$/, ""));
  }
}

const isPicture = (tokens: Token[]) =>
  tokens.length === 1 && tokens[0]?.type === "image";
