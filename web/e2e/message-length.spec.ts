import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";

test("New messages and edits count only the text the server keeps", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const requests: string[] = [];
  page.on("request", (request) => {
    if (
      /\/messages(\/[^/]+)?$/.test(request.url()) &&
      ["POST", "PATCH"].includes(request.method())
    )
      requests.push(request.method());
  });

  for (const editing of [false, true]) {
    if (editing) await ana.button("Edit").click();
    const box = editing ? page.getByLabel("Edit message") : ana.writeBox;
    const full = (editing ? "b" : "a").repeat(10_000);
    const long = `\n${full}x  `;
    await box.fill(long);
    if (editing) {
      await box.dispatchEvent("keydown", { key: "Escape", isComposing: true });
      await expect(box).toHaveValue(long);
    }
    await box.press("Enter");
    await expect(page.getByRole("alert")).toHaveText(
      "That's 10,001 characters. A message can have 10,000.",
    );
    await expect(box).toHaveValue(long);
    expect(requests).toEqual(editing ? ["POST"] : []);

    await box.fill(`\n${full}  `);
    await box.press("Enter");
    await expect(bo.page.getByRole("main")).toContainText(full);
  }
  expect(requests).toEqual(["POST", "PATCH"]);
});
