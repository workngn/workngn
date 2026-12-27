import { expect, test, vi } from "vitest";
import type { NewMessage } from "./messages";
import type { Ticket, TicketResult } from "./tickets";
import { createUnsaved, markSaved, onLateSave, typedIn } from "./unsaved";

const place = { channelId: "general" };
const never = () => new Promise<never>(() => {});
const draft = (text: string) => ({ text, alsoInChannel: false });

test("drafts and unsent messages wait for the person to come back", () => {
  const unsaved = createUnsaved();
  const bo = unsaved.of("bo");
  bo.arrive();
  expect(bo.isEmpty()).toBe(true);
  bo.outbox("acme", never).keepDraft(place, draft("half a thought"));
  bo.leave([]);
  expect(bo.isEmpty()).toBe(false);
  const again = unsaved.of("bo").outbox("acme", never);
  expect(again.draft(place)?.text).toBe("half a thought");
});

test("what is typed in a form counts while its page is open", () => {
  const unsaved = createUnsaved();
  const bo = unsaved.of("bo");
  let fields = [{ label: "Name", text: "Plan" }];
  bo.arrive(() => fields);
  expect(bo.isEmpty()).toBe(false);
  expect(unsaved.isEmpty()).toBe(false);
  fields = [];
  expect(unsaved.isEmpty()).toBe(true);
  fields = [{ label: "Name", text: "Plan" }];
  bo.leave([]);
  expect(unsaved.isEmpty()).toBe(true);
});

test("the tab has something unsaved if anyone left something in it", () => {
  const unsaved = createUnsaved();
  expect(unsaved.isEmpty()).toBe(true);
  unsaved.of("bo").leave([{ label: "Name", text: "Plan" }]);
  unsaved.of("cy").arrive();
  expect(unsaved.isEmpty()).toBe(false);
  unsaved.forget("bo");
  expect(unsaved.isEmpty()).toBe(true);
});

test("nobody gets what someone else wrote", () => {
  const unsaved = createUnsaved();
  unsaved.of("bo").outbox("acme", never).keepDraft(place, draft("secret"));
  unsaved.of("bo").leave([{ label: "Name", text: "Secret plan" }]);
  const cy = unsaved.of("cy");
  expect(cy.outbox("acme", never).drafts()).toEqual([]);
  expect(cy.typed()).toEqual([]);
  expect(cy.isEmpty()).toBe(true);
});

test("a ticket that someone typed waits for them too, and only for them", async () => {
  const unsaved = createUnsaved();
  const bo = unsaved.of("bo");
  bo.arrive();
  const create = async () => ({ ok: false, message: "Lost." }) as const;
  bo.newTickets("acme", create).edit("app", "title", "Paying fails");
  bo.leave([{ label: "Title", text: "Paying fails" }]);
  expect(bo.typed()).toEqual([]); // the form still has it, so it isn't shown twice
  expect(bo.isEmpty()).toBe(false);
  const cy = unsaved.of("cy");
  expect(cy.newTickets("acme", create).read("app").draft.title).toBe("");
  expect(cy.isEmpty()).toBe(true);
  const again = bo.newTickets("acme", create);
  expect(again.read("app").draft.title).toBe("Paying fails");
  again.edit("app", "title", " ");
  expect(bo.isEmpty()).toBe(true);
});

test("nothing is sent while the person is away", async () => {
  const bo = createUnsaved().of("bo");
  const send = vi.fn((_message: NewMessage) => never());
  const outbox = bo.outbox("acme", send);
  bo.arrive();
  bo.leave([]);
  outbox.add(place, "too late");
  await new Promise((next) => setTimeout(next));
  expect(send).not.toHaveBeenCalled();
  expect(bo.isEmpty()).toBe(false);
});

test("a sent message isn't unsaved any more", async () => {
  const bo = createUnsaved().of("bo");
  bo.arrive();
  const outbox = bo.outbox("acme", async ({ id, text }) => ({
    ok: true,
    message: {
      id,
      number: 1,
      text,
      sentAt: "",
      author: { id: "bo", name: "Bo" },
    },
  }));
  outbox.add(place, "hello");
  expect(bo.isEmpty()).toBe(false);
  await new Promise((next) => setTimeout(next));
  expect(bo.isEmpty()).toBe(true);
});

test("someone who chooses to leave takes everything with them", () => {
  const unsaved = createUnsaved();
  unsaved.of("bo").outbox("acme", never).keepDraft(place, draft("private"));
  unsaved.forget("bo");
  expect(unsaved.of("bo").isEmpty()).toBe(true);
});

test("texts from forms are kept until they are discarded", () => {
  const bo = createUnsaved().of("bo");
  const name = { label: "Name", text: "Design" };
  const edit = { label: "Edit message", text: "Lunch at 1?" };
  bo.leave([name]);
  bo.leave([]); // the page can close twice
  bo.leave([edit]);
  expect(bo.typed()).toEqual([name, edit]);
  bo.discardTyped();
  expect(bo.isEmpty()).toBe(true);
});

test("a draft isn't kept a second time as a text from a form", () => {
  const bo = createUnsaved().of("bo");
  bo.outbox("acme", never).keepDraft(place, draft("hello"));
  bo.leave([{ label: "Message #general", text: "hello" }]);
  expect(bo.typed()).toEqual([]);
});

const textField = {
  isConnected: true,
  type: "text",
  value: "New name",
  defaultValue: "Old name",
  name: "Name",
};

test("only a text that someone changed, and may be read, counts as typed", () => {
  const field = (change: object) => ({ ...textField, ...change });
  const read = (change: object) =>
    typedIn([field(change)], (one) => one.name).map((one) => one.text);
  expect(read({})).toEqual(["New name"]);
  expect(read({ type: "textarea" })).toEqual(["New name"]);
  expect(read({ value: "Old name" })).toEqual([]); // it's saved
  expect(read({ value: "  " })).toEqual([]);
  expect(read({ isConnected: false })).toEqual([]); // its form is gone
  expect(read({ type: "password" })).toEqual([]);
  expect(read({ type: "checkbox" })).toEqual([]);
});

test("a text that turns out to be saved isn't kept", () => {
  const field = { ...textField, name: "name", value: "Design" };
  const other = { ...textField, name: "hint", value: "typed later" };
  const bo = createUnsaved().of("bo");
  bo.leave(typedIn([field, other], (one) => one.name));
  const heard = vi.fn();
  const stop = onLateSave(heard);
  const sent = new FormData();
  sent.set("name", "Design");
  sent.set("hint", "as it was sent");
  markSaved([field, other], sent);
  expect(bo.typed().map((one) => one.text)).toEqual(["typed later"]);
  expect(heard).toHaveBeenCalledTimes(1);
  stop();
  markSaved([field], sent);
  expect(heard).toHaveBeenCalledTimes(1);
});

test("a changed project waits for its writer, and only for them", () => {
  const unsaved = createUnsaved();
  const bo = unsaved.of("bo");
  bo.projectChanges("a").edit("web", { name: "Website" });
  bo.leave([]);
  expect(bo.isEmpty()).toBe(false);
  expect(unsaved.of("ana").projectChanges("a").read("web")).toEqual({});
  expect(unsaved.of("bo").projectChanges("a").read("web")).toEqual({
    name: "Website",
  });
  bo.projectChanges("a").edit("web", { name: undefined });
  expect(bo.isEmpty()).toBe(true);
});

test("a ticket that is saved after its writer left is no longer unsent", async () => {
  const bo = createUnsaved().of("bo");
  bo.arrive();
  let answer = (_: TicketResult) => {};
  const forms = bo.newTickets(
    "acme",
    () => new Promise((done) => (answer = done)),
  );
  forms.edit("web", "title", "Paying fails");
  const heard = vi.fn(() => bo.isEmpty());
  const stop = onLateSave(heard);
  const sending = forms.send("web");
  expect(heard).not.toHaveBeenCalled(); // the writer is still here
  bo.leave([]);
  const { id } = forms.read("web").draft;
  answer({
    ok: true,
    ticket: { id, title: "Paying fails", description: "" } as Ticket,
  });
  await sending;
  expect(heard).toHaveLastReturnedWith(true);
  stop();
});

test("signing out stops uploads and drops what waits", () => {
  const unsaved = createUnsaved();
  const bo = unsaved.of("bo");
  bo.arrive();
  const stop = vi.fn();
  const remove = vi.fn();
  const files = {
    upload: () => ({ answer: never(), stop }),
    remove,
    isThere: never,
  };
  const { uploads } = bo.outbox("acme", never, files);
  expect(unsaved.isEmpty()).toBe(true);
  uploads?.add(place, [new File(["a"], "a.txt")]);
  expect(unsaved.isEmpty()).toBe(false);
  unsaved.forget("bo");
  expect(stop).toHaveBeenCalled();
  expect(uploads?.waiting(place)).toEqual([]);
  expect(remove).not.toHaveBeenCalled(); // nobody is signed in to ask for it
});

test("a part that breaks loses no text that was typed in it", () => {
  const bo = createUnsaved().of("bo");
  let gone = false;
  const isGone = () => gone;
  bo.arrive(() => [
    { label: "Edit message", text: "Better words", isGone },
    { label: "Message #general", text: "half a thought", isGone },
    { label: "Search messages", text: "plan", isGone: () => false },
  ]);
  bo.outbox("acme", never).keepDraft(place, draft("half a thought"));
  const keep = bo.beforeBreak();
  gone = true;
  keep();
  // The draft comes back by itself, and the search field is still there.
  expect(bo.typed().map((one) => one.text)).toEqual(["Better words"]);
});

test("whole and line comments wait in their run until sent, cancelled or signed out", () => {
  const unsaved = createUnsaved();
  const bo = unsaved.of("bo");
  const drafts = bo.runTexts("acme", "run", "comments");
  drafts.set("whole", "Looks good");
  drafts.set("1 new 2", "Try twice");
  bo.leave([{ label: "Comment", text: "Try twice" }]);
  expect(bo.typed()).toEqual([]);
  expect(bo.isEmpty()).toBe(false);
  expect(bo.runTexts("other", "run", "comments").all()).toEqual([]);
  expect(bo.runTexts("acme", "another", "comments").all()).toEqual([]);
  expect(unsaved.of("cy").runTexts("acme", "run", "comments").all()).toEqual(
    [],
  );

  const again = unsaved.of("bo").runTexts("acme", "run", "comments");
  expect(again.get("whole")).toBe("Looks good");
  expect(again.get("1 new 2")).toBe("Try twice");
  again.delete("whole");
  again.delete("1 new 2");
  expect(bo.isEmpty()).toBe(true);
  again.set("whole", "One more thing");
  unsaved.forget("bo");
  expect(unsaved.of("bo").runTexts("acme", "run", "comments").all()).toEqual(
    [],
  );
});

test("an edit counts after leaving the channel and goes with its workspace or account", () => {
  const unsaved = createUnsaved();
  const bo = unsaved.of("bo");
  const outbox = bo.outbox("w", never);
  const original = {
    id: "m",
    number: 1,
    author: { id: "bo", name: "Bo" },
    text: "Hi",
    sentAt: "2027-01-02T09:12:00Z",
  };
  const edit = { place, original, seen: "Hi", text: "Bye", names: [] };
  outbox.keepEdit(edit);
  expect(bo.isEmpty()).toBe(false);
  bo.storeOnly(new Set());
  expect(outbox.edits()).toEqual([]);
  bo.storeOnly(new Set(["w"]));
  outbox.keepEdit(edit);
  unsaved.forget("bo");
  expect(unsaved.of("bo").outbox("w", never).edits()).toEqual([]);
});

test("the text to copy after a session ends belongs only to the open edit", () => {
  const bo = createUnsaved().of("bo");
  const outbox = bo.outbox("w", never);
  const original = {
    id: "m",
    number: 1,
    author: { id: "bo", name: "Bo" },
    text: "Hi",
    sentAt: "2027-01-02T09:12:00Z",
  };
  const edit = { place, original, seen: "Hi", text: "Bye", names: [] };
  outbox.keepEdit(edit);
  const thread = { ...place, threadId: "m" };
  outbox.keepEdit({ ...edit, place: thread });
  bo.leave(
    typedIn(
      [{ ...textField, value: "Bye", dataset: { edit: "general/m" } }],
      () => "Edit message",
    ),
  );
  expect(bo.typed().map((one) => one.text)).toEqual(["Bye"]);
  expect(outbox.edit(place, "m")).toBeUndefined();
  expect(outbox.edit(thread, "m")).toBeDefined();
});

test("settings drafts belong to one person and workspace until sign-out", () => {
  const unsaved = createUnsaved();
  const ana = unsaved.of("ana");
  const forms = ana.settings("acme");
  forms.rename.edit({ name: "Shop", from: "Acme" });
  forms.welcome.edit("Start in general");
  forms.tool.edit({ name: "Reports", address: "https://example.com/mcp" });
  expect(ana.canReload()).toBe(false);
  expect(unsaved.isEmpty()).toBe(false);
  const back = unsaved.of("ana").settings("acme");
  expect(back.rename.read()).toEqual({ name: "Shop", from: "Acme" });
  expect(back.welcome.read()).toBe("Start in general");
  expect(back.tool.read()).toEqual({
    name: "Reports",
    address: "https://example.com/mcp",
  });
  expect(ana.settings("other").isEmpty()).toBe(true);
  expect(unsaved.of("bo").settings("acme").isEmpty()).toBe(true);
  unsaved.forget("ana");
  expect(unsaved.of("ana").settings("acme").isEmpty()).toBe(true);
});

test("a late save leaves newer settings alone, and leaving drops them", () => {
  const ana = createUnsaved().of("ana");
  const { welcome } = ana.settings("acme");
  welcome.edit("First");
  welcome.edit("Second");
  welcome.saved("First");
  expect(welcome.read()).toBe("Second");
  welcome.saved("Second");
  expect(ana.canReload()).toBe(true);
  welcome.edit("Third");
  ana.storeOnly(new Set());
  expect(ana.settings("acme").isEmpty()).toBe(true);
});

test("an older tool reply cannot clear new edits or keep them after a role change", () => {
  const ana = createUnsaved().of("ana");
  const forms = ana.settings("acme");
  const first = { name: "Reports", address: "https://example.com/mcp" };
  forms.tool.edit(first);
  const next = { ...first, name: "Stats" };
  forms.tool.edit(next);
  forms.tool.saved(first);
  expect(forms.tool.read()).toBe(next);
  ana.storeOnly(new Set(["acme"]), new Set());
  expect(ana.settings("acme").isEmpty()).toBe(true);
  expect(ana.canReload()).toBe(true);
});
