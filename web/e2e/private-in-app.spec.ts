import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { main, ways } from "./ticketing";

async function startApp({ page, heading }: Person) {
  await page.setViewportSize({ width: 1200, height: 800 });
  await page.addInitScript(() => {
    Object.assign(window, {
      __TAURI_INTERNALS__: {
        invoke: async (request: string) =>
          request === "about" ? { connected: true } : null,
      },
    });
  });
  await page.reload();
  await expect(heading("# general")).toBeVisible();
}

const allChannels = (person: Person) =>
  ways(person, "Channels").getByRole("link", { name: "All channels" });
const plans = (person: Person) =>
  ways(person, "Channels").getByRole("link", { name: /^# plans\b/ });
const direct = (person: Person, name: RegExp) =>
  ways(person, "Direct messages").getByRole("link", { name });
const people = ({ page }: Person) =>
  page.getByRole("complementary", { name: "People in #plans" });
const box = ({ page }: Person) =>
  page.getByRole("textbox", { name: "Message #plans" });

/** Everything that the server tells this browser, also what no page shows. */
function listen(person: Person) {
  const { page } = person;
  const heard: string[] = [];
  const live: string[] = [];
  const reading: Promise<unknown>[] = [];
  page.on("response", (response) => {
    if (!new URL(response.url()).pathname.startsWith("/api/")) return;
    const read = response.text().then((text) => heard.push(text));
    reading.push(read.catch(() => {})); // the page left before it came
  });
  page.on("websocket", (socket) =>
    socket.on("framereceived", ({ payload }) => live.push(String(payload))),
  );
  return {
    /** The person writes in #general. Updates come in order, so all earlier ones are there then. */
    async until(text: string) {
      await page.getByRole("link", { name: /^# general/ }).click();
      await expect(person.heading("# general")).toBeVisible();
      await person.say(text);
      await expect.poll(() => live.join("\n")).toContain(text);
      await Promise.all(reading);
      return [...heard, ...live].join("\n");
    },
  };
}

async function inPlans(person: Person) {
  await expect(person.heading("# plans Private")).toBeVisible();
  await expect(plans(person)).toHaveAccessibleName(/Private/);
  await expect(plans(person)).toHaveAttribute("aria-current", "page");
}

async function createPlans(ana: Person) {
  const { page, button } = ana;
  await allChannels(ana).press("Enter");
  await expect(ana.heading("All channels")).toBeVisible();
  await button("Create channel").press("Enter");
  await expect(ana.heading("Create a channel")).toBeVisible();
  await page.getByLabel("Name", { exact: true }).fill("plans");
  // Type the first letter of "Only you ..." in the system dropdown.
  const who = page.getByLabel("Who can see it");
  await who.press("o");
  await expect(who).toHaveValue("private");
  await expect(who).toHaveAccessibleDescription(/It can never become public/);
  await button("Create channel").dblclick();
  await inPlans(ana);
  await expect(plans(ana)).toHaveCount(1);
  await expect(main(ana)).toContainText(
    "Only you are in this channel. Nobody else can read it until you add them.",
  );
  await page.getByRole("link", { name: "Add people" }).press("Enter");
  const panel = people(ana);
  await expect(panel.getByRole("heading", { name: "1 person" })).toBeFocused();
  const choice = panel.getByLabel("Add someone from the workspace");
  await expect(choice).toHaveAccessibleDescription(
    "They can read the earlier messages too.",
  );
  await choice.focus();
  await page.keyboard.type("bo");
  await expect(choice.locator("option:checked")).toHaveText("Bo");
}

test("Ana and Bo plan in a private channel and talk separately in the app", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const outside = listen(bo);
  await Promise.all([startApp(ana), startApp(bo)]);
  await bo.page.getByRole("link", { name: "My work" }).click();
  await expect(bo.heading("My work")).toBeVisible();
  const documentBefore = await bo.page.evaluateHandle(() => document);

  let created = 0;
  let added = 0;
  ana.page.on("request", (request) => {
    const path = new URL(request.url()).pathname;
    if (request.method() === "POST" && path.endsWith("/channels")) created++;
    if (
      request.method() === "PUT" &&
      /\/channels\/[^/]+\/members\/[^/]+$/.test(path)
    )
      added++;
  });
  await createPlans(ana);
  await expect(bo.heading("My work")).toBeVisible();
  await expect(plans(bo)).toHaveCount(0);
  const early = "Only for me so far.";
  await box(ana).fill(early);
  await box(ana).press("Enter");
  await ana.sees(early);
  await ana.hasSentAll();
  const heard = await outside.until("Good morning.");
  for (const secret of ["plans", early]) expect(heard).not.toContain(secret);
  await bo.page.getByRole("link", { name: "My work" }).click();
  await expect(bo.heading("My work")).toBeVisible();
  const panel = people(ana);
  const count = (name: string) => panel.getByRole("heading", { name });
  await ana.button("Add person").dblclick();
  await expect(count("2 people")).toBeVisible();
  const row = panel.getByRole("listitem").filter({ hasText: "Bo" });
  await expect(row).toHaveCount(1);
  await expect(panel.getByText("Everyone is already here.")).toBeVisible();
  await expect(ana.button("Add person")).toHaveCount(0);
  await inPlans(ana);
  await expect(plans(bo)).toHaveAccessibleName(/Private.*New/);
  await expect(bo.heading("My work")).toBeVisible();
  const samePage = await documentBefore.evaluate((old) => old === document);
  expect(samePage).toBe(true);
  await plans(bo).click();
  await inPlans(bo);
  const joined = "Ana added Bo, who can now read the earlier messages too.";
  await ana.sees(joined);
  await bo.sees(joined);
  expect({ created, added }).toEqual({ created: 1, added: 1 });
  await panel.getByRole("button", { name: "Close" }).click();
  await expect(panel).toHaveCount(0);

  const question = "Meet at ten?";
  await box(ana).fill(question);
  await box(ana).press("Enter");
  await ana.sees(question);
  await bo.sees(question);
  await inPlans(ana);
  await inPlans(bo);
  await bo.message(question).hover();
  await bo
    .message(question)
    .getByRole("link", { name: "Reply", exact: true })
    .click();
  const thread = bo.page.getByRole("complementary", {
    name: "Thread in #plans",
  });
  const reply = thread.getByRole("textbox", { name: "Reply" });
  await expect(reply).toBeFocused();
  await thread.getByLabel("Also send to #plans").check();
  await reply.fill("Ten works.");
  await reply.press("Enter");
  await expect(thread.getByText("Ten works.", { exact: true })).toBeVisible();
  await ana.sees("Ten works.");
  await thread.getByRole("button", { name: "Close" }).click();
  await expect(thread).toHaveCount(0);
  await bo.sees("Ten works.");
  await inPlans(ana);
  await inPlans(bo);

  await ways(ana, "Direct messages")
    .getByRole("link", { name: "All direct messages" })
    .press("Enter");
  await expect(ana.heading("All direct messages")).toBeVisible();
  const search = main(ana).getByLabel("Find a person or conversation");
  await search.pressSequentially("bo");
  const result = main(ana).getByRole("button", { name: "Bo", exact: true });
  await expect(result).toBeVisible();
  await search.press("ArrowDown");
  await expect(result).toBeFocused();
  await ana.page.keyboard.press("Enter");
  await expect(ana.heading("Bo")).toBeVisible();
  const message = ana.page.getByRole("textbox", { name: "Message Bo" });
  await expect(message).toBeFocused();
  const toAna = direct(bo, /^Ana\b/);
  const toBo = direct(ana, /^Bo\b/);
  await expect(toAna).toHaveCount(0);
  await inPlans(bo);
  const aside = "Bring the notes.";
  await message.fill(aside);
  await message.press("Enter");
  await ana.sees(aside);
  await expect(toBo).toHaveAttribute("aria-current", "page");
  await expect(plans(ana)).toHaveAccessibleName(/Private/);
  await expect(toAna).toHaveAccessibleName(/New/);
  await inPlans(bo);
  await bo.doesNotSee(aside);
  await toAna.click();
  await expect(bo.heading("Ana")).toBeVisible();
  await bo.sees(aside);
  await expect(toAna).toHaveAttribute("aria-current", "page");
  await expect(plans(bo)).toHaveAccessibleName(/Private/);

  for (const person of [ana, bo]) {
    await plans(person).click();
    await inPlans(person);
    await person.sees(question);
    await person.doesNotSee(aside);
  }
  const chooser = ana.page.waitForEvent("filechooser");
  await ana.button("Add files").click();
  await (await chooser).setFiles({
    name: "agenda.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("The secret agenda"),
  });
  await box(ana).fill("The agenda");
  await ana.button("Send").click();
  const file = main(bo).getByRole("link", { name: /agenda\.txt/ });
  await expect(file).toBeVisible();
  const address = await file.getAttribute("href");
  if (!address) throw new Error("the file has no address");
  expect((await bo.page.request.get(address)).status()).toBe(200);
  const draft = "Still working on the agenda";
  await box(bo).fill(draft);
  await expect(box(bo)).toHaveValue(draft);
  await ana.page.getByRole("link", { name: "Show people" }).click();
  await expect(count("2 people")).toBeVisible();
  await ana.button("Remove Bo").click();
  await expect(panel).toContainText("They lose the channel at once");
  await ana.button("Remove Bo").click();
  await expect(panel.getByText("You removed Bo.")).toBeVisible();
  await expect(count("1 person")).toBeVisible();
  await expect(ana.button("Add person")).toBeVisible();
  await inPlans(ana);
  const gone = bo.heading("You can't see this channel any more");
  await expect(gone).toBeVisible();
  await expect(main(bo)).toContainText(
    "It's private, and you aren't in it. Anyone in the channel can add you.",
  );
  await expect(plans(bo)).toHaveCount(0);
  await expect(box(bo)).toHaveCount(0);
  await bo.doesNotSee(question);
  const unfinished = bo.page.getByRole("textbox", {
    name: "Your unfinished message",
  });
  await expect(unfinished).toHaveValue(draft);
  await expect(unfinished).toHaveAttribute("readonly", "");
  await expect(unfinished).toHaveAccessibleDescription(
    "Copy your message before you leave this page.",
  );
  await ana.doesNotSee(draft);
  expect((await bo.page.request.get(address)).status()).toBe(404);
  const later = "Bo can't read this one.";
  await box(ana).fill(later);
  await box(ana).press("Enter");
  await ana.sees(later);
  await ana.hasSentAll();

  await panel.getByRole("button", { name: "Close" }).click();
  await expect(panel).toHaveCount(0);
  await ana.page.getByText("Channel settings").click();
  await ana.button("Leave channel").click();
  await expect(ana.button("Stay in channel")).toBeVisible();
  await ana.button("Leave channel").click();
  await expect(main(ana).getByRole("alert")).toContainText(
    "You're the last person in this private channel. Add someone first, or archive it.",
  );
  await ana.button("Stay in channel").click();
  await inPlans(ana);
  await ana.button("Archive channel").click();
  await expect(main(ana)).toContainText("You can restore the channel later");
  await ana.button("Archive channel").click();
  await expect(ana.button("Restore channel")).toBeVisible();
  await inPlans(ana);
  await expect(main(ana)).toContainText(
    "This channel is archived, so nobody can write in it.",
  );
  await expect(box(ana)).toHaveCount(0);
  await ana.doesNotSee(draft);
  await allChannels(ana).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await expect(ana.heading("Archived")).toBeVisible();
  const archived = main(ana).getByRole("link", { name: "# plans Private" });
  await expect(archived).toBeVisible();
  await expect(plans(ana)).toHaveCount(0);
  await expect(gone).toBeVisible();
  await expect(plans(bo)).toHaveCount(0);
  await expect(unfinished).toHaveValue(draft);
  await expect(toAna).toBeVisible();
  await expect(toBo).toBeVisible();
  const everything = await outside.until("Back to work.");
  expect(everything).toContain(question); // so it does hear what Bo may read
  expect(everything).not.toContain(later);
});

test("Ana sees why she cannot add someone who left the workspace", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  await startApp(ana);
  await createPlans(ana);
  // The server heard about the departure before the open panel did.
  const reason = "This person doesn't belong to the workspace.";
  await ana.page.route(
    "**/channels/*/members/*",
    (route) =>
      route.fulfill({
        status: 404,
        json: { code: "not_found", message: reason },
      }),
    { times: 1 },
  );
  await ana.button("Add person").press("Enter");
  const field = people(ana).locator(".people-add");
  await expect(field.getByRole("alert")).toHaveText(reason);
  await expect(ana.heading("1 person")).toBeVisible();
  await inPlans(ana);
});
