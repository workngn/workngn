import { expect } from "@playwright/test";
import { fits, link, main } from "./agentPages";
import { test } from "./journey";
import { openMenu } from "./menu";
import type { Person } from "./person";

/** Loads the page again, now inside the app, and goes to the page for connecting. */
async function openConnect(person: Person) {
  await person.page.reload();
  await openMenu(person.page); // closed on a phone
  await link(person, "Computers").click();
  await link(person, "Connect a computer").click();
}

// The desktop app itself isn't here. This plays its part, with the real runner behind it. The Desktop
// team tests the app's own window.
test("inside the desktop app, one button connects this computer", async ({
  open,
  newRunner,
}) => {
  const ana = await open("Ana", { phone: true });
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const runner = newRunner();
  const about = { version: "1", connected: false, canConnect: true };
  let tries = 0;
  await ana.page.exposeFunction("playApp", async (request: string) => {
    if (request === "about") return { answer: about };
    if (request !== "connect") return { problem: "unknown request" };
    tries++;
    return tries === 1
      ? { problem: "This isn't possible now. The app shows the reason." }
      : { answer: { code: await runner.startConnecting(), secondsLeft: 600 } };
  });
  await ana.page.addInitScript(() => {
    const page = window as unknown as {
      playApp: (
        request: string,
      ) => Promise<{ answer?: unknown; problem?: string }>;
      __TAURI_INTERNALS__: unknown;
    };
    page.__TAURI_INTERNALS__ = {
      invoke: async (request: string) => {
        const { answer, problem } = await page.playApp(request);
        if (problem) throw problem;
        return answer;
      },
    };
  });
  await openConnect(ana);

  await expect(ana.heading("Connect this computer")).toBeFocused();
  await expect(main(ana)).toContainText("can include source code");
  await fits(ana);
  expect(tries, "without a click").toBe(0);
  const connect = ana.button("Connect this computer");
  await connect.click();
  await expect(main(ana)).toContainText("The app shows the reason.");

  await connect.click();
  await expect(ana.heading("Now answer in the app's window")).toBeFocused();
  await runner.answer("no");
  await expect(ana.heading("The answer was no")).toBeVisible();
  await expect(main(ana)).not.toContainText("command"); // there is no terminal
  await runner.hasEnded();
  await ana.button("Try again").click();

  await connect.click();
  await runner.answer("yes");
  await expect(main(ana)).toContainText("is connected");
  await expect(main(ana)).toContainText("while the app is open");
  about.connected = true;

  // Now only another computer can be connected, with a code as in a browser.
  await link(ana, "See all computers").click();
  await expect(main(ana)).toContainText("Online");
  await link(ana, "Connect a computer").click();
  await expect(ana.page.getByLabel("Code")).toBeVisible();
  await expect(connect).toHaveCount(0);
});

test("inside the app, another computer still connects with a code", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.page.addInitScript(() => {
    (
      window as unknown as { __TAURI_INTERNALS__: unknown }
    ).__TAURI_INTERNALS__ = {
      invoke: async () => ({ connected: false, canConnect: true }),
    };
  });
  await openConnect(ana);
  await ana.button("Connect another computer").click();
  await expect(ana.heading("Connect a computer")).toBeFocused();
  await expect(ana.page.getByLabel("Code")).toBeVisible();
});

test("an app that cannot connect here still offers the terminal steps", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await ana.page.addInitScript(() => {
    (
      window as unknown as { __TAURI_INTERNALS__: unknown }
    ).__TAURI_INTERNALS__ = {
      invoke: async () => ({ connected: false, canConnect: false }),
    };
  });
  await openConnect(ana);
  await expect(ana.heading("Connect a computer")).toBeFocused();
  await expect(ana.button("Connect this computer")).toHaveCount(0);
  await expect(main(ana)).toContainText("workngn-runner connect");
  await expect(ana.page.getByLabel("Code")).toBeVisible();
});
