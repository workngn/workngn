import { problem } from "./entries.ts";
import { Html, html } from "./html.ts";

export type Pictures = Record<string, Uint8Array>; // by file name

/**
 * Shows the picture "members". It has members-light.png and members-dark.png,
 * and, for narrow screens, members-phone-light.png and members-phone-dark.png if they exist.
 * All of them are twice the size they are shown at, to be sharp.
 */
export function showPicture(
  pictures: Pictures,
  file: string,
  name: string,
  alt: string,
  first = false, // seen at once, so the browser loads it at once
): Html {
  const version = (end: string) => {
    const picture = `${name}-${end}.png`;
    const bytes = pictures[picture];
    if (!bytes)
      throw problem(
        file,
        `the picture "${name}" needs content/pictures/${picture}`,
      );
    const { width, height } = size(file, picture, bytes);
    return html`="/pictures/${picture}" width="${width}" height="${height}"`;
  };
  const light = version("light"); // the first one that a new picture needs
  const dark = "(prefers-color-scheme: dark)";
  const phone = "(max-width: 40rem)";
  const hasPhone =
    `${name}-phone-light.png` in pictures ||
    `${name}-phone-dark.png` in pictures;
  return html`<picture>${
    hasPhone &&
    html`<source media="${phone} and ${dark}" srcset${version("phone-dark")}><source media="${phone}" srcset${version("phone-light")}>`
  }<source media="${dark}" srcset${version("dark")}><img src${light} alt="${alt}"${!first && new Html(' loading="lazy"')}></picture>`;
}

/** A PNG file says its size at a fixed place. Browsers keep the space free with it. */
function size(file: string, picture: string, bytes: Uint8Array) {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (bytes.length < 24 || view.getUint32(0) !== 0x89504e47)
    throw problem(file, `${picture} isn't a PNG picture`);
  return { width: view.getUint32(16) / 2, height: view.getUint32(20) / 2 };
}
