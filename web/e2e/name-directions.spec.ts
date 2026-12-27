import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { startProject, title } from "./ticketing";

test("the member's name keeps its direction when the keyboard opens a question", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const name = "نور 42!";
  const plain = `\u2068${name}\u2069`;
  await page.route("**/workspaces/*/members", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    const bo = data.members.find((one: { name: string }) => one.name === "Bo");
    bo.name = name;
    data.members.push({ ...bo, id: "long", name: "w".repeat(80) });
    await route.fulfill({ response, json: data });
  });
  await page.getByRole("link", { name: "Members" }).click();
  const list = page.locator(".workspace-members");
  const row = list.locator("li").filter({ hasText: name });
  await expect(row.locator("strong")).toHaveCSS("direction", "rtl");
  for (const width of [1200, 320]) {
    await page.setViewportSize({ width, height: 800 });
    if (
      width === 320 &&
      (await row.locator(".member-more").getAttribute("aria-expanded")) ===
        "false"
    )
      await row.locator(".member-more").press("Enter");
    const remove = row.getByRole("button", {
      name: `Remove ${plain}`,
      exact: true,
    });
    await remove.press("Enter");
    const question = row.locator(".w-question");
    await expect(question).toContainText(`Remove ${plain} from Acme?`);
    await expect(
      question.getByRole("button", { name: `Keep ${plain}` }),
    ).toBeFocused();
    expect(
      await list.evaluate((el) => el.scrollWidth - el.clientWidth),
    ).toBeLessThanOrEqual(0);
    await page.keyboard.press("Escape");
    await expect(remove).toBeFocused();
  }
});

test("a long title starts on the card and opens in full", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await startProject(ana);
  const name = `نور 42! ${"👩🏽‍💻".repeat(34)}`;
  await title(ana).fill(name);
  await ana.button("Create ticket").click();
  await expect(ana.heading(name)).toBeVisible();
  await expect(page).toHaveTitle(`PAY-1 \u2068${name}\u2069 – Workngn`);
  await page.goBack();
  await page.getByRole("link", { name: "Board", exact: true }).click();
  const card = page.locator(".w-ticket-title", { hasText: name });
  await expect(card).toHaveText(name);
  for (const width of [1200, 320]) {
    await page.setViewportSize({ width, height: 800 });
    await card.focus();
    expect(
      await card.evaluate((el) => {
        const range = document.createRange();
        range.setStart(el.firstChild as Text, 0);
        range.setEnd(el.firstChild as Text, 1);
        const first = range.getBoundingClientRect();
        const box = el.getBoundingClientRect();
        return (
          first.left >= box.left - 1 &&
          first.right <= box.right + 1 &&
          first.top >= box.top - 1 &&
          first.bottom <= box.bottom + 1
        );
      }),
    ).toBe(true);
  }
  await page.keyboard.press("Enter");
  await expect(ana.heading(name)).toBeVisible();
});

test("the time stays behind the name of whoever wrote a message", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const name = "محمد";
  await ana.page.route("**/messages*", async (route) => {
    const response = await route.fetch();
    const words = (await response.text()).replaceAll(
      '"name":"Bo"',
      `"name":"${name}"`,
    );
    await route.fulfill({ response, body: words });
  });
  await bo.say("The till works again");
  await ana.page.reload();
  const line = ana.message("The till works again").locator(".byline");
  await expect(line.locator("strong")).toHaveText(name);
  const left = (part: string) =>
    line
      .locator(part)
      .first()
      .evaluate((el) => el.getBoundingClientRect().left);
  expect(await left("time")).toBeGreaterThan(await left("strong"));
});
