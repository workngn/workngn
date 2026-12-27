import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { signOut } from "./signing";
import { description, main, startProject, title } from "./ticketing";

const inbox = ({ page }: Person) => page.getByRole("link", { name: /^Inbox/ });
const general = ({ page }: Person) =>
  page.getByRole("link", { name: /^# general/ });
const done = ({ page }: Person) =>
  page.getByRole("button", { name: /^Mark as done/ });

test("the laptop waits for fresh counts and follows the phone's inbox", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await inbox(bo).click();
  let sleeping = false;
  const held: (() => void)[] = [];
  await page.routeWebSocket(/\/live/, (socket) => {
    socket.connectToServer().onMessage((frame) => {
      if (sleeping && JSON.parse(String(frame)).kind === "own_state") {
        held.push(() => socket.send(frame));
      } else socket.send(frame);
    });
  });
  await page.reload();
  await expect(bo.heading("Inbox")).toBeVisible();
  await ana.say("<@channel> Morning");
  await expect(inbox(bo)).toHaveAccessibleName("Inbox 1 waiting for you");
  await expect(done(bo)).toBeVisible();
  await expect(general(bo)).toHaveAccessibleName(/Mentions you$/);
  await ana.say("<@channel> Lunch");
  const show = bo.button("Show 1 new");
  await expect(show).toBeVisible();
  sleeping = true;
  const phone = await open("Bo", { phone: true });
  const read = phone.page.waitForResponse(/\/read$/);
  await phone.signIn("some other random words");
  await expect(main(phone)).toContainText("Morning");
  expect((await read).ok()).toBe(true);
  await openMenu(phone.page);
  await expect(general(phone)).toHaveAccessibleName("# general");
  await inbox(phone).click();
  await expect(done(phone)).toHaveCount(2);
  await phone.page
    .getByRole("listitem")
    .filter({ hasText: "Lunch" })
    .getByRole("button", { name: /^Mark as done/ })
    .click();
  const menu = phone.page.getByRole("button", { name: /^Menu/ });
  await expect(menu).toHaveAccessibleName("Menu 1 waiting for you");

  await page.clock.setFixedTime(Date.now() + 3_600_000);
  held.length = 0;
  await page.evaluate(() => window.dispatchEvent(new Event("online")));
  await expect.poll(() => held.length).toBeGreaterThan(0);
  await expect(inbox(bo)).toHaveAccessibleName("Inbox");
  await expect(show).toHaveCount(0);
  await expect(general(bo)).toHaveAccessibleName("# general");
  sleeping = false;
  held.at(-1)?.();
  await expect(inbox(bo)).toHaveAccessibleName("Inbox 1 waiting for you");
  await expect(general(bo)).toHaveAccessibleName("# general");
  await expect(done(bo)).toBeVisible();
  await done(phone).click();
  await expect(inbox(bo)).toHaveAccessibleName("Inbox");
  await expect(done(bo)).toHaveCount(0);
  await expect(main(bo)).not.toContainText("Morning");
});

test("two edits of one ticket leave both descriptions to choose from", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  await title(ana).fill("Paying fails");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Paying fails")).toBeVisible();
  const phone = await open("Ana", { phone: true });
  await phone.signIn("a few random words");
  await phone.page.goto(ana.page.url());
  const devices = [ana, phone];
  let release = () => {};
  const both = new Promise<void>((resolve) => {
    release = resolve;
  });
  let saves = 0;
  for (const device of devices) {
    await device.button("Edit title and description").click();
    await description(device).fill(device === ana ? "Laptop" : "Phone");
    await device.page.route(/\/tickets\/[^/]+$/, async (route) => {
      if (route.request().method() === "PATCH") {
        if (++saves === 2) release();
        await both;
      }
      await route.continue();
    });
  }
  await Promise.all(
    devices.map((device) => device.button("Save changes").click()),
  );
  const keep = (device: Person) => device.button("Keep mine");
  await expect
    .poll(async () => (await keep(ana).count()) + (await keep(phone).count()))
    .toBe(1);
  const other = (await keep(ana).count()) ? ana : phone;
  await expect(main(other)).toContainText(other === ana ? "Phone" : "Laptop");
  await expect(other.page.getByLabel("Your description")).toHaveValue(
    other === ana ? "Laptop" : "Phone",
  );
  // The same person did it, on the other device.
  await expect(main(other)).not.toContainText("Someone else");
  await expect(other.button("Save changes")).toBeDisabled();
  expect(saves).toBe(2);
});

test("messages wait locally, pauses travel and sign-out stays local", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const phone = await open("Bo", { phone: true });
  await phone.signIn("some other random words");
  await expect(phone.writeBox).toBeVisible();
  await phone.page.context().setOffline(true);
  await phone.say("On the way");
  await expect(phone.button("Try again")).toBeVisible();
  await expect(main(phone)).toContainText("by itself from this tab");
  await expect(bo.message("On the way")).toHaveCount(0);
  await bo.writeBox.fill("See you at");
  await expect(phone.writeBox).toHaveValue("");
  await phone.page.context().setOffline(false);
  await phone.hasSentAll();
  await expect(bo.message("On the way")).toHaveCount(1);
  await expect(bo.writeBox).toHaveValue("See you at");

  for (const device of [bo, phone]) {
    await openMenu(device.page);
    await inbox(device).click();
    await device.page
      .getByRole("link", { name: "Notification settings" })
      .click();
  }
  await phone.button("Pause for 1 hour").click();
  await expect(bo.page.getByText(/^Paused until /)).toBeVisible();
  await signOut(phone.page);
  await general(bo).click();
  await expect(bo.writeBox).toHaveValue("See you at");
  const only = main(bo).getByText("This draft is only in this tab.");
  await expect(only).toBeVisible();
  await bo.writeBox.press("Enter");
  await bo.hasSentAll();
  await expect(only).toHaveCount(0);
  await bo.sees("See you at");
});
