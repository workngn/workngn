import { expect, test } from "vitest";
import { newsOf } from "./menuFacts";

const quiet = { unread: false, waiting: 0 };
const inbox = { unread: false, waiting: 50 };
const unread = { unread: true, waiting: 0 };

test("the menu says the number of the inbox, however many channels are new", () => {
  expect(newsOf([inbox, unread, unread, quiet])).toEqual({
    waiting: 50,
    unread: true,
  });
});

test("new messages that nobody has to answer are no number", () => {
  expect(newsOf([quiet, unread])).toEqual({ waiting: 0, unread: true });
  expect(newsOf([quiet])).toEqual({ waiting: 0, unread: false });
});
