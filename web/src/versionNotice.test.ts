import { expect, test } from "vitest";
import { createVersionNotice } from "./versionNotice";

const ok = (version: string) => ({ kind: "ok" as const, version });
const offline = { kind: "problem" as const, message: "No reply" };

test("only a change from the first version offers a reload", () => {
  const notice = createVersionNotice();
  expect(notice.check(ok("1.0.0"))).toBeUndefined();
  expect(notice.check(ok("1.0.0"))).toBeUndefined();
  expect(notice.check(ok("1.0.1"))).toBe("1.0.1");
  expect(notice.check(ok("1.0.1"))).toBe("1.0.1");
  expect(notice.check(ok("1.0.0"))).toBeUndefined();
});

test("dismissal lasts through a lost connection until the next version", () => {
  const notice = createVersionNotice();
  notice.check(ok("1.0.0"));
  notice.check(offline);
  expect(notice.check(ok("1.0.1"))).toBe("1.0.1");
  notice.dismiss("1.0.1");
  expect(notice.check(ok("1.0.1"))).toBeUndefined();
  notice.check(offline);
  expect(notice.check(ok("1.0.1"))).toBeUndefined();
  expect(notice.check(ok("1.0.2"))).toBe("1.0.2");
});

test("a lost connection or an unversioned build cannot signal an update", () => {
  const notice = createVersionNotice();
  for (const answer of [
    offline,
    ok("dev"),
    ok(""),
    ok("1.0.0"),
    offline,
    ok("1.0.0"),
    ok("  "),
    ok("dev"),
  ]) {
    expect(notice.check(answer)).toBeUndefined();
  }
});
