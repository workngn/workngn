import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import { serverPort } from "./worker";

// The other tests get the page from a program for tests. Here the server sends it, with the security
// policy that people really have.
const address = `http://127.0.0.1:${serverPort}`;
test.use({ baseURL: address });

test("one program is the server and the page @webkit", async ({ open }) => {
  const refused: string[] = [];
  const watched = async (name: string) => {
    const person = await open(name);
    await person.page.exposeFunction("tellRefused", (what: string) => {
      refused.push(`${name}: ${what}`);
    });
    await person.page.addInitScript(() => {
      const page = window as unknown as { tellRefused(what: string): void };
      document.addEventListener("securitypolicyviolation", (event) =>
        page.tellRefused(`${event.violatedDirective} ${event.blockedURI}`),
      );
    });
    return person;
  };
  const { ana, bo } = await startTeam(watched);

  // Live updates, and a list whose numbers set a style of their own.
  await ana.say("9. nine\n10. ten");
  await expect(bo.page.getByText("ten", { exact: true })).toBeVisible();
  await bo.say("I see it");
  await ana.sees("I see it");

  // The address of a channel works by itself, and the page is looked up again each time.
  expect(new URL(ana.page.url()).origin).toBe(address);
  const again = await ana.page.reload();
  expect(again?.status()).toBe(200);
  expect(again?.headers()["cache-control"]).toBe("no-cache");
  await ana.sees("I see it");

  // Other pages, with the pictures and the fonts.
  for (const link of ["Inbox", "Agents", "Workspace settings"]) {
    await ana.page.getByRole("link", { name: link }).first().click();
    await expect(ana.page.getByRole("heading").first()).toBeVisible();
  }
  await ana.page.evaluate(() => document.fonts.ready);
  // The write box shows a picture from the page's own memory before it is uploaded.
  await ana.page.evaluate(async () => {
    const drawing = document.createElement("canvas");
    const file = await new Promise<Blob | null>((done) => drawing.toBlob(done));
    const picture = new Image();
    picture.src = URL.createObjectURL(file as Blob);
    await picture.decode(); // fails if the policy refuses it
  });
  expect(refused, "what the policy refused").toEqual([]);

  // The policy works: a script that someone slipped into the page doesn't run.
  await ana.page.evaluate(() => {
    const script = document.createElement("script");
    script.textContent = "document.title = 'changed'";
    document.body.append(script);
  });
  await expect.poll(() => refused.length).toBe(1);
  expect(await ana.page.title()).not.toBe("changed");
});
