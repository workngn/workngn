import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { refuse } from "./refusal";

test("a message that is too long says so, and nothing is lost", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const long = "a".repeat(10_001);
  await ana.writeBox.fill(long);
  await ana.writeBox.press("Enter");
  const problem = ana.page.getByRole("alert");
  await expect(problem).toHaveText(
    "That's 10,001 characters. A message can have 10,000.",
  );
  await expect(ana.writeBox).toHaveAttribute("aria-invalid", "true");
  await expect(ana.writeBox).toHaveValue(long);
  // The reason has the whole width, and hides neither the box nor the button.
  const box = await ana.writeBox.boundingBox();
  const note = await problem.boundingBox();
  expect(note?.y ?? 0).toBeGreaterThanOrEqual(
    (box?.y ?? 0) + (box?.height ?? 0),
  );
  expect(note?.width).toBeGreaterThan(box?.width ?? 0);

  await ana.writeBox.press("Backspace");
  await expect(problem).toHaveCount(0);
  await expect(ana.writeBox).not.toHaveAttribute("aria-invalid");
});

test("a finger can press everything around the box to write in", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await ana.say("Lunch?");
  await ana.hasSentAll();
  const phone = await open("Bo", { phone: true });
  await phone.signIn("some other random words");
  await phone.page.route(/\/messages$/, (route) =>
    route.request().method() === "POST" ? refuse(route) : route.continue(),
  );
  await phone.say("On my way");
  for (const name of ["Send", "Try again", "Discard"]) {
    await expect(phone.button(name)).toBeVisible();
    const size = await phone.button(name).boundingBox();
    expect(size?.height, name).toBeGreaterThanOrEqual(44);
  }
  expect((await phone.writeBox.boundingBox())?.height).toBeGreaterThanOrEqual(
    44,
  );
});

test("an empty channel says how to start, or that nothing is there", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.getByRole("link", { name: "All channels" }).first().click();
  await ana.button("Create channel").click();
  await page.getByLabel("Name").fill("plans");
  await ana.button("Create channel").click();
  await expect(ana.heading("# plans")).toBeVisible();
  await expect(page.getByText("No messages yet")).toBeVisible();
  await expect(
    page.getByText("The first one can be a question, a problem or a plan."),
  ).toBeVisible();

  // Nobody can write in an archived channel, so it doesn't ask for a first message.
  await page.getByText("Channel settings").click();
  await ana.button("Archive channel").click();
  await ana.button("Archive channel").click();
  await expect(ana.button("Restore channel")).toBeVisible();
  await expect(page.getByText("There is nothing to read here.")).toBeVisible();
  await expect(page.getByText("The first one can be")).toHaveCount(0);
});
