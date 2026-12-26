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

test("a stale list brings back a dismissed update until the list recovers", () => {
  const notice = createVersionNotice();
  notice.check(ok("1"));
  notice.dismiss("2");
  expect(notice.check(ok("2"), true)).toBe("2");
  expect(notice.check(ok("2"), false)).toBeUndefined();
});

test("a successful refresh clears only its own warning", async () => {
  const { markStale, staleText } = await import("./versionNotice");
  const first = markStale("list");
  const second = markStale("list");
  const messages = markStale("messages");
  first();
  expect(staleText()).toContain("Messages and lists");
  messages();
  expect(staleText()).toContain("A list could not be refreshed");
  second();
  expect(staleText()).toBe("");
});
