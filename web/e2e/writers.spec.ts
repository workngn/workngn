import { expect, type Page } from "@playwright/test";
import { startTeam, test } from "./journey";
import { accountButton } from "./menu";
import type { Person } from "./person";
import { missSignOut, signIn, signOut } from "./signing";
import { threadsOf } from "./thread";
import { afterAnswer } from "./wait";

// What one person wrote is never sent as someone else, whoever signs in to the same browser.

/** The server saves what the page sends, but the page hears so only after "answer". */
async function holdAnswers(page: Page) {
  let answer = () => {};
  const held = new Promise<void>((go) => {
    answer = go;
  });
  let saved = () => {};
  const firstSaved = new Promise<void>((go) => {
    saved = go;
  });
  await page.route(/\/(messages|replies)$/, async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    const response = await route.fetch();
    saved();
    await held;
    await route.fulfill({ response }).catch(() => {}); // the page may be gone
  });
  return { answer, firstSaved };
}

/** A page of Bo that hears nothing new, as if its connection hangs, and nothing from other tabs. */
async function hearNothing(page: Page) {
  await page.routeWebSocket(/\/live/, () => {});
  await missSignOut(page);
}

async function expectOnly(ana: Person, texts: string[], not: string[]) {
  await ana.page.reload();
  for (const text of texts) await ana.sees(text);
  for (const text of not)
    await expect(ana.page.getByText(text, { exact: true })).toHaveCount(0);
}

for (const place of ["channel", "thread"] as const) {
  test(`what Bo left waiting in a ${place} isn't sent as the next person`, async ({
    open,
  }) => {
    const { ana, bo } = await startTeam(open);
    const bos = threadsOf(bo);
    await ana.say("Lunch?");
    await bo.sees("Lunch?");
    if (place === "thread") await bos.open("Lunch?");
    const say = place === "thread" ? (t: string) => bos.reply(t) : bo.say;
    const { answer, firstSaved } = await holdAnswers(bo.page);
    const sent: string[] = [];
    bo.page.on("request", (request) => sent.push(request.postData() ?? ""));
    await say("First of Bo");
    await say("Second of Bo");
    await firstSaved;
    await signOut(bo.page, true);
    await signIn(bo.page, "ana"); // Ana at Bo's computer
    await expect(bo.heading("# general")).toBeVisible();
    await afterAnswer(
      bo.page,
      bo.page.waitForResponse(
        (reply) =>
          reply.request().method() === "POST" &&
          /\/(messages|replies)$/.test(reply.url()),
      ),
      answer,
    );

    // It never even leaves the page. The server would refuse it too, but only as a second guard.
    expect(sent.filter((body) => body.includes("First of Bo"))).toHaveLength(1);
    expect(sent.filter((body) => body.includes("Second of Bo"))).toEqual([]);
    // The next person doesn't see it, and stays signed in.
    await expect(bo.page.getByText("Second of Bo")).toHaveCount(0);
    await expect(accountButton(bo.page)).toBeVisible();
    await expectOnly(ana, ["Lunch?"], ["Second of Bo"]);
    if (place === "thread") {
      const anas = threadsOf(ana);
      await anas.open("Lunch?");
      await expect(anas.inThread("First of Bo")).toHaveCount(1);
      await expect(anas.inThread("Second of Bo")).toHaveCount(0);
    } else {
      await expect(ana.message("First of Bo")).toHaveCount(1);
    }
  });
}

test("a late answer for Bo doesn't sign the next person out", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open);
  let answer = () => {};
  const held = new Promise<void>((go) => {
    answer = go;
  });
  await bo.page.route(/\/messages$/, async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    await held;
    const json = { code: "not_signed_in", message: "You're not signed in." };
    await route.fulfill({ status: 401, json });
  });
  const late = bo.page.waitForResponse((response) => response.status() === 401);
  await bo.say("Too late");
  await expect(bo.page.getByText("Sending…")).toBeVisible();
  await signOut(bo.page, true);
  await signIn(bo.page, "ana");
  await afterAnswer(bo.page, late, answer);
  await expect(accountButton(bo.page)).toBeVisible();
});

for (const what of ["a new message", "a waiting message", "a deletion"]) {
  test(`${what} in Bo's tab isn't sent as the person in another tab`, async ({
    open,
  }) => {
    const { ana, bo } = await startTeam(open);
    await bo.say("Old one");
    await ana.sees("Old one");
    await hearNothing(bo.page);
    await bo.page.route(/\/(members|agents)$/, () => {}); // the names after "@" would tell the page first
    await bo.page.reload();
    await bo.sees("Old one");
    const { answer, firstSaved } =
      what === "a waiting message"
        ? await holdAnswers(bo.page)
        : { answer: () => {}, firstSaved: undefined };
    if (firstSaved) {
      await bo.sayAll(["First of Bo", "Second of Bo"]);
      await firstSaved;
    }

    const other = await bo.page.context().newPage();
    await other.goto(new URL("/", bo.page.url()).href);
    await signOut(other);
    await signIn(other, "ana");
    await expect(bo.heading("# general")).toBeVisible(); // still Bo's page

    if (what === "a new message") await bo.say("Second of Bo");
    if (what === "a deletion") {
      await bo.message("Old one").hover();
      await bo.message("Old one").getByText("Delete").click();
      await bo.button("Delete message").click();
    }
    answer();
    await expect(bo.page.getByLabel("Password")).toBeVisible(); // Bo has to sign in again
    await expectOnly(ana, ["Old one"], ["Second of Bo"]);
    await expect(accountButton(other)).toBeVisible();
  });
}
