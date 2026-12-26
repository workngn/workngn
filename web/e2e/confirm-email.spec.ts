import { mkdirSync } from "node:fs";
import { expect } from "@playwright/test";
import { startTeam } from "./journey";
import { type FakeMail, test } from "./mailServer";
import { accountButton } from "./menu";

const pictures = process.env.PICTURES;
const password = "some other random words"; // as in joinWith

/** The link in the next email, which must have gone to this address. */
async function linkTo(mail: FakeMail, address: string) {
  const { to, text } = await mail.next();
  expect(to).toBe(address);
  expect(text).toContain("Content-Type: text/plain; charset=utf-8");
  expect(text).toContain("open this link within 1 hour");
  expect(text).toContain('Choose "Use the new address"');
  expect(text).toContain("If you didn't ask for it, ignore this email.");
  const link = /http\S+\/confirm-email#\w+/.exec(text)?.[0];
  if (!link) throw new Error(`No link in:\n${text}`);
  expect(text).toContain(`\n${new URL(link).origin}\n`);
  expect(text).toContain(`\n${link}\n`);
  return link;
}

test("Bo's new email address counts once he has used its link", {
  tag: "@webkit",
}, async ({ open, mail }) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  if (pictures) mkdirSync(pictures, { recursive: true });
  const ask = async (address: string) => {
    await page.getByLabel("New email address").fill(address);
    const form = page
      .locator("form")
      .filter({ has: bo.button("Change email address") });
    await form.getByLabel("Current password").fill(password);
    await bo.button("Change email address").click();
  };
  const waiting = (address: string) =>
    page.getByRole("status").filter({ hasText: `link to ${address}` });

  // Somebody else's address gets the same answer. Then he gives it up.
  await page.goto("/password");
  await ask("ana@example.com");
  await expect(waiting("ana@example.com")).toBeVisible();
  const taken = await linkTo(mail, "ana@example.com");
  await bo.button("Keep bo@example.com").click();
  await expect(waiting("ana@example.com")).toBeHidden();
  await expect(page.getByLabel("New email address")).toBeFocused();
  await page.goto(taken);
  await bo.button("Use the new address").click();
  await expect(page.getByRole("alert")).toContainText(
    "This link doesn't work for your account.",
  );

  await page.getByRole("link", { name: "Email address and password" }).click();
  await ask("bo@example.org");
  await expect(waiting("bo@example.org")).toContainText(
    "Until then you sign in with bo@example.com.",
  );
  const old = await linkTo(mail, "bo@example.org");
  await page.reload(); // it still waits
  await expect(waiting("bo@example.org")).toBeVisible();
  if (pictures) {
    await page.screenshot({ path: `${pictures}/waiting.png`, fullPage: true });
    await page.setViewportSize({ width: 390, height: 900 });
    await expect(accountButton(page)).not.toBeInViewport();
    await page.screenshot({
      path: `${pictures}/waiting-narrow.png`,
      fullPage: true,
    });
    await page.setViewportSize({ width: 1280, height: 720 });
  }
  await bo.button("Send the link again").click();
  await expect(page.getByText("We sent another link to")).toBeVisible();
  const link = await linkTo(mail, "bo@example.org");
  expect(link).not.toBe(old);

  // He opens it on his phone, where he has to sign in first. The link survives that.
  const phone = await open("Bo");
  await phone.page.goto(link);
  await phone.page.getByLabel("Email").fill("bo@example.com");
  await phone.page.getByLabel("Password").fill(password);
  await phone.button("Sign in").click();
  await expect(phone.heading("Confirm your new email address")).toBeVisible();
  await expect(phone.page).toHaveURL(/\/confirm-email$/); // the code is gone from the address
  // Opening it changes nothing yet, because mail programs open links too.
  await expect(accountButton(phone.page)).toContainText("bo@example.com");
  if (pictures)
    await phone.page.screenshot({ path: `${pictures}/confirm.png` });
  await phone.button("Use the new address").click();
  await expect(phone.page.getByRole("alert")).toContainText(
    "From now on you sign in with bo@example.org.",
  );
  await expect(accountButton(phone.page)).toContainText("bo@example.org");
  expect((await mail.next()).to).toBe("bo@example.com");

  // His other page learns it when he comes back to it.
  await page.reload();
  await expect(accountButton(page)).toContainText("bo@example.org");
  await expect(waiting("bo@example.org")).toBeHidden();
});
