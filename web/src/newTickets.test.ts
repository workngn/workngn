import { expect, test, vi } from "vitest";
import { columnForm, createNewTickets } from "./newTickets";
import type { Draft, Ticket, TicketResult } from "./tickets";

/** A server that answers only when the test says so. */
function setup() {
  const answers: ((result: TicketResult) => void)[] = [];
  const sent: Draft[] = [];
  const forms = createNewTickets((_, draft) => {
    sent.push(draft);
    return new Promise((done) => {
      answers.push(done);
    });
  });
  const type = (title: string, description = "") => {
    forms.edit("p", "title", title);
    forms.edit("p", "description", description);
  };
  return { forms, sent, answers, type, form: () => forms.read("p") };
}

const saved = ({ id, title, description }: Draft): TicketResult => ({
  ok: true,
  ticket: {
    id,
    projectId: "p",
    number: 1,
    title: title.trim(),
    description,
    status: "todo",
    priority: "none",
    creator: { id: "a", name: "Ana" },
    createdAt: "2026-12-24T10:00:00Z",
    channelId: "c",
    threadId: "m",
    version: 1,
    descriptionVersion: 1,
    place: "nnnnnnnn",
  } satisfies Ticket,
});
const lost: TicketResult = { ok: false, message: "Lost." };

test("a created ticket leaves an empty form with a new ID", async () => {
  const { forms, sent, answers, type, form } = setup();
  type(" Login ", "text");
  const done = forms.send("p");
  expect(form().busy).toBe(true);
  expect(await forms.send("p")).toBeUndefined(); // too fast
  expect(sent).toHaveLength(1);
  answers[0]?.(saved(sent[0] as Draft));
  expect((await done)?.title).toBe("Login");
  expect(form()).toMatchObject({
    draft: { title: "", description: "" },
    busy: false,
    created: { older: false },
  });
  expect(form().draft.id).not.toBe(sent[0]?.id);
  forms.seen("p");
  expect(form().created).toBeUndefined();
});

test("a retry keeps the ID, and a ticket with older text is reported", async () => {
  const { forms, sent, answers, type, form } = setup();
  type("Login");
  const first = forms.send("p");
  answers[0]?.(lost);
  await first;
  expect(form()).toMatchObject({ busy: false, problems: { other: "Lost." } });

  type("Login fails");
  const second = forms.send("p");
  expect(form().problems).toEqual({});
  expect(sent[1]?.id).toBe(sent[0]?.id);
  answers[1]?.(saved(sent[0] as Draft)); // the first try did work
  expect(await second).toBeUndefined();
  expect(form().draft.title).toBe("Login fails");
  expect(form().draft.id).not.toBe(sent[0]?.id);

  // The warning stays while they type, until they create again.
  type("Login fails!");
  expect(form().created).toMatchObject({ older: true });
  forms.send("p");
  expect(form().created).toBeUndefined();
});

test("text that is too long isn't sent, and emoji count as one", async () => {
  const { forms, sent, type, form } = setup();
  type("😀".repeat(201), "x".repeat(10_001));
  await forms.send("p");
  expect(sent).toHaveLength(0);
  expect(form().problems).toEqual({
    title: "That's 201 characters. A title can have 200.",
    description: "That's 10,001 characters. A description can have 10,000.",
  });
  forms.edit("p", "title", "ok");
  expect(form().problems.title).toBeUndefined();
  expect(form().problems.description).toBeDefined();
  type(` ${"😀".repeat(200)} `, `\n${"x".repeat(10_000)}\n`);
  forms.send("p");
  expect(sent).toHaveLength(1);
});

test("every project has its own form, and only changes are told", () => {
  const { forms, form } = setup();
  const listener = vi.fn();
  const stop = forms.subscribe(listener);
  expect(form()).toBe(form());
  expect(listener).not.toHaveBeenCalled();
  forms.edit("q", "title", "Other");
  expect(form().draft.title).toBe("");
  expect(listener).toHaveBeenCalledTimes(1);
  stop();
  forms.edit("q", "title", "Again");
  expect(listener).toHaveBeenCalledTimes(1);
});

test("each column of the board has its own form", async () => {
  const create = vi.fn(async (_: string, draft: Draft) => saved(draft));
  const forms = createNewTickets(create);
  const inReview = columnForm("p", "in_review");
  forms.edit("p", "title", "Later");
  forms.edit(inReview, "title", "Now");
  await forms.send(inReview);
  expect(create.mock.calls[0]).toMatchObject([
    "p",
    { title: "Now", status: "in_review" },
  ]);
  expect(forms.drafts()).toEqual(["Later"]);
  await forms.send("p");
  expect(create.mock.calls[1]?.[0]).toBe("p");
  expect(create.mock.calls[1]?.[1]).not.toHaveProperty("status");
});

test("both lengths follow the draft before sending", () => {
  const { type, form } = setup();
  type("🙂".repeat(201), "x".repeat(10_001));
  expect(form().problems.title).toContain("201");
  expect(form().problems.description).toContain("10,001");
  type("🙂".repeat(200), "x".repeat(10_000));
  expect(form().problems).toEqual({});
});

test("a retry sends all choices together and clears them after success", async () => {
  const { forms, sent, answers, type, form } = setup();
  type("Login");
  forms.choose("p", {
    assigneeId: "b",
    priority: "urgent",
    labelIds: ["bug", "slow"],
  });
  const first = forms.send("p");
  answers[0]?.(lost);
  await first;
  const second = forms.send("p");
  expect(sent[1]).toEqual(sent[0]);
  expect(sent[1]).toMatchObject({
    title: "Login",
    assigneeId: "b",
    priority: "urgent",
    labelIds: ["bug", "slow"],
  });
  const result = saved(sent[0] as Draft);
  if (!result.ok) throw new Error("Expected a ticket");
  answers[1]?.({
    ok: true,
    ticket: {
      ...result.ticket,
      assignee: { kind: "person", id: "b", name: "Bo" },
      priority: "urgent",
      labelIds: ["slow", "bug"],
    },
  });
  expect(await second).toBeDefined();
  expect(form().draft).toEqual({
    id: expect.any(String),
    title: "",
    description: "",
  });
});

test("choices made while saving stay with the title", async () => {
  const { forms, sent, answers, type, form } = setup();
  type("Login");
  const done = forms.send("p");
  forms.choose("p", { priority: "urgent" });
  answers[0]?.(saved(sent[0] as Draft));
  expect(await done).toBeUndefined();
  expect(form().draft).toMatchObject({ title: "Login", priority: "urgent" });
  expect(form().created?.older).toBe(true);
});
