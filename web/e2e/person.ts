import { expect, type Page } from "@playwright/test";
import type { Cable } from "./cable";
import { pageAddress } from "./worker";

export type Person = ReturnType<typeof createPerson>;

/** What someone does and sees in their own browser. They find things by role and visible text. */
export function createPerson(
  name: string,
  page: Page,
  cable?: Cable,
  setupCode: () => string | undefined = () => undefined,
  phone = false,
) {
  const heading = (text: string) =>
    page.getByRole("heading", { name: text, exact: true });
  const button = (text: string) => {
    const exact = page.getByRole("button", { name: text, exact: true });
    if (!["Try again", "Discard", "Discard message"].includes(text))
      return exact;
    // Only an unsent message adds its first words after these buttons.
    const name = new RegExp(`^${text}: .+`);
    return exact.or(page.locator(".unsent").getByRole("button", { name }));
  };
  const writeBox = page.getByRole("textbox", { name: "Message #general" });
  const sending = page.getByText("Sending…");
  const tryAgain = button("Try again");

  /** The line with this text, with its author, time and buttons. */
  const message = (text: string) => {
    const words = text.split(" ").map((word) => word.replace(/\W/g, "\\$&"));
    // A new line counts as a space.
    const whole = new RegExp(`^${words.join("\\s+")}( \\(edited\\))?$`);
    return page.getByRole("listitem").filter({ has: page.getByText(whole) });
  };

  async function fillIn(password: string) {
    await page.getByLabel("Name").fill(name);
    await page.getByLabel("Email").fill(`${name.toLowerCase()}@example.com`);
    await page.getByLabel("Password").fill(password);
  }

  async function ask(
    method: "GET" | "POST" | "PATCH" | "PUT" | "DELETE",
    path: string,
    data?: object,
  ) {
    const answer = await page
      .context()
      .request.fetch(`${pageAddress}/api/v1${path}`, { method, data });
    if (!answer.ok())
      throw new Error(`${method} ${path}: ${await answer.text()}`);
    return answer.status() === 204 ? undefined : answer.json();
  }

  async function say(text: string) {
    await writeBox.fill(text);
    if (phone) await button("Send").tap();
    else await writeBox.press("Enter");
    if (text.includes("<@channel>")) await button("Tell everyone").click();
  }

  return {
    name,
    page,
    heading,
    button,
    message,
    writeBox,

    setupCode,
    /** Sends a request from this person's browser, without a page. It fails unless that worked. */
    ask,
    /** Creates the account without a page, and stays signed in. */
    async createAccount(more: { setupCode?: string; invitation?: string }) {
      const email = `${name.toLowerCase()}@example.com`;
      const password = more.invitation
        ? "some other random words"
        : "a few random words";
      await ask("POST", "/accounts", { name, email, password, ...more });
    },
    /** Opens the address of #general. */
    async arriveAt(path: string) {
      await page.goto(cable ? cable.address + path : path);
      await expect(heading("# general")).toBeVisible();
    },

    /** Creates the first account of a new server. */
    async signUp() {
      await page.goto("/"); // a server without any account starts with creating one
      await expect(heading("Create an account")).toBeVisible();
      await page.getByLabel("Setup code").fill(setupCode() ?? "");
      await fillIn("a few random words");
      await button("Create account").click();
      await expect(heading(`Welcome, ${name}`)).toBeVisible();
    },
    async createWorkspace(workspace: string) {
      await page.getByLabel("Name").fill(workspace);
      await button("Create workspace").click();
      await expect(heading("Example: small shop")).toBeVisible();
      await page.getByRole("link", { name: "Go to # general" }).click();
      await expect(heading("# general")).toBeVisible();
    },
    async createInviteLink() {
      await page.getByRole("link", { name: "Members" }).click();
      await button("Create invite link").click();
      const link = await page.getByLabel("New invite link").inputValue();
      await page.getByRole("link", { name: "# general" }).click();
      await expect(heading("# general")).toBeVisible();
      return link;
    },
    /** Opens an invite link without having an account, and creates one. */
    async joinWith(link: string, workspace: string) {
      const { pathname, hash } = new URL(link);
      // A person with a cable reaches the same page at the cable's address.
      await page.goto(cable ? cable.address + pathname + hash : link);
      await expect(heading(`Join ${workspace}`)).toBeVisible();
      await fillIn("some other random words");
      await button("Create account and join").click();
      await expect(heading("# general")).toBeVisible();
    },

    /** Signs in to an account that exists, on another device. */
    async signIn(password: string) {
      await page.goto("/");
      await page.getByLabel("Email").fill(`${name.toLowerCase()}@example.com`);
      await page.getByLabel("Password").fill(password);
      await button("Sign in").click();
      await expect(heading("# general")).toBeVisible();
    },

    say,
    async sayAll(texts: string[]) {
      for (const text of texts) await say(text);
    },
    /** Saves many messages without typing them: in the open thread, or else in the channel. */
    async saveAll(texts: string[]) {
      await page.evaluate(async (all) => {
        const [, workspace, channel, thread] =
          /^\/w\/([^/]+)\/c\/([^/]+)(?:\/t\/([^/]+))?$/.exec(
            location.pathname,
          ) ?? [];
        if (!channel) throw new Error(`No channel at ${location.pathname}`);
        const me = await (await fetch("/api/v1/me")).json();
        const messages = `/api/v1/workspaces/${workspace}/channels/${channel}/messages`;
        for (const text of all) {
          const answer = await fetch(
            thread ? `${messages}/${thread}/replies` : messages,
            {
              method: "POST",
              headers: {
                "Content-Type": "application/json",
                "Workbench-Account": me.id,
              },
              body: JSON.stringify({ id: crypto.randomUUID(), text }),
            },
          );
          if (!answer.ok) throw new Error(`Not saved: ${answer.status}`);
        }
      }, texts);
    },
    async sees(text: string) {
      await expect(message(text), `${name} sees "${text}"`).toHaveCount(1);
    },
    async doesNotSee(text: string) {
      await expect(message(text), `${name} doesn't see "${text}"`).toHaveCount(
        0,
      );
    },
    /** Waits until the server has saved everything this person wrote. */
    async hasSentAll() {
      await expect(sending, `${name} has nothing left to send`).toHaveCount(0);
      await expect(tryAgain, `everything ${name} wrote was sent`).toHaveCount(
        0,
      );
    },
    /** Presses "Try again" until nothing is unsent. */
    async sendAgain() {
      await expect(async () => {
        await expect(sending).toHaveCount(0);
        // A message can still arrive by itself, if only the server's answer was lost.
        // The box to write in can cover the last button, but the keyboard always reaches it.
        while (await tryAgain.count())
          await tryAgain.first().press("Enter", { timeout: 1000 });
        await expect(sending).toHaveCount(0);
        expect(await tryAgain.count()).toBe(0);
      }, `${name} can send everything again`).toPass({ timeout: 20_000 });
    },

    /** Loads the channel's whole history. */
    async showAll() {
      const earlier = button("Show earlier messages");
      const lines = page.getByRole("main").getByRole("listitem");
      await expect(lines).not.toHaveCount(0);
      while (await earlier.count()) {
        const before = await lines.count();
        await earlier.click();
        await expect(lines).not.toHaveCount(before);
      }
    },

    /**
     * Pulls out the network cable, at once or just before the server's next answer arrives.
     * "noticed" says whether the computer tells the browser.
     */
    async loseConnection(when: "now" | "before an answer", noticed: boolean) {
      if (!cable) throw new Error(`${name} has no cable. Open them with one.`);
      if (when === "now") cable.pullOut();
      else await cable.pullOutBeforeAnswer();
      if (noticed) await page.context().setOffline(true);
    },
    async getConnectionBack() {
      cable?.plugIn();
      await page.context().setOffline(false);
    },
  };
}
