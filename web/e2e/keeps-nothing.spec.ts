import { expect } from "@playwright/test";
import { test } from "./journey";
import { openProject, startProject, title } from "./ticketing";

function restrict(mode: string) {
  if (mode === "emptied") {
    localStorage.clear();
    sessionStorage.clear();
  } else if (mode === "full") {
    Storage.prototype.setItem = () => {
      throw new DOMException("Full", "QuotaExceededError");
    };
  } else {
    for (const key of ["localStorage", "sessionStorage"])
      Object.defineProperty(window, key, {
        configurable: true,
        get() {
          throw new DOMException("Blocked", "SecurityError");
        },
      });
  }
}

for (const mode of ["refused", "noon", "full", "emptied"]) {
  test(`messages and tickets with storage ${mode}`, async ({ open }) => {
    const ana = await open("Ana");
    const { page, writeBox } = ana;
    const errors: string[] = [];
    page.on("pageerror", (error) => errors.push(error.message));
    if (mode !== "noon") await page.addInitScript(restrict, mode);
    const requests = new Map<string, number>();
    page.on("request", (request) => {
      const path = new URL(request.url()).pathname;
      if (!path.startsWith("/api/")) return;
      const key = `${request.method()} ${path}`;
      requests.set(key, (requests.get(key) ?? 0) + 1);
    });
    await ana.signUp();
    await ana.createWorkspace("Acme");
    await writeBox.fill("Before lunch");
    await startProject(ana);
    await title(ana).fill("Check the cart");
    if (mode === "noon") {
      await page.addInitScript(restrict, mode);
      await page.evaluate(restrict, mode);
    }
    const general = async () => {
      await page.getByRole("link", { name: /^# general/ }).click();
      await expect(ana.heading("# general")).toBeVisible();
    };
    await general();
    await expect(writeBox).toHaveValue("Before lunch");
    const note = page.getByText("This draft is only in this tab.");
    await expect(note).toBeVisible();
    await writeBox.fill("After lunch");
    await openProject(ana);
    await expect(title(ana)).toHaveValue("Check the cart");
    await title(ana).fill("Check the cart again");
    await general();
    await expect(writeBox).toHaveValue("After lunch");
    await writeBox.press("Enter");
    await ana.sees("After lunch");
    await ana.hasSentAll();
    await openProject(ana);
    await expect(title(ana)).toHaveValue("Check the cart again");
    await ana.button("Create ticket").click();
    await expect(ana.heading("Check the cart again")).toBeVisible();
    await general();
    await writeBox.fill("Before closing");
    await page.reload();
    await expect(ana.heading("# general")).toBeVisible();
    await expect(writeBox).toHaveValue("");
    await ana.sees("After lunch");
    expect(errors).toEqual([]);
    // Only one message was sent, even with a reload. Repeated reads must also stop.
    expect(
      [...requests].filter(
        ([key]) => key.startsWith("POST ") && key.endsWith("/messages"),
      ),
    ).toEqual([[expect.any(String), 1]]);
    for (const [key, count] of requests) expect(count, key).toBeLessThan(20);
  });
}
