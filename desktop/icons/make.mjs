// Draws the app's icons from the logo, for macOS, Windows and Linux. Run it after the logo changes:
//   node desktop/icons/make.mjs
// It needs a Mac (iconutil) and the browser that the page's tests use. The logo is web/src/design/svg/logo.svg.
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const { chromium } = createRequire(join(here, "../../web/package.json"))(
  "@playwright/test",
);

const brand = "#ff6b4a"; // --w-brand
const white = "#ffffff"; // --w-on-brand
const ink = "#1c2230"; // --w-text

/**
 * The logo on a square of 28. "edge" is the clear space around the tile, and "corner" its radius.
 * Below 48 pixels the strokes are a little heavier, so that the W stays readable.
 */
const logo = (size, { edge: wanted, corner, more = "" }) => {
  const edge = (Math.floor((wanted * size) / 28) * 28) / size; // whole pixels, so that the tile's sides are sharp
  const tile = 28 - 2 * edge;
  const scale = tile / 28;
  const stroke = size < 48 ? 3.1 : 2.6;
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${size}" height="${size}" viewBox="0 0 28 28">
<rect x="${edge}" y="${edge}" width="${tile}" height="${tile}" rx="${corner * scale}" fill="${brand}"/>
<g transform="translate(${edge} ${edge}) scale(${scale})"><path d="M6 9.5l4.3 10.5 3.7-8 3.7 8L23 6.5" fill="none" stroke="${white}" stroke-width="${stroke}" stroke-linecap="round" stroke-linejoin="round"/></g>
${more}</svg>`;
};

// A Mac's icon leaves a tenth of clear space on each side, and its corner follows the system's shape.
const mac = { edge: 2.8, corner: 6.3 };
// Windows and Linux show the picture as it is, so the tile fills it, with the logo's own corner.
const whole = { edge: 0, corner: 8 };
// In a Linux panel, with a dot while an agent works. Its white ring keeps it apart from the tile and a dark panel.
const busy = {
  ...whole,
  more: `<circle cx="22.4" cy="22.4" r="4.6" fill="${ink}" stroke="${white}" stroke-width="2"/>`,
};

const browser = await chromium.launch();
async function draw(size, shape) {
  const page = await browser.newPage({
    viewport: { width: size, height: size },
  });
  await page.setContent(
    `<body style="margin:0;background:transparent">${logo(size, shape)}`,
  );
  const picture = await page.screenshot({ omitBackground: true });
  await page.close();
  return picture;
}

// macOS: icon.icns with every size from 16 to 1024.
const set = join(mkdtempSync(join(tmpdir(), "icons-")), "icon.iconset");
mkdirSync(set);
for (const size of [16, 32, 128, 256, 512]) {
  writeFileSync(join(set, `icon_${size}x${size}.png`), await draw(size, mac));
  writeFileSync(
    join(set, `icon_${size}x${size}@2x.png`),
    await draw(size * 2, mac),
  );
}
execFileSync("iconutil", ["-c", "icns", set, "-o", join(here, "icon.icns")]);

// Linux, and what Tauri asks for by name.
for (const [name, size] of [
  ["32x32.png", 32],
  ["128x128.png", 128],
  ["128x128@2x.png", 256],
  ["icon.png", 512],
  ["tray.png", 48],
])
  writeFileSync(join(here, name), await draw(size, whole));
writeFileSync(join(here, "tray-busy.png"), await draw(48, busy));

// Windows: icon.ico holds one PNG for each size.
const sizes = [16, 24, 32, 48, 64, 256];
const pictures = [];
for (const size of sizes) pictures.push(await draw(size, whole));
const head = Buffer.alloc(6 + 16 * sizes.length);
head.writeUInt16LE(1, 2); // an icon
head.writeUInt16LE(sizes.length, 4);
let place = head.length;
sizes.forEach((size, i) => {
  const at = 6 + 16 * i;
  head.writeUInt8(size === 256 ? 0 : size, at); // 0 means 256
  head.writeUInt8(size === 256 ? 0 : size, at + 1);
  head.writeUInt16LE(1, at + 4); // one layer
  head.writeUInt16LE(32, at + 6); // bits for each pixel
  head.writeUInt32LE(pictures[i].length, at + 8);
  head.writeUInt32LE(place, at + 12);
  place += pictures[i].length;
});
writeFileSync(join(here, "icon.ico"), Buffer.concat([head, ...pictures]));

await browser.close();
console.log(
  `icons written to ${here}: ${readFileSync(join(here, "icon.ico")).length} bytes in icon.ico`,
);
