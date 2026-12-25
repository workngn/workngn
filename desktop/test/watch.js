// Looks ten times a second which app is in front, and what the test app has on the screen. app.mjs starts it with
// osascript, and reads one line for each look: "front" or "behind", the open windows, and those a person could see.
ObjC.import("AppKit");
ObjC.import("CoreGraphics");
ObjC.import("stdlib");
ObjC.import("unistd");

// biome-ignore lint/correctness/noUnusedVariables: osascript calls it
function run([name]) {
  for (;;) {
    // The system tells a program about other apps only while it listens, so this isn't a plain pause.
    $.NSRunLoop.currentRunLoop.runUntilDate(
      $.NSDate.dateWithTimeIntervalSinceNow(0.1),
    );
    if ($.getppid() === 1) $.exit(0); // the test was cut off
    const front = $.NSWorkspace.sharedWorkspace.frontmostApplication;
    const apps =
      $.NSRunningApplication.runningApplicationsWithBundleIdentifier(name).js;
    const ids = apps.map((app) => app.processIdentifier);
    const all = ObjC.deepUnwrap(
      ObjC.castRefToObject(
        $.CGWindowListCopyWindowInfo($.kCGWindowListOptionOnScreenOnly, 0),
      ),
    );
    const own = all.filter((one) => ids.includes(one.kCGWindowOwnerPID));
    const seen = own.filter((one) => one.kCGWindowAlpha > 0);
    const known = front.isNil() ? "nobody" : front.bundleIdentifier.js;
    const place =
      known === name ? "front" : known === "nobody" ? known : "behind";
    console.log(`${place} ${own.length} ${seen.length}`); // it goes to stderr
  }
}
