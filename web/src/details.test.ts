import { assert, test } from "vitest";
import { details, helpFor, noteVersion } from "./details";

const device = {
  pathname: "/w/MARKED/p/MARKED/t/MARKED",
  userAgent: "Mozilla/5.0 MARKED Chrome/121.0.0.0 Safari/537.36",
  onLine: false,
  title: "MARKED title",
  href: "https://example.com/MARKED?session=MARKED",
  name: "MARKED person",
  text: "MARKED message",
};
const at = new Date("2026-05-01T10:20:30Z");

test("a crash report contains only the public facts", () => {
  noteVersion("MARKED");
  const lines = details("Something went wrong here", device, at);
  assert.strictEqual(
    lines,
    [
      "Time: 2026-05-01T10:20:30.000Z",
      "Page: Ticket",
      "Problem: Something went wrong here",
      "Page version: unknown",
      "Server version: unknown",
      "Browser: Chrome 121",
      "Network: offline",
    ].join("\n"),
  );
});

test("a lost connection keeps both versions through an update", () => {
  noteVersion("1.2.3");
  noteVersion("1.2.4-rc.1");
  const lines = details("The server can't be reached.", device, at);
  assert.ok(lines?.includes("Page version: 1.2.3\nServer version: 1.2.4-rc.1"));
});

test("only known server failures can be copied", () => {
  const disk = "The server's disk is full, so nothing can be saved.";
  assert.ok(details(`Not sent. ${disk}`, device, at)?.includes(disk));
  assert.strictEqual(details("Write a title.", device, at), undefined);
  assert.strictEqual(details("MARKED server reply", device, at), undefined);
});

test("an owner gets the reason without the service name", () => {
  const lines = details(
    "MARKED refused the workspace's key. There is no summary. Ask an owner to look at it.",
    device,
    at,
  );
  assert.ok(lines?.includes("There is no summary."));
  assert.ok(!lines?.includes("MARKED"));
});

test("a server reply can't add private lines to a known failure", () => {
  const message =
    "The server had a problem. MARKED\nhttps://example.com/MARKED";
  const lines = details(message, { ...device, onLine: true }, at);
  assert.strictEqual(lines?.split("\n").length, 7);
  assert.ok(lines?.endsWith("Network: online"));
  assert.ok(!lines?.includes("MARKED"));
});

test("the helper depends on who can fix the problem", () => {
  for (const [message, recipient] of [
    [
      "The database isn't responding. Trying again…",
      "the person who runs the server",
    ],
    ["This server can't send email.", "the person who runs the server"],
    [
      "MARKED can't be reached safely. Check the address, then try again. If the tool is in your own network, the server's administrator must allow it with TOOLS_LOCAL_ADDRESSES.",
      "the person who runs the server",
    ],
    ["A connected tool needs a workspace owner.", "a workspace owner"],
    ["The run failed on its computer.", "the computer's owner"],
  ] as const) {
    assert.strictEqual(helpFor(message)?.recipient, recipient);
  }
});

test("nobody is asked to help with a missing right, or with what goes on by itself", () => {
  for (const message of [
    "Only an owner can do this.",
    "This agent is archived. Its owner can restore it.",
    "The server can't be reached. This goes up by itself once it can.",
    "The server can't be reached. This goes out by itself once it can, and never twice.",
  ])
    assert.strictEqual(helpFor(message), undefined);
});
