import { expect, test } from "vitest";
import { createTicketEdits, hasOtherTitle, inConflict } from "./ticketEdits";
import type { Ticket, TicketChanges, TicketResult } from "./tickets";
import { createUnsaved } from "./unsaved";

const ticket: Ticket = {
  id: "t",
  projectId: "p",
  number: 1,
  title: "Login fails",
  description: "Old",
  status: "todo",
  priority: "none",
  creator: { id: "a", name: "Ana" },
  createdAt: "2026-12-24T10:00:00Z",
  channelId: "c",
  threadId: "m",
  version: 5,
  descriptionVersion: 2,
  place: "nnnnnnnn",
};
const newer: Ticket = {
  ...ticket,
  description: "Ana's",
  version: 6,
  descriptionVersion: 3,
};

/** A server that answers only when the test says so. */
function setup() {
  const answers: ((result: TicketResult) => void)[] = [];
  const sent: TicketChanges[] = [];
  const change = (_: string, changes: TicketChanges) => {
    sent.push(changes);
    return new Promise<TicketResult>((done) => {
      answers.push(done);
    });
  };
  const edits = createTicketEdits(change);
  return { edits, sent, answers, change, edit: () => edits.read("t") };
}

test("only the changed text is sent, and then nothing is unsaved", async () => {
  const { edits, sent, answers, edit } = setup();
  expect(edits.isEmpty()).toBe(true);
  edits.type(ticket, "title", "Login is slow");
  expect(edits.drafts()).toEqual(["Login is slow"]);
  const done = edits.save("t");
  expect(edit().busy).toBe(true);
  expect(await edits.save("t")).toBeUndefined(); // too fast
  expect(sent).toEqual([{ title: "Login is slow", titleFrom: "Login fails" }]);
  const saved = { ...ticket, title: "Login is slow", version: 6 };
  answers[0]?.({ ok: true, ticket: saved });
  expect(await done).toEqual(saved);
  expect(edits.isEmpty()).toBe(true);
  expect(edit()).toMatchObject({ busy: false, problems: {} });

  edits.type(ticket, "description", "New");
  edits.save("t");
  expect(sent[1]).toEqual({ description: "New", descriptionVersion: 2 });
});

test("typing the saved text again leaves nothing to save", async () => {
  const { edits, sent, edit } = setup();
  edits.type(ticket, "title", "x");
  edits.type(ticket, "title", "Login fails");
  edits.type(ticket, "description", "");
  expect(edit().description).toBe(""); // an empty description is a change
  edits.type(ticket, "description", "Old");
  expect(edits.isEmpty()).toBe(true);
  expect(await edits.save("t")).toBeUndefined();
  expect(sent).toEqual([]);
});

test("a description knows which version it started from", () => {
  const { edits, sent, edit } = setup();
  edits.type(ticket, "description", "Bo's");
  expect(inConflict(edit(), ticket)).toBe(false);
  expect(inConflict(edit(), newer)).toBe(true);
  edits.type(newer, "description", "Bo's text"); // typing on doesn't hide it
  expect(inConflict(edit(), newer)).toBe(true);
  edits.save("t");
  expect(sent[0]).toMatchObject({ descriptionVersion: 2 }); // so the server refuses it
});

test("Bo decides what happens to two versions", async () => {
  const { edits, sent, answers, edit } = setup();
  edits.type(ticket, "title", "Title");
  edits.type(ticket, "description", "Bo's");
  const refused = edits.save("t");
  answers[0]?.({ ok: false, message: "Someone else changed it." });
  expect(await refused).toBeUndefined();
  expect(edit().problems.other).toBe("Someone else changed it.");

  edits.keepMine(newer);
  expect(inConflict(edit(), newer)).toBe(false);
  expect(edit().problems).toEqual({});
  edits.save("t");
  expect(sent[1]).toEqual({
    title: "Title",
    titleFrom: "Login fails",
    description: "Bo's",
    descriptionVersion: 3,
  });

  const other = setup();
  other.edits.type(ticket, "title", "Title");
  other.edits.type(ticket, "description", "Bo's");
  other.edits.takeTheirs("t");
  expect(other.edit()).toMatchObject({ title: "Title" }); // that one stays
  expect(other.edit().description).toBeUndefined();
});

test("the same text twice is no conflict", () => {
  const { edits, edit } = setup();
  edits.type(ticket, "description", "Ana's\n");
  expect(inConflict(edit(), newer)).toBe(false); // it was saved, but the answer got lost
});

test("what is typed during a save stays, on top of the saved text", async () => {
  const { edits, answers, edit } = setup();
  edits.type(ticket, "title", "New title");
  edits.type(ticket, "description", "One");
  const done = edits.save("t");
  edits.type(ticket, "description", "One and two");
  edits.type(ticket, "title", "Login fails"); // a save is about to replace this
  const saved = {
    ...newer,
    title: "New title",
    description: "One",
  };
  expect(inConflict(edit(), saved)).toBe(false); // their own save, seen early
  answers[0]?.({ ok: true, ticket: saved });
  await done;
  expect(edit()).toMatchObject({
    title: "Login fails",
    description: "One and two",
  });
  expect(inConflict(edit(), saved)).toBe(false);
});

test("saving a title doesn't hide a description that Ana hasn't seen", async () => {
  const { edits, sent, answers, edit } = setup();
  edits.type(ticket, "title", "New title");
  const done = edits.save("t");
  edits.type(ticket, "description", "Ana's");
  const saved = { ...newer, title: "New title", description: "Bo's" };
  answers[0]?.({ ok: true, ticket: saved });
  await done;
  expect(inConflict(edit(), saved)).toBe(true);
  edits.save("t");
  expect(sent[1]).toMatchObject({ descriptionVersion: 2 }); // so the server refuses it
});

test("a text that is too long is refused before it's sent", async () => {
  const { edits, sent, edit } = setup();
  edits.type(ticket, "title", "x".repeat(201));
  edits.type(ticket, "description", "x".repeat(10_001));
  await edits.save("t");
  expect(sent).toEqual([]);
  expect(edit().problems.title).toContain("201");
  expect(edit().problems.description).toContain("10,001");
  edits.type(ticket, "title", "x");
  expect(edit().problems.title).toBeUndefined();
});

test("throwing the changes away also ends a problem", async () => {
  const { edits, answers, edit } = setup();
  edits.type(ticket, "title", "x");
  const done = edits.save("t");
  answers[0]?.({ ok: false, message: "Lost." });
  await done;
  edits.discard("t");
  expect(edits.isEmpty()).toBe(true);
  expect(edit().problems).toEqual({});
});

test("a changed ticket waits for its writer", () => {
  const { change } = setup();
  const own = createUnsaved().of("bo");
  own.arrive();
  own.ticketEdits("w", change).type(ticket, "description", "Bo's");
  expect(own.isEmpty()).toBe(false);
  own.leave([{ label: "Description", text: "Bo's" }]);
  expect(own.typed()).toEqual([]); // it's kept once
  own.ticketEdits("w", change).discard("t");
  expect(own.isEmpty()).toBe(true);
});

test("Bo decides between two titles", async () => {
  const { edits, sent, answers, edit } = setup();
  const renamed = { ...ticket, title: "Login is slow", version: 6 };
  edits.type(ticket, "title", "Login is broken");
  expect(hasOtherTitle(edit(), ticket)).toBe(false);
  expect(hasOtherTitle(edit(), renamed)).toBe(true);
  edits.type(renamed, "title", "Login is broken!"); // typing on isn't deciding
  expect(hasOtherTitle(edit(), renamed)).toBe(true);
  edits.keepMyTitle(renamed);
  expect(hasOtherTitle(edit(), renamed)).toBe(false);
  const done = edits.save("t");
  expect(sent).toEqual([
    { title: "Login is broken!", titleFrom: "Login is slow" },
  ]);
  edits.type(ticket, "title", "Login is broken!!"); // during the save
  answers[0]?.({
    ok: true,
    ticket: { ...ticket, title: "Login is broken!", version: 7 },
  });
  await done;
  expect(edit()).toMatchObject({
    title: "Login is broken!!",
    titleFrom: "Login is broken!",
  });
  edits.takeTheirTitle("t");
  expect(edits.isEmpty()).toBe(true);
});

test("editing shows both lengths before saving", () => {
  const { edits, edit } = setup();
  edits.type(ticket, "title", "a".repeat(201));
  edits.type(ticket, "description", "b".repeat(10_001));
  expect(edit().problems.title).toContain("201");
  expect(edit().problems.description).toContain("10,001");
});
