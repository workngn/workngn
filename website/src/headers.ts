/**
 * What the host sends along with each file, by address. src/host.ts turns them into the host's own form.
 * The first group lets a page load only our own pictures, styles and fonts, and no scripts at all.
 */
export const headers: Record<string, Record<string, string>> = {
  "/*": {
    "Content-Security-Policy":
      "default-src 'none'; img-src 'self'; style-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
    "X-Content-Type-Options": "nosniff",
    "Referrer-Policy": "no-referrer",
  },
  // Fonts rarely change, so browsers may keep them for a month.
  "/fonts/*": { "Cache-Control": "public, max-age=2592000" },
};
