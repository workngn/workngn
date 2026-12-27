import { expect, test } from "vitest";
import { memory } from "./pretendStorage";
import { createRemembered, type Owner } from "./remembered";

test("only Cem finds the old tab, until the page learns Cem left", () => {
  const lasting = memory();
  const tab = memory();
  const reload = () =>
    createRemembered(
      () => lasting,
      () => tab,
    );
  const cem = { accountId: "first", workspaceId: "acme" };
  const next = { ...cem, accountId: "second" };
  const before = reload();
  const page = before.savePage(cem, "filter");
  const reading = { read: [1], open: [2], offset: 12 };
  const path = "/w/acme/tickets";
  before.saveUnsent(cem, "message");
  before.saveUnsent(cem, "comment", "tickets");
  before.saveUnsent(cem, "answer", "runs");
  before.savePlace(cem, path);
  before.saveReading(cem, "run", reading);
  before.saveList("places", cem, ["general"]);
  before.saveList("told", cem, ["notice"]);
  before.saveList("folded", cem, ["projects"]);
  const cached = (owner: Owner) =>
    before.seen.of(owner).place<string>("ticket", () => ["general"]);
  cached(cem).keep("old title");
  expect(cached(cem).find()?.value).toBe("old title");
  expect(cached(next).find()).toBeUndefined();
  const back = reload();
  expect(
    back.seen
      .of(cem)
      .place("ticket", () => ["general"])
      .find(),
  ).toBeUndefined();
  function found(owner: Owner) {
    return [
      back.unsent(owner),
      back.unsent(owner, "tickets"),
      back.unsent(owner, "runs"),
      back.page(owner, page),
      back.lastPlace(owner)?.to,
      back.reading(owner, "run"),
      back.list("places", owner),
      back.list("told", owner),
      back.list("folded", owner),
    ];
  }
  const empty = [null, null, null, null, undefined, null, [], [], []];
  expect(found(next)).toEqual(empty);
  expect(found(cem)).toEqual([
    "message",
    "comment",
    "answer",
    "filter",
    path,
    reading,
    ["general"],
    ["notice"],
    ["projects"],
  ]);
  back.saveUnsent(next, "new text");
  back.forget(
    ({ accountId, workspaceId }) =>
      accountId === cem.accountId && workspaceId === cem.workspaceId,
  );
  expect(found(cem)).toEqual(empty);
  expect(reload().unsent(next)).toBe("new text");
});
