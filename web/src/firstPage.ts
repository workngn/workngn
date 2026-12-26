const quietly = (code: Promise<unknown>) => {
  code.catch(() => {}); // The page itself asks again, and says so if it fails.
};

/**
 * Asks for the code behind an address while the server still says who is signed in. Otherwise
 * each step waits for the one before, and on a slow line that costs more than the smaller files save.
 */
export function loadFirstPage(path: string) {
  const inside = /^\/w\/[^/]+(?:\/([^/]+))?/.exec(path);
  if (!inside) return;
  quietly(import("./SignedIn"));
  if (inside[1] === "c") {
    quietly(import("./DirectPages"));
    quietly(import("./ChannelPages"));
  }
  if (inside[1] === "inbox") quietly(import("./InboxPage"));
}
