import { expect, type Page } from "@playwright/test";
import { request } from "./aiHelp";
import { type FakeAI, goodKey, startFakeAI } from "./aiService";
import { startTeam, test as withoutAI } from "./journey";
import type { Person } from "./person";

const test = withoutAI.extend<{ fake: FakeAI }>({
  // biome-ignore lint/correctness/noEmptyPattern: Playwright insists on it
  fake: async ({}, use) => {
    const fake = await startFakeAI();
    await use(fake);
    await fake.close();
  },
  settings: async ({ fake }, use) =>
    use({
      SECRETS_KEY: "A".repeat(43), // a key of zeros, only for these tests
      AI_LOCAL_SERVICES: fake.address,
    }),
});

/** The page has no line in the menu yet, so people open its address. */
async function openAIHelp({ page, heading }: Person) {
  await page.goto(`${new URL(page.url()).pathname.split("/c/")[0]}/ai`);
  await expect(heading("AI help")).toBeVisible();
}

/** Nobody but the owner knows what a compatible service costs. */
async function enterPrice(
  { page, button }: Person,
  sent: string,
  answers: string,
) {
  await page.getByLabel("Price for a million tokens sent").fill(sent);
  await page.getByLabel("Price for a million tokens in answers").fill(answers);
  await button("Save price").click();
}

/** Sends the next change to the server, but holds back its answer until the test lets go. */
async function holdChange(page: Page, address: string) {
  let letGo = () => {};
  const released = new Promise<void>((done) => {
    letGo = done;
  });
  let saved = () => {};
  const isSaved = new Promise<void>((done) => {
    saved = done;
  });
  await page.route(
    address,
    async (route) => {
      const response = await route.fetch();
      saved();
      await released;
      await route.fulfill({ response });
    },
    { times: 1 },
  );
  return { isSaved, letGo };
}

test("an owner connects a service, tests it, replaces its key and removes it", async ({
  open,
  fake,
  server,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page, button } = ana;
  const name = `${fake.address}/v1`;
  await openAIHelp(ana);
  await expect(page).toHaveTitle("AI help in Acme – Workngn");

  await button("Connect a service").click();
  await expect(page.getByText("Anthropic doesn't use the text")).toBeVisible();
  await page
    .getByLabel("Service", { exact: true })
    .selectOption("Compatible service");
  const address = page.getByLabel("Address");
  await address.fill("http://169.254.169.254/v1");
  await button("Connect this service").click();
  await expect(page.getByRole("alert")).toContainText(
    "The server may not connect to this address",
  );
  await address.fill(`http://${name}`);
  await page.getByLabel("Key, if").fill("a-wrong-key");
  await button("Connect this service").click();
  await expect(page.getByText(`You connected ${name}.`)).toBeVisible();
  await expect(page.getByText("Not tested")).toBeVisible();

  // The wrong key, and why it fails.
  await button(`Test ${name}`).click();
  await expect(page.getByRole("alert")).toContainText(
    `${name} refused the key. Check that you copied all of it`,
  );
  await expect(page.getByText("You connected")).toHaveCount(0);
  await expect(page.getByText("Doesn't work")).toBeVisible();

  // The right one.
  await button(`Replace key of ${name}`).click();
  await expect(address).toHaveValue(`http://${name}`);
  await page.getByLabel("Key, if").fill(goodKey);
  await button(`Replace key of ${name}`).click();
  await expect(page.getByText("Not tested")).toBeVisible();
  await button(`Test ${name}`).click();
  await page.getByLabel("Model to test").selectOption("only-pictures");
  await enterPrice(ana, "0", "0");
  await button("Ask this model").click();
  await expect(page.getByRole("alert")).toContainText("choose another model");
  await page.getByLabel("Model to test").selectOption("small");
  await expect(button("Ask this model")).toHaveCount(0);
  await enterPrice(ana, "1", "5");
  await button("Ask this model").click();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();

  // Another page of an owner replaces the key. This one forgets the old key's models.
  await page.evaluate(async (key) => {
    const me = await (await fetch("/api/v1/me")).json();
    const headers = {
      "Content-Type": "application/json",
      "Workbench-Account": me.id,
    };
    const all = `${location.pathname.replace("/w/", "/api/v1/workspaces/")}/services`;
    const { services } = await (await fetch(all, { headers })).json();
    const { id, address } = services[0];
    await fetch(`${all}/${id}`, {
      method: "PUT",
      headers,
      body: JSON.stringify({ address, key }),
    });
  }, goodKey);
  await expect(page.getByLabel("Model to test")).toHaveCount(0);
  await expect(page.getByText("Not tested")).toBeVisible();
  await button(`Test ${name}`).click();
  await page.getByLabel("Model to test").selectOption("small");
  await button("Ask this model").click();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();
  await page.reload();
  await expect(page.getByText("Works", { exact: true })).toBeVisible();
  await expect(page.getByText("Last tried with small")).toBeVisible();
  expect(await page.content()).not.toContain(goodKey);

  // In a second tab, she has to wait until the test in this one ends.
  const goOn = fake.hold();
  await button(`Test ${name}`).click();
  await expect(button(`Asking ${name}…`)).toBeVisible();
  const tab = await page.context().newPage();
  await tab.goto(page.url());
  await tab.getByRole("button", { name: `Test ${name}` }).click();
  await expect(tab.getByRole("alert")).toHaveText(
    "You already have a test running. Wait until it ends, then try again.",
  );
  goOn();
  await expect(page.getByLabel("Model to test")).toBeVisible();
  await tab.getByRole("button", { name: `Test ${name}` }).click();
  await expect(tab.getByLabel("Model to test")).toBeVisible();
  await tab.close();

  // Bo is a member, and sees none of this.
  await openAIHelp(bo);
  await expect(bo.page.getByText("Only owners of Acme can")).toBeVisible();
  await expect(bo.page.getByText("AI help is off")).toBeVisible();
  await expect(bo.page.getByText(name)).toHaveCount(0);

  // Both open pages say it when an owner turns summaries on.
  const summaries = (method: string) =>
    page.evaluate(async (method) => {
      const me = await (await fetch("/api/v1/me")).json();
      const headers = {
        "Content-Type": "application/json",
        "Workbench-Account": me.id,
      };
      const ai = location.pathname.replace("/w/", "/api/v1/workspaces/");
      const { services } = await (
        await fetch(`${ai}/services`, { headers })
      ).json();
      const body =
        method === "PUT"
          ? JSON.stringify({ serviceId: services[0].id, model: "small" })
          : undefined;
      const { status } = await fetch(`${ai}/summaries`, {
        method,
        headers,
        body,
      });
      return status;
    }, method);
  expect(await summaries("PUT")).toBe(204);
  for (const one of [page, bo.page]) {
    await expect(
      one.getByText(
        `names of their writers and of attached files go to ${name} (model small).`,
      ),
    ).toBeVisible();
    await expect(one.getByText(/AI (summaries are|help is) off/)).toHaveCount(
      0,
    );
  }
  expect(await summaries("DELETE")).toBe(204);
  for (const one of [page, bo.page])
    await expect(one.getByText(/AI (summaries are|help is) off/)).toBeVisible();

  await button(`Remove ${name}`).click();
  await expect(
    page.getByText(`Remove ${name} for everyone in this workspace?`),
  ).toBeVisible();
  await button(`Keep ${name}`).press("Escape");
  await expect(button(`Remove ${name}`)).toBeFocused();
  await button(`Remove ${name}`).press("Enter");
  await expect(button(`Keep ${name}`)).toBeFocused();
  await button(`Remove ${name}`).click();
  await expect(page.getByText("No service is connected")).toBeVisible();
  await expect(ana.heading("AI help")).toBeFocused();
  expect(server.log()).not.toContain(goodKey);
  expect(server.log()).not.toContain("a-wrong-key");
});

test("a late answer never closes or changes another form", async ({
  open,
  fake,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openAIHelp(ana);
  const { page, button } = ana;
  const service = page.getByLabel("Service", { exact: true });
  const key = page.getByLabel("Key", { exact: true });
  const holdNext = () => holdChange(page, "**/ai/services{,/*}");

  // Cancel comes after the server saved the service, and before the page knows it.
  await button("Connect a service").click();
  await service.selectOption("OpenAI");
  await key.fill(goodKey);
  const connecting = await holdNext();
  await button("Connect OpenAI").click();
  await connecting.isSaved;
  await button("Cancel").click();
  await button("Connect a service").click();
  await service.selectOption("Google");
  await key.fill("typed-meanwhile");
  connecting.letGo();
  await expect(page.getByText("You connected OpenAI.")).toBeVisible();
  await expect(ana.heading("OpenAI")).toHaveCount(1);
  await expect(key).toHaveValue("typed-meanwhile");
  await expect(key).toBeFocused();
  await button("Cancel").click();

  // The same kind of service in both forms.
  await button("Connect a service").click();
  await service.selectOption("Compatible service");
  await page.getByLabel("Address").fill(`http://${fake.address}/v1`);
  const second = await holdNext();
  await button("Connect this service").click();
  await second.isSaved;
  await button("Cancel").click();
  await button("Connect a service").click();
  await service.selectOption("Compatible service");
  const address = page.getByLabel("Address");
  await address.fill("https://ai.example.com");
  second.letGo();
  await expect(
    page.getByText(`You connected ${fake.address}/v1.`),
  ).toBeVisible();
  await expect(address).toHaveValue("https://ai.example.com");
  await button("Cancel").click();

  // Also when an owner keeps the old key too late, and opens the form again.
  await button("Replace key of OpenAI").click();
  await key.fill("another-key-for-tests");
  const replacing = await holdNext();
  await button("Replace key of OpenAI").click();
  await replacing.isSaved;
  await button("Keep old key").click();
  await button("Replace key of OpenAI").click();
  await key.fill("typed-meanwhile");
  replacing.letGo();
  await expect(
    page.getByText("The new key of OpenAI was already saved."),
  ).toBeVisible();
  await expect(key).toHaveValue("typed-meanwhile");
  await expect(key).toBeFocused();
  await expect(key).toHaveAttribute("autocomplete", "new-password");
});

test("a limit or price that is saved late is still shown", async ({
  open,
  fake,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openAIHelp(ana);
  const { page, button } = ana;
  const use = page.getByRole("region", { name: "Use of AI help", exact: true });
  const limit = page.getByLabel("Limit for each month");
  for (const [amount, wrong, close] of [
    ["20", "3", () => button("Keep old limit").click()],
    ["30", "4", () => limit.press("Escape")],
  ] as const) {
    await button("Change limit").click();
    await limit.fill(amount);
    const saving = await holdChange(page, "**/ai/limit");
    await button("Save limit").click();
    await saving.isSaved;
    await close();
    await button("Change limit").click();
    await limit.fill(wrong);
    saving.letGo();
    await expect(
      use.getByText(`The new limit of $${amount}.00 was already saved.`),
    ).toBeVisible();
    await expect(use).toContainText(`$0.00 of $${amount}.00`);
    await expect(limit).toHaveValue(wrong);
    await expect(limit).toBeFocused();
    await limit.fill(`${amount}.50`);
    await button("Save limit").click();
    await expect(button("Change limit")).toBeFocused();
    await expect(use).toContainText(`$0.00 of $${amount}.50`);
    await expect(use.getByText("already saved")).toHaveCount(0);
  }

  await button("Connect a service").click();
  await page
    .getByLabel("Service", { exact: true })
    .selectOption("Compatible service");
  await page.getByLabel("Address").fill(`http://${fake.address}/v1`);
  await page.getByLabel("Key, if").fill(goodKey);
  await button("Connect this service").click();
  await page.getByRole("button", { name: /^Test 127/ }).click();
  const model = page.getByLabel("Model to test");
  const sent = page.getByLabel("Price for a million tokens sent");
  const holdPrice = () => holdChange(page, "**/price");

  // The first price of a model comes late, while the same form is open again.
  await model.selectOption("small");
  const first = await holdPrice();
  await enterPrice(ana, "1", "5");
  await first.isSaved;
  await model.selectOption("only-pictures");
  await model.selectOption("small");
  await sent.fill("7");
  first.letGo();
  await expect(
    page.getByText("The price of small was already changed."),
  ).toBeVisible();
  await expect(page.getByText("small costs $1.00")).toBeVisible();
  await expect(sent).toHaveValue("7");
  await expect(sent).toBeFocused();

  // An owner keeps the old price too late.
  const second = await holdPrice();
  await enterPrice(ana, "2", "5");
  await second.isSaved;
  await button("Keep old price").click();
  second.letGo();
  await expect(page.getByText("small costs $2.00")).toBeVisible();
  await expect(button("Change price")).toBeVisible();

  // Forgetting one price leaves the form of another model alone.
  await button("Change price").click();
  const third = await holdPrice();
  await button("Remove custom price").click();
  await third.isSaved;
  await model.selectOption("only-pictures");
  await sent.fill("9");
  third.letGo();
  await expect(sent).toHaveValue("9");
  await expect(sent).toBeFocused();
  await expect(page.getByText("what only-pictures costs")).toBeVisible();
  await model.selectOption("small");
  await expect(page.getByText("We don't know what small costs")).toBeVisible();
});

test("another owner connects the company that is chosen in the form", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openAIHelp(ana);
  const { page, button } = ana;
  await button("Connect a service").click();
  await page.getByLabel("Service", { exact: true }).selectOption("OpenAI");
  const key = page.getByLabel("Key", { exact: true });
  await key.fill(goodKey);
  await page.evaluate(async () => {
    const me = await (await fetch("/api/v1/me")).json();
    const headers = {
      "Content-Type": "application/json",
      "Workbench-Account": me.id,
    };
    const all = `${location.pathname.replace("/w/", "/api/v1/workspaces/")}/services`;
    await fetch(all, {
      method: "POST",
      headers,
      body: JSON.stringify({ company: "openai", key: "another-key" }),
    });
  });
  await expect(ana.heading("OpenAI")).toBeVisible();
  await expect(key).toHaveValue(goodKey);
  await button("Connect OpenAI").click();
  await expect(page.getByRole("alert")).toContainText(
    "This service is already connected. Replace its key instead.",
  );
});

test("use is counted, and owners change the limit and hear about 80%", async ({
  open,
  fake,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page, button } = ana;
  const name = `${fake.address}/v1`;
  await openAIHelp(ana);
  await openAIHelp(bo);
  const use = page.getByRole("region", { name: "Use of AI help", exact: true });
  await expect(use).toContainText("$0.00 of $50.00");
  await expect(use).toContainText("Nobody used AI help in this month.");
  await button("Connect a service").click();
  // She knows what it may cost before she gives a key.
  const services = page.getByRole("region", { name: "Services" });
  await expect(services).toContainText(
    "Workngn stops at an estimated $50.00 a month",
  );
  await page
    .getByLabel("Service", { exact: true })
    .selectOption("Compatible service");
  await page.getByLabel("Address").fill(`http://${name}`);
  await page.getByLabel("Key, if").fill(goodKey);
  await button("Connect this service").click();
  await button(`Test ${name}`).click();

  await page.getByLabel("Model to test").selectOption("small");

  // Prices must be clear, and one of our own can be corrected or forgotten.
  await enterPrice(ana, "1,5", "5");
  await expect(page.getByRole("alert")).toContainText("Write both prices");
  await enterPrice(ana, "0.0375", "5");
  await expect(page.getByRole("alert")).toContainText(
    "at most 3 digits after the point",
  );
  await enterPrice(ana, "0", "1000");
  await expect(page.getByText("An owner entered this price.")).toBeVisible();
  await button("Change price").click();
  await button("Remove custom price").click();
  await expect(page.getByText("We don't know what small costs")).toBeVisible();
  await enterPrice(ana, "0", "1000");

  // The test could cost a dollar.
  await button("Change limit").click();
  const limit = page.getByLabel("Limit for each month");
  await expect(limit).toBeFocused();
  await limit.fill("0.50");
  await page.keyboard.press("Enter");
  await expect(button("Change limit")).toBeFocused();
  await expect(use).toContainText("$0.00 of $0.50");
  await button("Ask this model").click();
  await expect(page.getByRole("alert")).toContainText(
    "This could cost up to $1.00, and only $0.50 of this month's limit of $0.50 is left.",
  );
  await button("Change limit").click();
  await limit.fill("1");
  await button("Save limit").click();
  await expect(use).toContainText("$0.00 of $1.00");

  // 800 tokens for $1,000 a million are 80 cents, and Ana hears it on every page.
  fake.count(800);
  await button("Ask this model").click();
  await expect(use).toContainText("about $0.80 of $1.00");
  await expect(use).toContainText("Ana 1 request, 809 tokens");
  await expect(use).toContainText(`small at ${name}`);
  const notice = page.getByText("AI help has used about $0.80 of its $1.00");
  await expect(notice).toBeVisible();
  await expect(bo.page.getByText("AI help has used")).toHaveCount(0);
  await expect(
    bo.page.getByRole("region", { name: "Your use of AI help" }),
  ).toContainText("You didn't use AI help in this month.");
  await expect(bo.page.getByText("$1.00")).toHaveCount(0);
  // A channel opens at its newest message, and the notice must still be in view.
  await page.goto(page.url().replace(/\/ai$/, ""));
  await ana.sayAll(Array.from({ length: 25 }, (_, n) => `Line ${n + 1}`));
  await ana.hasSentAll();
  await page.reload();
  await ana.sees("Line 25");
  await expect(notice).toBeInViewport({ ratio: 1 });
  // Nothing covers it, wherever she scrolls. The channel's header passes below it.
  const covered = await button("Close until next month").evaluate((close) => {
    const { x, y } = close.getBoundingClientRect();
    const places: number[] = [];
    for (let top = window.scrollY; top >= 0; top -= 20) {
      window.scrollTo(0, top);
      if (document.elementFromPoint(x + 20, y + 10) !== close) places.push(top);
    }
    return places;
  });
  expect(covered).toEqual([]);
  await page.getByRole("link", { name: "See the use" }).click();
  await expect(ana.heading("AI help")).toBeVisible();
  await page.route("**/ai/notice", (route) =>
    route.request().method() === "DELETE" ? route.abort() : route.fallback(),
  );
  await button("Close until next month").click();
  await expect(page.getByRole("alert")).toContainText("can't be reached");
  await page.unroute("**/ai/notice");
  await button("Close until next month").click();
  await expect(notice).toHaveCount(0);
  await page.reload();
  await expect(use).toContainText("about $0.80 of $1.00");
  await expect(notice).toHaveCount(0);

  // The service says that it used more than was possible.
  await button("Change limit").click();
  await limit.fill("2.505");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alert")).toContainText("at most 2 digits");
  await limit.fill("2.50");
  await page.keyboard.press("Enter");
  await button(`Test ${name}`).click();
  await page.getByLabel("Model to test").selectOption("small");
  fake.count(100_000_000);
  await button("Ask this model").click();
  await expect(use).toContainText("about $1.80 of $2.50");
  await expect(use).toContainText(
    `${name} said that 1 request used more than was possible, so it counts with its highest possible cost. Check your bill there.`,
  );
});

withoutAI(
  "without SECRETS_KEY, only the owner reads what to do",
  async ({ open }) => {
    const { ana, bo } = await startTeam(open);
    await bo.say("Everything else works");
    await ana.sees("Everything else works");
    const help = { name: "AI help", exact: true };
    await ana.page.getByRole("link", help).click();
    await expect(ana.heading("AI help")).toBeVisible();
    await expect(bo.page.getByRole("link", help)).toHaveCount(0); // the page has nothing for Bo yet
    await bo.page.goto(ana.page.url());
    await expect(bo.heading("AI help")).toBeVisible();
    await expect(
      ana.page.getByText("Its administrator can make one with"),
    ).toBeVisible();
    await expect(ana.page.getByRole("alert")).toHaveCount(0); // nothing is broken
    await expect(ana.button("Connect a service")).toHaveCount(0);
    await expect(
      bo.page.getByText(
        "Only owners of Acme can connect an AI service. Ask Ana.",
      ),
    ).toBeVisible();
    await expect(bo.page.getByText("SECRETS_KEY")).toHaveCount(0);
  },
);

test("on a phone, nothing is cut off and the keyboard is enough", async ({
  open,
  fake,
}) => {
  const ana = await open("Ana", { phone: true });
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openAIHelp(ana);
  const { page, button } = ana;
  const name = `${fake.address}/a-team-with-a-very-long-name-and-its-own-path/v1`;
  await page.setViewportSize({ width: 320, height: 700 });
  await button("Connect a service").press("Enter");
  const service = page.getByLabel("Service", { exact: true });
  await expect(service).toBeFocused();
  await service.selectOption("Google");
  await expect(page.getByLabel("paid Google account")).toBeVisible();
  await page.getByLabel("Key", { exact: true }).fill(goodKey);
  await page.keyboard.press("Enter");
  await expect(button("Connect Google")).toBeVisible(); // it isn't confirmed as paid
  await service.selectOption("Compatible service");
  await expect(page.getByLabel("Key, if")).toHaveValue("");
  await page.getByLabel("Address").fill(`http://${name}`);
  await page.getByLabel("Key, if").fill(goodKey);
  await page.keyboard.press("Enter");
  await button(`Test ${name}`).press("Enter");
  await expect(page.getByLabel("Model to test")).toBeFocused();
  await page.keyboard.press("Tab");
  await page.keyboard.type("0.75");
  await page.keyboard.press("Tab");
  await page.keyboard.type("4.125");
  await page.keyboard.press("Enter");
  await expect(button("Change price")).toBeFocused();
  await expect(page.getByText("costs $0.75 for what")).toBeVisible();
  await expect(page.getByText("$4.125 for the answer")).toBeVisible();
  const ask = await button("Ask this model").boundingBox();
  expect(ask?.height).toBeGreaterThanOrEqual(44); // a finger needs that much
  const tooWide = await page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  expect(tooWide).toBeLessThanOrEqual(0);
});

test("two owners can't undo each other's limit or price without seeing it", async ({
  open,
  fake,
}) => {
  const { ana, bo } = await startTeam(open);
  const { id } = await request(ana.page, "POST", "ai/services", {
    company: "compatible",
    address: `http://${fake.address}/v1`,
    key: goodKey,
    paid: true,
  });
  const price = { input: 1000, output: 5000 };
  await request(ana.page, "PUT", `ai/services/${id}/price`, {
    model: "small",
    price,
  });
  const { members } = await request(ana.page, "GET", "members");
  const { id: his } = members.find(
    (one: { name: string }) => one.name === "Bo",
  );
  await request(ana.page, "PATCH", `members/${his}`, { role: "owner" });
  for (const one of [ana, bo]) {
    await openAIHelp(one);
    await one.button("Change limit").click();
  }
  const limit = (one: Person) => one.page.getByLabel("Limit for each month");
  const use = (one: Person) =>
    one.page.getByRole("region", { name: "Use of AI help", exact: true });

  // Ana lowers the limit, while Bo is still writing.
  await limit(bo).fill("40");
  await limit(ana).fill("5");
  await ana.button("Save limit").click();
  await expect(use(ana)).toContainText("$0.00 of $5.00");
  await expect(use(bo)).toContainText("$0.00 of $5.00"); // the page hears of it, the form keeps its text
  await bo.button("Save limit").click();
  await expect(bo.page.getByRole("alert")).toContainText(
    "Someone changed the limit to $5.00 in the meantime, so nothing was saved.",
  );
  await expect(limit(bo)).toHaveValue("40");
  await expect(use(ana)).toContainText("$0.00 of $5.00");
  await bo.button("Save limit").click(); // now he knows
  await expect(use(ana)).toContainText("$0.00 of $40.00");

  // Each of them corrects one of the two prices.
  for (const one of [ana, bo]) {
    await one.page.getByRole("button", { name: /^Test 127/ }).click();
    await one.page.getByLabel("Model to test").selectOption("small");
    await one.button("Change price").click();
  }
  const sent = (one: Person) =>
    one.page.getByLabel("Price for a million tokens sent");
  const answers = (one: Person) =>
    one.page.getByLabel("Price for a million tokens in answers");
  await answers(bo).fill("7");
  await sent(ana).fill("2");
  await ana.button("Save price").click();
  await expect(ana.page.getByText("small costs $2.00")).toBeVisible();
  await bo.button("Save price").click();
  await expect(bo.page.getByRole("alert")).toContainText(
    "Someone changed this price in the meantime, so nothing was saved.",
  );
  await expect(bo.page.getByText("small costs $2.00")).toBeVisible();
  await expect(sent(bo)).toHaveValue("2.00"); // he didn't touch it, so it's Ana's
  await expect(answers(bo)).toHaveValue("7");
  await bo.button("Save price").click();
  await expect(
    bo.page.getByText("$2.00 for what is sent and $7.00 for the answer"),
  ).toBeVisible();
});

test("both month choices keep focus on returning to this month", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const months = ["2026-12", "2026-11"];
  await page.route(/\/(ai\/use|agent-use)(\?|$)/, async (route) => {
    const response = await route.fetch();
    const month =
      new URL(route.request().url()).searchParams.get("month") ?? months[0];
    await route.fulfill({
      response,
      json: { ...(await response.json()), months, month },
    });
  });
  await openAIHelp(ana);
  for (const name of ["Use of AI help", "Use by agents"]) {
    const menu = page
      .getByRole("region", { name, exact: true })
      .getByLabel("Month", { exact: true });
    await menu.focus();
    for (const month of ["2026-11", "2026-12"]) {
      await menu.selectOption(month);
      await expect(menu).toHaveValue(month);
      await expect(menu).toBeFocused();
    }
  }
});

test("each model price shows its own problem before saving", async ({
  open,
  fake,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  await openAIHelp(ana);
  const { page, button } = ana;
  await button("Connect a service").click();
  await page
    .getByLabel("Service", { exact: true })
    .selectOption("Compatible service");
  await page.getByLabel("Address").fill(`http://${fake.address}/v1`);
  await page.getByLabel("Key, if").fill(goodKey);
  await button("Connect this service").click();
  await page.getByRole("button", { name: /^Test 127/ }).click();
  await page.getByLabel("Model to test").selectOption("small");
  const sent = page.getByLabel("Price for a million tokens sent");
  const answer = page.getByLabel("Price for a million tokens in answers");
  await expect(sent).toHaveAccessibleDescription(/\$10,000.*3 digits/);
  await sent.fill("10000.001");
  await answer.fill("0.1234");
  await expect(sent).toHaveAttribute("aria-invalid", "true");
  await expect(answer).toHaveAttribute("aria-invalid", "true");
  await sent.fill("10000");
  await expect(sent).not.toHaveAttribute("aria-invalid", "true");
  await expect(answer).toHaveAccessibleDescription(/3 digits/);
});
