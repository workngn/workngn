// The one rule that can be tested only in front. This takes the screen for about 10 seconds, so it is no part of
// the check. Ask whoever works at the computer first, then: desktop/check.sh front
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { after, before, test } from "node:test";
import {
  app,
  cleanUp,
  countLooks,
  health,
  open,
  pause,
  serve,
} from "./app.mjs";

before(async () => {
  const plist = readFileSync(join(app, "Contents/Info.plist"), "utf8");
  assert.doesNotMatch(plist, /LSBackgroundOnly/, "This one stays behind.");
  await cleanUp();
});
after(cleanUp);

test("the title bar follows the page's colors while the window is in front", async () => {
  const page = await serve((path) =>
    path === "/api/v1/health" ? health : { body: countLooks },
  );
  await open(page.address);
  await page.wait("/look");
  await pause(4000);
  const looks = page.visits.filter((v) => v.path === "/look").length;
  assert.ok(looks >= 3, `it looked ${looks} times`); // once a second
});
