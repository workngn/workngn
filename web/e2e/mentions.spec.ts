import { expect } from "@playwright/test";
import { numbered } from "./conversation";
import { startTeam, test } from "./journey";
import type { Person } from "./person";

const list = (who: Person) =>
  who.page.getByRole("listbox", { name: "People to mention" });
const told = (who: Person, text: string) =>
  who.page.getByText(text, { exact: true });
const name = (who: Person, text: string) =>
  who.page.locator(".messages .w-mention", { hasText: text });

test("Ana chooses Bo after @, and only a chosen name tells him", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { writeBox } = ana;
  await writeBox.pressSequentially("Thanks @b");
  await expect(list(ana).getByRole("option")).toHaveText([/Bo$/]);
  await writeBox.press("Enter"); // chooses, and sends nothing
  await expect(writeBox).toHaveValue("Thanks @Bo ");
  await expect(told(ana, "This tells Bo.")).toBeVisible();

  // The draft keeps who was chosen while Ana looks elsewhere.
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.page.getByRole("link", { name: "general" }).first().click();
  await expect(writeBox).toHaveValue("Thanks @Bo ");
  await expect(told(ana, "This tells Bo.")).toBeVisible();
  await writeBox.press("Enter");
  await expect(name(bo, "@Bo")).toHaveClass(/w-mention-me/);
  await expect(name(ana, "@Bo")).toBeVisible();

  // The box to edit shows the name, and saving keeps the mention. Bo knows already.
  const row = ana.page.locator(".message:has(.w-mention)");
  await row.hover();
  await row.getByRole("button", { name: "Edit" }).click();
  const edit = ana.page.getByLabel("Edit message");
  await expect(edit).toHaveValue("Thanks @Bo");
  await expect(ana.page.getByText("This tells")).toHaveCount(0);
  await edit.pressSequentially(", really");
  await edit.press("Enter");
  await expect(bo.page.getByText("(edited)")).toBeVisible();
  await expect(name(bo, "@Bo")).toHaveClass(/w-mention-me/);

  // A changed name is ordinary text, and so is one inside code.
  await writeBox.pressSequentially("@b");
  await expect(list(ana)).toBeVisible();
  await writeBox.press("Tab");
  await expect(told(ana, "This tells Bo.")).toBeVisible();
  await writeBox.press("Backspace");
  await writeBox.press("Backspace");
  await expect(ana.page.getByText("This tells")).toHaveCount(0);
  await writeBox.fill("");
  await writeBox.pressSequentially("`npm i @b");
  await expect(list(ana)).toHaveCount(0);
});

async function chooseChannel(who: Person) {
  await who.writeBox.pressSequentially("@chan");
  await expect(
    list(who).getByRole("option", { name: /^channel\b/, selected: true }),
  ).toBeVisible();
  await who.writeBox.press("Enter");
}

test("the page asks before a message tells everyone", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await chooseChannel(ana);
  await ana.writeBox.pressSequentially("lunch");
  await ana.writeBox.press("Enter");
  await expect(ana.button("Keep writing")).toBeFocused();
  await ana.button("Keep writing").click();
  await expect(ana.writeBox).toBeFocused();
  await expect(ana.writeBox).toHaveValue("@channel lunch");
  await ana.writeBox.press("Enter");
  await ana.button("Tell everyone").click();
  await expect(ana.writeBox).toHaveValue("");
  await expect(name(bo, "@channel")).toHaveClass(/w-mention-everyone/);
});

test("on a phone, the question about @channel leaves the last message in view", {
  tag: "@webkit-first",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  await ana.saveAll(numbered(ana, 1, 25));
  await bo.sees("Ana 25");
  const last = bo.message("Ana 25");
  await expect(last).toBeInViewport({ ratio: 1 });
  await chooseChannel(bo);
  await bo.writeBox.pressSequentially("lunch");
  await bo.button("Send").tap();
  await expect(bo.button("Tell everyone")).toBeVisible();
  const covered = async () => {
    const text = await last.getByText("Ana 25").boundingBox();
    const below = await bo.page.locator(".channel .below").boundingBox();
    return (text?.y ?? 0) + (text?.height ?? 0) - (below?.y ?? 0);
  };
  await expect.poll(covered).toBeLessThanOrEqual(0);
});

test("a separate accent after @ still finds Bo", async ({ open }) => {
  const { ana } = await startTeam(open);
  await ana.writeBox.fill("Cafe\u0301 @BO\u0301");
  await expect(list(ana).getByRole("option")).toHaveText([/Bo$/]);
  await ana.writeBox.press("Enter");
  await expect(ana.writeBox).toHaveValue("Cafe\u0301 @Bo ");
  await expect(told(ana, "This tells Bo.")).toBeVisible();
});

test("Bo stays easy to find with 300 channels and 200 members", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, writeBox } = ana;
  const options = list(ana).getByRole("option");
  await writeBox.pressSequentially("@bo");
  await expect(options).toHaveText([/Bo$/]);
  const small = await options.allTextContents();
  await writeBox.fill("");

  await page.route("**/members", async (route) => {
    const response = await route.fetch();
    const { members } = await response.json();
    for (let i = members.length; i < 200; i++) {
      members.push({ ...members[0], id: `p${i}`, name: `Person ${i}` });
    }
    await route.fulfill({ response, json: { members } });
  });
  await page.route("**/channels", async (route) => {
    const response = await route.fetch();
    const { channels } = await response.json();
    for (let i = channels.length; i < 300; i++) {
      channels.push({
        ...channels[0],
        id: `c${i}`,
        name: `room-${i}`,
        general: false,
      });
    }
    await route.fulfill({ response, json: { channels } });
  });
  await page.reload();
  await expect(page.getByRole("link", { name: "room-299" })).toBeVisible();
  await writeBox.pressSequentially("@bo");
  await expect(options).toHaveText(small);
  await writeBox.press("Enter");
  await expect(writeBox).toHaveValue("@Bo ");
  await page.unrouteAll({ behavior: "ignoreErrors" }); // one may still be on its way
});

test("an edit keeps the chosen person through Back, Forward and a reload", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  await ana.say("Thank you");
  const row = ana.message("Thank you");
  await row.hover();
  await row.getByRole("button", { name: "Edit" }).click();
  const edit = page.getByLabel("Edit message");
  await edit.pressSequentially(" @b");
  await expect(list(ana).getByRole("option")).toHaveText([/Bo$/]);
  await edit.press("Enter");
  await page.getByRole("link", { name: "Members" }).click();
  await page.goBack();
  await expect(edit).toHaveValue("Thank you @Bo ");
  await page.goForward();
  await expect(edit).toHaveCount(0);
  await page.getByRole("link", { name: "general" }).first().click();
  await expect(edit).toHaveValue("Thank you @Bo ");
  await page.reload();
  await expect(edit).toHaveValue("Thank you @Bo ");
  await expect(told(ana, "This tells Bo.")).toBeVisible();
  await edit.press("Enter");
  await expect(name(bo, "@Bo")).toHaveClass(/w-mention-me/);
  await expect(edit).toHaveCount(0);
  await page.reload();
  await expect(name(ana, "@Bo")).toBeVisible();
  await expect(edit).toHaveCount(0);
});

test("typing the channel mention by hand asks before sending", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.writeBox.pressSequentially("Hello <@channel>");
  await expect(
    told(ana, "This tells up to 1 person in this channel."),
  ).toBeVisible();
  await ana.writeBox.press("Enter");
  await expect(ana.button("Keep writing")).toBeFocused();
  await ana.button("Keep writing").click();
  await expect(ana.writeBox).toHaveValue("Hello <@channel>");
});

test("names typed in full by hand count like chosen ones", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page, writeBox } = ana;
  await writeBox.pressSequentially("@channel the oven is off until noon");
  await writeBox.press("Enter");
  // Faster than the page, which only now learns who is here.
  await expect(ana.button("Keep writing")).toBeFocused();
  await ana.button("Tell everyone").click();
  await expect(name(bo, "@channel")).toHaveClass(/w-mention-everyone/);
  await writeBox.pressSequentially("@bo, typed by hand");
  await expect(told(ana, "This tells Bo.")).toBeVisible();
  await writeBox.press("Enter");
  await expect(name(bo, "@Bo")).toHaveClass(/w-mention-me/);
  await expect(bo.page.getByRole("link", { name: /^Inbox 2/ })).toBeVisible();

  // In a thread, and when a message is edited.
  const row = page.locator(".message", { hasText: "typed by hand" });
  await row.hover();
  await row.getByRole("link", { name: "Reply", exact: true }).click();
  const reply = page.getByRole("textbox", { name: "Reply", exact: true });
  await reply.pressSequentially("Did you see it, @Bo?");
  await expect(told(ana, "This tells Bo.")).toBeVisible();
  await reply.press("Enter");
  await expect(
    page.getByRole("complementary").locator(".w-mention", { hasText: "@Bo" }),
  ).toHaveCount(2);
  await ana.say("Thanks");
  const thanks = page.locator(".message", { hasText: "Thanks" });
  await thanks.hover();
  await thanks.getByRole("button", { name: "Edit" }).click();
  const edit = page.getByLabel("Edit message");
  await edit.pressSequentially(" @Bo!");
  await expect(told(ana, "This tells Bo.")).toBeVisible();
  await edit.press("Enter");
  await expect(thanks.locator(".w-mention")).toHaveText("@Bo");
});

test("a name that can mean two people tells nobody, and the page says so", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.page.route("**/members", async (route) => {
    const response = await route.fetch();
    const { members } = await response.json();
    const bo = members.find((one: { name: string }) => one.name === "Bo");
    members.push({ ...bo, id: crypto.randomUUID(), name: "Bo Larsen" });
    await route.fulfill({ response, json: { members } });
  });
  await ana.page.reload();
  await ana.writeBox.pressSequentially("@Bo hello");
  await expect(
    told(
      ana,
      '@Bo tells nobody yet. To tell somebody, choose the name from the list after "@".',
    ),
  ).toBeVisible();
  await ana.page.unrouteAll({ behavior: "ignoreErrors" });
});

test("if the page can't learn who is meant, it says so before it sends", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.route("**/members", (route) => route.abort());
  await ana.page.reload();
  await ana.writeBox.fill("@channel lunch");
  await ana.writeBox.press("Enter");
  await expect(ana.page.getByRole("alert")).toContainText("Nothing was sent.");
  await expect(ana.writeBox).toHaveValue("@channel lunch");
  await ana.writeBox.press("Enter");
  await bo.sees("@channel lunch");
  await expect(name(bo, "@channel")).toHaveCount(0);
});
