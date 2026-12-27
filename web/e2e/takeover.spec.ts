import { expect, type Page, type Request } from "@playwright/test";
import { startTeam, test } from "./journey";
import { accountButton, openAccount, openHome } from "./menu";
import type { Person } from "./person";
import { missSignOut, signIn, signOut } from "./signing";
import { afterAnswer, afterPaint } from "./wait";

// The tabs of a browser share one sign-in. When someone else signs in in one tab, the others
// still show the person before. They say so, do nothing as the new person, and lose no text.

/** Someone signs out Bo in another tab, and signs in as Ana there. */
async function anaTakesOver(bo: Person) {
  const other = await bo.page.context().newPage();
  await other.goto(new URL("/", bo.page.url()).href);
  await signOut(other);
  await signIn(other, "ana");
  return other;
}
/** What the browser does when someone looks at this tab again. */
const comeBack = (page: Page) =>
  page.evaluate(() => window.dispatchEvent(new Event("focus")));
/** A page that hears nothing new, as if its connection hangs, and nothing from other tabs. */
async function hearNothing(page: Page) {
  await page.routeWebSocket(/\/live/, () => {});
  await missSignOut(page);
}

const signedIn = /^Ana \(ana@example\.com\) signed in to this browser/;

test("Bo's old tab says who signed in, and gives Bo's texts back only to Bo", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  await bo.say("Hello");
  await bo.sees("Hello");
  await bo.message("Hello").hover();
  await bo.message("Hello").getByText("Edit").click();
  await bo.page.getByLabel("Edit message").fill("Hello, edited");
  await bo.writeBox.fill("Half a thought");
  const other = await anaTakesOver(bo);

  await comeBack(bo.page);
  await expect(bo.page.getByText(signedIn)).toBeVisible();
  await expect(bo.page.getByText("Bo has unsent text here.")).toBeVisible();
  await expect(bo.page.getByText("Half a thought")).toHaveCount(0);

  // Ana opens her own page here. She sees none of it.
  await bo.button("Continue as Ana").click();
  await expect(bo.heading("# general")).toBeVisible();
  await expect(bo.writeBox).toHaveValue("");
  await expect(bo.page.getByLabel("Text you didn't save")).toHaveCount(0);

  // Bo signs in in the other tab, and this one becomes Bo's again after asking.
  await signOut(other);
  await signIn(other, "bo");
  await comeBack(bo.page);
  await expect(
    bo.page.getByText(/^Bo \(bo@example\.com\) signed/),
  ).toBeVisible();
  await bo.button("Continue as Bo").click();
  await expect(bo.page.getByLabel("Edit message")).toHaveValue("Hello, edited");
  await expect(bo.writeBox).toHaveValue("Half a thought");
  await expect(bo.button("Discard text")).toBeInViewport(); // also in a long channel
  await bo.button("Discard text").click();
  await expect(bo.page.getByText("Discard 1 unsaved text?")).toBeVisible();
  await bo.button("Keep text").click();
  await expect(bo.page.getByLabel("Edit message")).toHaveValue("Hello, edited");
  await bo.button("Discard text").click();
  await bo.button("Discard text").click();
  await expect(bo.page.getByLabel("Text you didn't save")).toHaveCount(0);
});

test("a message that Bo's old tab couldn't send waits for Bo", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await hearNothing(bo.page);
  await bo.page.route(/\/(members|agents)$/, () => {}); // the names after "@" would tell the page first
  await bo.page.reload();
  await expect(bo.heading("# general")).toBeVisible();
  await anaTakesOver(bo);
  await bo.say("From Bo");
  await expect(bo.page.getByText(signedIn)).toBeVisible();
  await signIn(bo.page, "bo");
  await expect(bo.heading("# general")).toBeVisible(); // where Bo was
  await expect(
    bo.page.getByText("Not sent. You were signed out."),
  ).toBeVisible();
  await ana.page.reload();
  await expect(ana.heading("# general")).toBeVisible();
  await ana.doesNotSee("From Bo");
  await bo.sendAgain();
  await ana.sees("From Bo");
  await expect(ana.message("From Bo")).toContainText("Bo");
});

for (const button of ["Sign out", "Create workspace", "Rename workspace"]) {
  test(`"${button}" in Bo's old tab does nothing as Ana`, async ({ open }) => {
    const bo = await open("Bo");
    await bo.signUp();
    await bo.createWorkspace("Acme");
    const cy = await open("Ana");
    await cy.joinWith(await bo.createInviteLink(), "Acme");
    await hearNothing(bo.page);
    await bo.page.reload(); // the page before already listens
    if (button === "Create workspace") await openHome(bo.page);
    if (button === "Rename workspace")
      await bo.page.getByRole("link", { name: "Workspace settings" }).click();
    if (button === "Sign out") await openAccount(bo.page);
    await expect(bo.button(button)).toBeVisible();

    const other = await bo.page.context().newPage();
    await other.goto(new URL("/", bo.page.url()).href);
    await signOut(other);
    await other.getByLabel("Email").fill("ana@example.com");
    await other.getByLabel("Password").fill("some other random words");
    await other.getByRole("button", { name: "Sign in", exact: true }).click();
    // Signing in leads into her only workspace. Leave it only when that has happened.
    await expect(
      other.getByRole("heading", { name: "# general" }),
    ).toBeVisible();
    await openHome(other);
    await expect(
      other.getByRole("heading", { name: "Welcome, Ana" }),
    ).toBeVisible();

    if (button !== "Sign out") await bo.page.getByLabel("Name").fill("Taken");
    await bo.button(button).click();
    await expect(bo.page.getByText(signedIn)).toBeVisible();
    await other.reload();
    await expect(
      other.getByRole("heading", { name: "Welcome, Ana" }),
    ).toBeVisible();
    await expect(other.getByRole("link", { name: "Taken" })).toHaveCount(0);
  });
}

/** The page hears these answers only after release. Everything else goes on. */
async function holdAnswer(page: Page, which: (request: Request) => boolean) {
  let release = () => {};
  const released = new Promise<void>((go) => {
    release = go;
  });
  let answered = () => {};
  const held = new Promise<void>((go) => {
    answered = go;
  });
  await page.route("**/api/v1/**", async (route) => {
    if (!which(route.request())) return route.fallback();
    const response = await route.fetch();
    answered();
    await released;
    await route.fulfill({ response }).catch(() => {}); // the page may be gone
  });
  const arrive = () => {
    const answer = page.waitForResponse((reply) => which(reply.request()));
    return afterAnswer(page, answer, release);
  };
  return { held, arrive };
}
const asks = (method: string, end: string) => (request: Request) =>
  request.method() === method && request.url().endsWith(end);
const keptText = (page: Page) => page.getByLabel("Text you didn't save");

test("a late answer to Bo's sign-out doesn't close Ana's page", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const signingOut = await holdAnswer(bo.page, asks("DELETE", "/session"));
  await openAccount(bo.page);
  await bo.button("Sign out").click();
  await signingOut.held;
  await comeBack(bo.page);
  await signIn(bo.page, "ana");
  await expect(bo.heading("# general")).toBeVisible();
  await signingOut.arrive();
  await expect(bo.heading("# general")).toBeVisible();
});

test("a late refusal of Bo's request doesn't close Ana's page", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  await hearNothing(bo.page);
  await bo.page.reload();
  await expect(bo.heading("# general")).toBeVisible();
  await anaTakesOver(bo);
  const members = await holdAnswer(bo.page, asks("GET", "/members"));
  await bo.page.getByRole("link", { name: "Members" }).click();
  await members.held;
  await comeBack(bo.page);
  await bo.button("Continue as Ana").click();
  await expect(bo.heading("# general")).toBeVisible(); // her page opens it by itself
  await openHome(bo.page);
  await bo.page.getByLabel("Name").fill("Ana is typing");
  await members.arrive();
  await expect(bo.page.getByLabel("Name")).toHaveValue("Ana is typing");
});

test("a late answer to Bo's form doesn't move Ana's page", async ({ open }) => {
  const { bo } = await startTeam(open);
  await openHome(bo.page);
  const creating = await holdAnswer(bo.page, asks("POST", "/workspaces"));
  await bo.page.getByLabel("Name").fill("Plans");
  await bo.button("Create workspace").click();
  await creating.held;
  const other = await anaTakesOver(bo);
  await comeBack(bo.page);
  await bo.button("Continue as Ana").click();
  await expect(bo.heading("# general")).toBeVisible(); // her page opens it by itself
  await openHome(bo.page);
  await expect(bo.heading("Welcome, Ana")).toBeVisible();
  await creating.arrive();
  await expect(bo.heading("Welcome, Ana")).toBeVisible();

  // It was saved, so Bo doesn't get the name back as unsaved.
  await signOut(other);
  await comeBack(bo.page);
  await signIn(bo.page, "bo");
  await expect(bo.page.getByRole("link", { name: "Plans" })).toBeVisible();
  await expect(keptText(bo.page)).toHaveCount(0);
});

test("a name that turns out to be saved leaves the unsaved texts", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  await bo.page.getByRole("link", { name: "All channels" }).click();
  const creating = await holdAnswer(bo.page, asks("POST", "/channels"));
  await bo.button("Create channel").click();
  await bo.page.getByLabel("Name").fill("plans");
  await bo.button("Create channel").click();
  await creating.held;
  const other = await anaTakesOver(bo);
  await comeBack(bo.page);
  await expect(bo.page.getByText("Bo has unsent text here.")).toBeVisible();
  await signOut(other);
  await signIn(bo.page, "bo");
  await expect(keptText(bo.page)).toBeVisible(); // nobody knows yet
  await creating.arrive();
  await expect(keptText(bo.page)).toHaveCount(0);
});

test("a new workspace is in the list, also after leaving its form", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  await openHome(bo.page);
  const creating = await holdAnswer(bo.page, asks("POST", "/workspaces"));
  await bo.page.getByLabel("Name").fill("Plans");
  await bo.button("Create workspace").click();
  await creating.held;
  await bo.page.getByRole("link", { name: "Acme" }).first().click();
  await expect(bo.heading("# general")).toBeVisible();
  await creating.arrive();
  await expect(bo.heading("# general")).toBeVisible(); // it doesn't pull Bo away
  await expect(
    bo.page.getByRole("combobox", { name: "Workspace" }),
  ).toContainText("Plans");
});

test("a late answer to leaving a workspace doesn't move Ana's page", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "Members" }).click();
  await ana.button("Make owner Bo").click();
  await ana.button("Make owner Bo").click(); // confirm
  await bo.page.getByRole("link", { name: "Members" }).click();
  const leaving = await holdAnswer(
    bo.page,
    (request) =>
      request.method() === "DELETE" && request.url().includes("/members/"),
  );
  await bo.button("Leave workspace").click();
  await bo.button("Leave workspace").click();
  await leaving.held;
  await anaTakesOver(bo);
  await comeBack(bo.page);
  await bo.button("Continue as Ana").click();
  await expect(bo.heading("# general")).toBeVisible();
  await leaving.arrive();
  await expect(bo.heading("# general")).toBeVisible();
});

test("someone who takes over an invite link keeps the invitation", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await openHome(ana.page);
  await ana.createWorkspace("Beta");
  const link = new URL(await ana.createInviteLink());
  await bo.page.goto(link.pathname + link.hash);
  await expect(bo.heading("Join Beta")).toBeVisible();
  await anaTakesOver(bo);
  await comeBack(bo.page);
  await bo.button("Continue as Ana").click();
  await expect(bo.page.getByText("You'll join as Ana")).toBeVisible();
  await expect(bo.heading("Join Beta")).toBeVisible();
});

test("choosing to sign out throws the unsent text away", async ({ open }) => {
  const { bo } = await startTeam(open);
  await missSignOut(bo.page);
  await bo.page.reload();
  await bo.writeBox.fill("Half a thought");
  await openAccount(bo.page);
  await bo.button("Sign out").click();
  await expect(bo.button("Stay signed in")).toBeFocused();
  await bo.button("Stay signed in").click();
  await expect(accountButton(bo.page)).toBeFocused();
  await expect(bo.writeBox).toHaveValue("Half a thought");
  await signOut(bo.page, true);
  await signIn(bo.page, "bo");
  await expect(bo.writeBox).toHaveValue("");

  // Also if someone else is signed in by then.
  await openHome(bo.page);
  await bo.page.getByLabel("Name").fill("Half a name");
  const other = await anaTakesOver(bo);
  await openAccount(bo.page);
  await bo.button("Sign out").click();
  await bo.button("Sign out anyway").click();
  await expect(bo.page.getByText(signedIn)).toBeVisible();
  await expect(bo.page.getByText("unsent text")).toHaveCount(0);
  await signIn(bo.page, "bo");
  await expect(bo.heading("# general")).toBeVisible();
  await expect(keptText(bo.page)).toHaveCount(0);

  // Ana was signed out, as the note promised.
  await comeBack(other);
  await expect(
    other.getByRole("button", { name: "Continue as Bo" }),
  ).toBeVisible();
});

test("a text that comes back after another page doesn't speak of signing out", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  await openHome(bo.page);
  await bo.createWorkspace("Beta"); // so signing in leads to Home
  await bo.page.goto("/forgot-password");
  await bo.page.getByRole("link", { name: "Back to signing in" }).click();
  await bo.page.getByLabel("Name").fill("Half a name");
  await bo.page.goBack();
  await expect(bo.heading("Forgot your password?")).toBeVisible();
  await bo.page.goForward();
  await expect(keptText(bo.page)).toBeVisible();
  await expect(keptText(bo.page).getByLabel("Name")).toHaveValue("Half a name");
  await expect(keptText(bo.page)).not.toContainText("signed out");
});

test("a page that closes by itself is read aloud once, from its heading", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  await hearNothing(bo.page);
  await bo.page.reload();
  await expect(bo.heading("# general")).toBeVisible();
  await bo.writeBox.focus();
  await anaTakesOver(bo);
  // Remembers every text that a screen reader would read by itself.
  await bo.page.evaluate(() => {
    const read: string[] = [];
    Object.assign(window, { read });
    new MutationObserver(() => {
      const text = document.querySelector("[role=alert]")?.textContent;
      if (text && read.at(-1) !== text) read.push(text);
    }).observe(document.body, { childList: true, subtree: true });
  });
  await bo.say("From Bo");
  await expect(bo.page.getByText(signedIn)).toBeVisible();
  await expect(bo.heading("Sign in")).toBeFocused();
  await afterPaint(bo.page);
  const read = await bo.page.evaluate(
    () => (window as { read?: string[] }).read,
  );
  expect(read).toHaveLength(1);
  expect(read?.[0]).toMatch(signedIn);
});
