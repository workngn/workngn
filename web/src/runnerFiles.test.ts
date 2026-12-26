import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { runnerFiles } from "./runnerFiles";

test("a release has a runner for each kind of computer", () => {
  expect(runnerFiles("0.1.0").map(({ file }) => file)).toEqual([
    "workngn-runner-0.1.0-macos-arm64.tar.gz",
    "workngn-runner-0.1.0-macos-amd64.tar.gz",
    "workngn-runner-0.1.0-linux-amd64.tar.gz",
    "workngn-runner-0.1.0-linux-arm64.tar.gz",
  ]);
});

test("a beta has its own files", () => {
  expect(runnerFiles("0.1.0-beta.3")[0]?.file).toBe(
    "workngn-runner-0.1.0-beta.3-macos-arm64.tar.gz",
  );
});

test("a server that isn't a release names no file that nobody made", () => {
  for (const version of [
    "dev",
    "test",
    "",
    "0.1.0-beta",
    "0.1.0-canary.812",
    "0.1",
  ])
    expect(runnerFiles(version)).toEqual([]);
});

test("the release gives its files the same names", () => {
  const script = readFileSync("../scripts/release.sh", "utf8");
  // biome-ignore lint/suspicious/noTemplateCurlyInString: this is the script's own text
  expect(script).toContain("shown=${system/darwin/macos}");
  expect(script).toContain('name="workngn-runner-$version-$shown-$processor"');
});
