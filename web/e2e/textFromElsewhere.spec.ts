import { expect, type Locator } from "@playwright/test";
import { startTeam, test } from "./journey";
import { description, main, startProject, title } from "./ticketing";

test("a paste reads the same in a message and a ticket", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const command = "copy *.* C:\\_work_\\bin";
  const url = "https://example.com/tags[a,b]";
  const paste = `${command}\nSee [${url}]. Then reply.\n\n1. Review\n  > Wait`;

  async function check(where: Locator) {
    const line = where.locator("p.text").filter({ hasText: "Then reply" });
    await expect(line).toHaveJSProperty(
      "textContent",
      `${command}\nSee [${url}]. Then reply.`,
    );
    await expect(line.getByRole("link", { name: url })).toHaveAttribute(
      "href",
      url,
    );
    await expect(where.locator("ol > li > blockquote")).toHaveText("Wait");
    return line.innerHTML();
  }

  await ana.say(paste);
  const message = await check(main(bo));
  await startProject(ana);
  await title(ana).fill("Check the archive");
  await description(ana).fill(paste);
  await ana.button("Create ticket").click();
  await expect(ana.heading("Check the archive")).toBeVisible();
  expect(await check(main(ana).locator(".ticket-text"))).toBe(message);
});
