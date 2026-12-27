// The window of the workspace opens where it was. Only on a Mac, which can tell where a window is that nobody sees.
// src/placement.rs tries the arrangements of screens.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { after, before, test } from "node:test";
import {
  finish,
  health,
  open,
  pause,
  prepare,
  running,
  serve,
  settings,
  stop,
  words,
} from "./app.mjs";

before(prepare);
after(finish);

/** The screens without the menu bar and the dock, and the large window of the app, all in points from the top left. */
function look() {
  const [id] = running();
  return JSON.parse(
    execFileSync(
      "osascript",
      [
        "-l",
        "JavaScript",
        "-e",
        `ObjC.import("AppKit"); ObjC.import("CoreGraphics");
        const all = $.NSScreen.screens.js, top = all[0].frame.size.height;
        const screens = all.map(({ visibleFrame: { origin, size } }) => ({ X: origin.x, Y: top - origin.y - size.height, Width: size.width, Height: size.height }));
        const windows = ObjC.deepUnwrap(ObjC.castRefToObject($.CGWindowListCopyWindowInfo($.kCGWindowListOptionOnScreenOnly, 0)));
        JSON.stringify({ screens, window: windows.filter((one) => one.kCGWindowOwnerPID === ${id ?? 0} && one.kCGWindowBounds.Height > 100).map((one) => one.kCGWindowBounds)[0] })`,
      ],
      { encoding: "utf8" },
    ),
  );
}
async function opened() {
  for (let i = 0; i < 100; i++) {
    if (running().length && look().window) break;
    await pause(100);
  }
  await pause(700); // until it rests
  const seen = look();
  assert.ok(seen.window, `there is no window. The app says: ${words()}`);
  return seen;
}
const inside = ({ screens, window }) =>
  screens.some(
    (one) =>
      window.X >= one.X &&
      window.Y >= one.Y &&
      window.X + window.Width <= one.X + one.Width &&
      window.Y + window.Height <= one.Y + one.Height,
  );
const remembered = () => JSON.parse(readFileSync(settings, "utf8")).window;

test("the window opens where it was, and always on a screen that is there", async () => {
  const { address: server } = await serve((path) =>
    path === "/api/v1/health" ? health : { body: "<!doctype html><p>Hello" },
  );
  await open(server);
  const { screens } = await opened();
  let was;
  for (const { X, Y } of screens) {
    was = { position: [X + 40, Y + 60], size: [500, 520], maximized: false };
    await open(server, { window: was });
    const { window } = await opened();
    assert.deepEqual(
      [window.X, window.Y, window.Width],
      [...was.position, 500],
    );
    await stop();
    assert.deepEqual(remembered(), was);
  }

  // Its screen is gone. The place stays remembered, for when the screen is back.
  const gone = {
    position: [-90000, 70000],
    size: [500, 520],
    maximized: false,
  };
  await open(server, { window: gone });
  assert.ok(inside(await opened()));
  await stop();
  assert.deepEqual(remembered(), gone);

  await open(server, { window: { ...was, maximized: true } });
  const { window: full } = await opened();
  assert.ok(full.Width > 500 && full.Height > 560);
  await stop();
  assert.deepEqual(remembered(), { ...was, maximized: true });

  for (const window of ["broken", { ...was, size: [0, -5] }]) {
    await open(server, { window });
    assert.equal(
      (await opened()).window.Width,
      Math.min(1200, screens[0].Width),
    );
  }
});
