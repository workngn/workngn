import { join } from "node:path";
import { chromium } from "@playwright/test";
import { designFonts, designStyles, drawing } from "./design.ts";
import { Html, html } from "./html.ts";
import { shortAddress, site } from "./site.ts";

// Draws the sharing picture, the same one for the project on GitHub, and the touch icon, with the
// current name and look.
// Run it after changing the name, or after a change in web/src/design/: pnpm drawings
const folder = join(import.meta.dirname, "../public");

// The page below has no address, so the fonts travel inside the styles.
const fonts = designFonts();
const styles = designStyles().replace(
  /\/fonts\/([\w.-]+)/g,
  (_, name: string) => {
    const bytes = fonts[name] ?? new Uint8Array();
    const text = bytes.reduce(
      (all, byte) => all + String.fromCharCode(byte),
      "",
    );
    return `data:font/woff2;base64,${btoa(text)}`;
  },
);

const sharing = html`<style>${new Html(styles)}
body { display: grid; grid-template-columns: 1fr 470px; gap: 48px; align-items: center; width: 1200px; height: 630px; padding: 0 64px }
.w-wordmark { font-size: 40px; line-height: 1.55 }
h1 { margin: 28px 0 24px; font-size: 62px; line-height: 1.1 }
p { font-size: 28px; line-height: 1.4 }
.w-card { padding: 32px 24px; border-radius: 24px }
.w-card svg { width: 100%; height: auto }
</style><div><span class="w-wordmark">${drawing("logo")}${site.name}</span><h1 class="w-display">${site.tagline}</h1><p class="w-quiet">${shortAddress}</p></div>
<div class="w-card w-card-soft">${drawing("talk-to-result")}</div>`;

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
await page.setContent(sharing.text);
await page.evaluate("document.fonts.ready");
await page.screenshot({ path: join(folder, "sharing.png") });

// GitHub shows link previews in another size.
await page.setViewportSize({ width: 1280, height: 640 });
await page.addStyleTag({ content: "body { width: 1280px; height: 640px }" });
await page.screenshot({
  path: join(folder, "../../docs/pictures/link-preview.png"),
});

await page.setViewportSize({ width: 180, height: 180 });
// Phones round the corners themselves, so the logo's own corners are filled.
await page.setContent(
  html`<style>${new Html(styles)}
body { background: var(--w-brand) }
svg { display: block; width: 180px; height: 180px }
</style>${drawing("logo")}`.text,
);
await page.screenshot({ path: join(folder, "touch-icon.png") });
await browser.close();
