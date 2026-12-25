import { expect } from "@playwright/test";
import { request, test, turnOn } from "./aiHelp";
import { goodKey } from "./aiService";
import { startTeam } from "./journey";

const answer = JSON.stringify({
  about: [{ text: "The launch moves", messages: [1] }],
  decided: [],
  open: [],
});

test("another model changes nothing for a private channel", async ({
  open,
  fake,
}) => {
  const { ana, bo } = await startTeam(open);
  const id = await turnOn(ana, fake, "summaries");
  const connect = (key: string) =>
    request(ana.page, "PUT", `ai/services/${id}`, {
      address: `http://${fake.address}/v1`,
      key,
      paid: true,
    });
  await request(ana.page, "PUT", `ai/services/${id}/price`, {
    model: "only-pictures",
    price: { input: 1, output: 1 },
  });
  await request(ana.page, "PUT", "ai/private-channels", { allowed: true });
  const channel = await request(bo.page, "POST", "channels", {
    name: "plans",
    private: true,
  });
  await request(bo.page, "PUT", `channels/${channel.id}/ai-help`, {
    kinds: [
      { kind: "summaries", serviceId: id, service: `${fake.address}/v1` },
    ],
  });
  const workspace = `/w/${bo.page.url().split("/")[4]}`;
  await bo.page.goto(`${workspace}/c/${channel.id}`);
  const mark = bo.page.getByText("AI help is on", { exact: true });
  await expect(mark).toBeVisible();

  // What the service says about a wrong key goes away with that key.
  await connect("a-wrong-key");
  await ana.page.goto(`${workspace}/ai`);
  const section = ana.page.getByRole("region", {
    name: "Summaries",
    exact: true,
  });
  const button = (name: string) => section.getByRole("button", { name });
  await button("Change model").click();
  await expect(section).toContainText("refused the key");
  await connect(goodKey);
  await expect(section).not.toContainText("refused the key");

  await button("Change model").click();
  const menu = section.getByLabel("Model for summaries");
  await expect(menu).toHaveValue("small"); // not the cheapest, but the one that is used
  await menu.selectOption("only-pictures");
  await button("Save model").click();
  await expect(section).toContainText("(model only-pictures)");
  await expect(section).toContainText("Summaries now use only-pictures.");
  await expect(mark).toBeVisible();
  await bo.page.reload();
  await expect(mark).toBeVisible();
});

test("an owner allows it, and Bo turns AI help on in a private channel", async ({
  open,
  fake,
}) => {
  fake.say(answer);
  const { ana, bo } = await startTeam(open);
  await turnOn(ana, fake, "summaries");
  // Ana is the owner. She isn't in Bo's channel.
  const { id } = await request(bo.page, "POST", "channels", {
    name: "plans",
    private: true,
  });
  const workspace = `/w/${bo.page.url().split("/")[4]}`;
  await bo.page.goto(`${workspace}/c/${id}`);
  const write = bo.page.getByRole("textbox", { name: "Message #plans" });
  await write.fill("The launch moves to May");
  await write.press("Enter");
  const panel = bo.page.getByRole("complementary", {
    name: "Thread in #plans",
  });
  const first = bo.message("The launch moves to May");
  await first.hover();
  await first.getByRole("link", { name: "Reply", exact: true }).click();
  await panel.getByRole("textbox", { name: "Reply" }).fill("Agreed");
  await bo.page.keyboard.press("Enter");
  const offer = panel.getByRole("button", { name: /^Summarize with/ });
  const mark = bo.page.getByText("Messages from this channel go to");
  await expect(panel.getByText("Agreed")).toBeVisible();
  await expect(offer).toHaveCount(0);

  await bo.page.getByText("Channel settings").click();
  const help = bo.page.getByRole("region", { name: "AI help" });
  await expect(help).toContainText("An owner of the workspace can allow it.");
  await expect(help.getByRole("button")).toHaveCount(0);

  // Ana reads what it means. The safe answer has the focus.
  await ana.page.goto(`${workspace}/ai`);
  const section = ana.page.getByRole("region", { name: "Private channels" });
  const hers = (name: string) => section.getByRole("button", { name });
  await expect(section).toContainText("Private channels are left out");
  await hers("Allow private channels").click();
  await expect(section).toContainText("This sends nothing yet.");
  await expect(section).toContainText(`that channel's text goes to`);
  await expect(hers("Keep private channels out")).toBeFocused();
  await hers("Allow private channels").click();
  await expect(section).toContainText(
    "You allowed AI help in private channels.",
  );
  await expect(ana.heading("Private channels")).toBeFocused();

  // Bo hears it without a reload, reads who gets the text, and turns it on.
  await help.getByRole("button", { name: "Turn on AI help" }).click();
  await expect(help).toContainText("Turn on AI help in #plans?");
  await expect(help).toContainText(`names of their writers and of attached`);
  await expect(
    help.getByRole("button", { name: "Keep AI help off" }),
  ).toBeFocused();
  await help.getByRole("button", { name: "Turn on AI help" }).click();
  await expect(mark.first()).toBeVisible();
  await expect(
    bo.page.getByText(/^Bo turned on AI help in this private channel/),
  ).toBeVisible();
  expect(fake.asked).toHaveLength(0);
  await offer.click();
  await panel.getByRole("button", { name: "Send thread" }).click();
  await expect(panel.getByRole("region", { name: "Summary" })).toContainText(
    "The launch moves",
  );
  expect(fake.asked).toHaveLength(1);

  // Ana's page never names the channel.
  await ana.page.reload();
  await expect(section).toContainText("Private channels may use AI help.");
  await expect(ana.page.getByText("plans")).toHaveCount(0);
  await hers("Leave private channels out").click();
  await expect(section).toContainText("You left private channels out.");
  await expect(mark).toHaveCount(0);
  await expect(help).toContainText("AI help is off in private channels.");
});

test("everyone in the channel sees the mark, and can turn it off", async ({
  open,
  fake,
}) => {
  const { ana, bo } = await startTeam(open);
  await turnOn(ana, fake, "summaries");
  await request(ana.page, "PUT", "ai/private-channels");
  const { id } = await request(ana.page, "POST", "channels", {
    name: "plans",
    private: true,
  });
  const { members } = await request(ana.page, "GET", "members");
  const bosId = members.find((one: { name: string }) => one.name === "Bo").id;
  await request(ana.page, "PUT", `channels/${id}/members/${bosId}`);
  const address = `/w/${ana.page.url().split("/")[4]}/c/${id}`;
  await ana.page.goto(address);
  await bo.page.goto(address);
  const settings = (page: typeof ana.page) =>
    page.getByRole("region", { name: "AI help" });
  await ana.page.getByText("Channel settings").click();
  const turnOnHere = settings(ana.page).getByRole("button", {
    name: "Turn on AI help",
  });
  await turnOnHere.click();
  await turnOnHere.click(); // the answer to the question
  await expect(ana.heading("AI help")).toBeFocused();

  await expect(
    bo.page.getByText("AI help is on", { exact: true }),
  ).toBeVisible();
  await bo.page.getByText("Channel settings").click();
  await settings(bo.page)
    .getByRole("button", { name: "Turn off AI help" })
    .click();
  await expect(settings(bo.page)).toContainText("You turned off AI help.");
  await expect(
    ana.page.getByText("AI help is on", { exact: true }),
  ).toHaveCount(0);
});
