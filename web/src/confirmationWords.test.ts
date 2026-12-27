import { expect, test } from "vitest";
import {
  archiveAgent,
  deleteMessage,
  disconnectComputer,
  removeFolder,
  removeMember,
  resetPassword,
} from "./confirmationWords";

test("resetting a password affects every workspace", () => {
  expect(resetPassword).toContain("signs you out everywhere");
  expect(resetPassword).toContain("disconnects your computers");
  expect(resetPassword).toContain("deletes your agents' secrets");
});

test("leaving and removing someone explain whose work is affected", () => {
  for (const me of [true, false]) {
    const words = removeMember("Acme", "Bo", me, false);
    expect(words).toContain(me ? "Leave Acme?" : "Remove Bo from Acme?");
    expect(words).toContain(me ? "You lose access" : "They lose access");
    expect(words).toContain("invite links stop working");
    const whose = me ? "your" : "their";
    expect(words).toContain(`deletes ${whose} unsent uploads`);
    expect(words).toContain(`disconnects ${whose} computers`);
    expect(words).toContain(`archives ${whose} agents`);
    expect(words).toContain("stops");
    expect(words).toContain("Open tickets stay assigned");
    expect(words.includes("only one in a private channel")).toBe(me);
    expect(words).not.toContain("Connected tools"); // members enter no keys there
  }
});

test("taking back a folder stops work but keeps the files", () => {
  const words = removeFolder("web-app", "Mac");
  expect(words).toContain("web-app on Mac");
  expect(words).toContain("Working runs stop");
  expect(words).toContain("waiting runs still need approval");
  expect(words).toContain("files stay");
});

test("archiving stops even waiting runs", () => {
  expect(archiveAgent("Claude")).toContain("Working and waiting runs stop");
  expect(archiveAgent("Claude")).toContain("restore");
});

test("disconnecting stops work and ends folder approvals", () => {
  expect(disconnectComputer("Mac")).toContain("Runs on Mac stop");
  expect(disconnectComputer("Mac")).toContain("folder approvals end");
  expect(disconnectComputer("Mac")).toContain("stays on Mac");
  expect(disconnectComputer("Mac", "Bo")).toContain("Bo");
});

test("deleting a message also deletes its files and reactions", () => {
  expect(deleteMessage).toContain("its files and reactions");
  expect(deleteMessage).toContain("can't undo");
});

test("deleting a message tells everyone what stays", () => {
  expect(deleteMessage).toContain("for everyone");
  expect(deleteMessage).toContain("Replies stay");
});
