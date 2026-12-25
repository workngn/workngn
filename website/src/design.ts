import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { Html } from "./html.ts";

// The look belongs to the product. The website reads it from there and keeps no copy.
const folder = join(import.meta.dirname, "../../web/src/design");
const read = (file: string) => readFileSync(join(folder, file), "utf8");

/** The shared styles, in the order they need. The fonts are at /fonts/ on the website. */
export const designStyles = () =>
  ["fonts.css", "tokens.css", "base.css", "parts.css"]
    .map(read)
    .join("\n")
    .replaceAll('url("./fonts/', 'url("/fonts/');

/** The font files with their licenses, by name. */
export const designFonts = () =>
  Object.fromEntries(
    readdirSync(join(folder, "fonts"))
      .filter((name) => /\.woff2$|LICENSE/.test(name))
      .map((name) => [name, readFileSync(join(folder, "fonts", name))]),
  );

/** The painted scenes that the website shows, by name. docs/brand.md says how they are made. */
export const designScenes = (names: string[]) =>
  Object.fromEntries(
    names.map((name) => [
      `scenes/${name}.webp`,
      readFileSync(join(folder, "scenes", `${name}.webp`)),
    ]),
  );

/** A drawing or an icon from svg/, to put into a page. It follows light and dark. */
export const drawing = (name: string) =>
  new Html(read(`svg/${name}.svg`).trim());

/** The logo as a file of its own. Outside a page, the names of colors mean nothing. */
export const logoFile = () =>
  read("svg/logo.svg").replace(/var\(--[\w-]+, (#\w+)\)/g, "$1");
