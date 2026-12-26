import { createElement } from "react";
import { expect, test } from "vitest";
import { ComputersPage } from "./ComputersPage";
import type { Live } from "./live";
import { answers, computer, draw, failure, workspace } from "./pageRender";

function show(result?: unknown, accountId = "cy", owner = false) {
  answers(result);
  return draw(
    createElement(ComputersPage, {
      base: "/w",
      workspace: { ...workspace, role: owner ? "owner" : "member" },
      accountId,
      live: {} as Live,
      onSessionEnded: () => {},
    }),
  );
}

const list = { ok: true, computers: [computer] };

test("a slow list is neither empty nor a failure", () => {
  const html = show();
  expect(html).toContain(">Computers<");
  expect(html).toContain('role="status"');
  expect(html).not.toContain("No computers yet");
  expect(html).not.toContain("Connect a computer");
});

test("a failed list still lets a member connect a computer", () => {
  const html = show(failure);
  expect(html).toContain("The computers can't be shown");
  expect(html).toContain("Server unavailable. This page keeps trying.");
  expect(html).toContain("Connect a computer");
});

test("an empty workspace offers one way to connect", () => {
  const html = show({ ok: true, computers: [] });
  expect(html).toContain("No computers yet");
  expect(html.match(/Connect a computer/g)).toHaveLength(1);
});

test("only the computer owner can check it again", () => {
  const mine = show(list, "bo");
  expect(mine).toContain("Bo (you), Linux");
  expect(mine).toContain("Check again");
  expect(mine).toContain("Disconnect");
  const member = show(list);
  expect(member).toContain("Online");
  expect(member).not.toContain("Disconnect");
  expect(member).not.toContain("Check again");
  const owner = show(list, "cy", true);
  expect(owner).toContain("Disconnect");
  expect(owner).not.toContain("Check again");
});

test("even an owner cannot disconnect an old computer again", () => {
  const old = {
    ...computer,
    id: "old",
    name: "Laptop",
    status: "disconnected",
  };
  const html = show({ ok: true, computers: [old, computer] }, "bo", true);
  expect(html).toContain("Laptop");
  expect(html).toContain("Disconnected");
  expect(html).toContain("Desk");
  expect(html.match(/Disconnect</g)).toHaveLength(1);
  expect(html.match(/Check again/g)).toHaveLength(1);
});
