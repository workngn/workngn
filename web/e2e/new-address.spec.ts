import { expect } from "@playwright/test";
import { connectComputer, link, main } from "./agentPages";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { threadsOf } from "./thread";

const previous = "http://192.168.1.20:8080";

// The built server supplies this in the head. The test page runs under Vite.
async function afterMove({ page }: Person) {
  await page.evaluate((address) => {
    const meta = document.createElement("meta");
    meta.name = "previous-public-url";
    meta.content = address;
    document.head.append(meta);
  }, previous);
}

test("an old message link opens in the same tab", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await afterMove(bo);
  await ana.say("The original plan");
  const row = threadsOf(ana).inChannel("The original plan");
  await expect(row).toBeVisible();
  await ana.page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: {
        writeText: async (text: string) => {
          document.documentElement.dataset.copied = text;
        },
      },
      configurable: true,
    });
  });
  await row.hover();
  await row.getByRole("button", { name: "Copy link" }).click();
  await expect(row.getByRole("status")).toHaveText("Copied.");
  const address = await ana.page.evaluate(
    () => document.documentElement.dataset.copied ?? "",
  );
  const target = new URL(address);
  await ana.say(address.replace(target.origin, previous));
  const old = main(bo).getByRole("link", { name: "Message in # general" });
  await expect(old).toBeVisible();
  await old.press("Enter");
  await expect(threadsOf(bo).inChannel("The original plan")).toBeFocused();
  await expect(bo.page).toHaveURL(address);
  expect(bo.page.context().pages()).toHaveLength(1);
});

test("an offline computer shows how to change servers", async ({
  open,
  newRunner,
}) => {
  const { ana } = await startTeam(open);
  await afterMove(ana);
  const runner = newRunner();
  await connectComputer(ana, runner);
  await link(ana, "See all computers").click();
  await expect(ana.heading("Computers")).toBeVisible();
  await expect(main(ana)).toContainText("Online");
  await runner.close();
  await expect(main(ana)).toContainText("Offline");
  await expect(main(ana)).toContainText(`If the runner still uses ${previous}`);
  await expect(main(ana)).toContainText(
    `Connect it again at ${new URL(ana.page.url()).origin}`,
  );
});
