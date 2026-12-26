import { expect } from "@playwright/test";
import { test } from "./mailServer";
import { pageAddress } from "./worker";

test("the reset email leads to the password form on this server", async ({
  open,
  mail,
}) => {
  const ana = await open("Ana");
  await ana.createAccount({ setupCode: ana.setupCode() });
  const phone = await open("Ana", { phone: true });
  await phone.page.goto("/forgot-password");
  await phone.page.getByLabel("Email").fill("ana@example.com");
  await phone.button("Email me a link").click();
  await expect(phone.heading("Check your email")).toBeVisible();

  const { to, text } = await mail.next();
  expect(to).toBe("ana@example.com");
  expect(text).toContain("\nSubject: Reset your Workngn password\n");
  expect(text).toContain(`\n${pageAddress}\n`);
  expect(text).toContain("within 1 hour");
  expect(text).toContain("If you didn't ask for it, ignore this email.");
  const link = text
    .split("\n")
    .find((line) => line.startsWith(`${pageAddress}/reset-password#`));
  if (!link) throw new Error("Missing reset link");
  await phone.page.goto(link);
  await expect(phone.heading("Choose a new password")).toBeVisible();
});
