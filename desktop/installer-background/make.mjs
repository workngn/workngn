// Draws the picture behind the icons in the Mac installer's window. Run it after the look changes:
//   node desktop/installer-background/make.mjs
// It needs a Mac (tiffutil) and the browser that the page's tests use.
//
// The picture fits a window of 660 by 400 points with icons of 128 points:
// the app's icon with its middle at 170, 170 and the link to Applications at 490, 170.
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const design = join(here, "../../web/src/design");
const { chromium } = createRequire(join(here, "../../web/package.json"))(
  "@playwright/test",
);

// The light colors of web/src/design/tokens.css. The Finder shows one picture in light and in dark.
const paper = "#fdfaf4"; // the paper of the scene
const text = "#1c2230"; // --w-text
const quiet = "#586273"; // --w-quiet
// The scene has nothing coral on purpose: the app's icon is the one coral thing in this window.
const scene = readFileSync(join(here, "sideboard.webp")).toString("base64");

const font = readFileSync(join(design, "fonts/InterVariable.woff2")).toString(
  "base64",
);
const page = `<!doctype html><style>
@font-face { font-family: Inter; font-weight: 100 900; src: url(data:font/woff2;base64,${font}); }
body { margin: 0; background: ${paper}; }
text { font-family: Inter; text-anchor: middle; }
</style>
<svg xmlns="http://www.w3.org/2000/svg" width="660" height="400" viewBox="0 0 660 400">
<image width="660" height="400" href="data:image/webp;base64,${scene}"/>
<text x="330" y="48" font-size="18" font-weight="650" fill="${text}">Drag Workngn to Applications</text>
<text x="330" y="72" font-size="13" fill="${quiet}">Then open it from your Applications folder.</text>
<path d="M280 170h96m-13-13l13 13-13 13" fill="none" stroke="${quiet}" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`;

const browser = await chromium.launch();
for (const [name, scale] of [
  ["background.png", 1],
  ["background@2x.png", 2],
]) {
  const tab = await browser.newPage({
    viewport: { width: 660, height: 400 },
    deviceScaleFactor: scale,
  });
  await tab.setContent(page);
  await tab.evaluate(() => document.fonts.ready);
  writeFileSync(join(here, name), await tab.screenshot());
  await tab.close();
}
await browser.close();

// One file with both sharpnesses, which is what the Finder wants.
execFileSync("tiffutil", [
  "-cathidpicheck",
  join(here, "background.png"),
  join(here, "background@2x.png"),
  "-out",
  join(here, "background.tiff"),
]);
console.log(`background written to ${here}`);
