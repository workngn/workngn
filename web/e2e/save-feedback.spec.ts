import { expect } from "@playwright/test";
import { agentTeam } from "./agentRuns";
import { startTeam, test } from "./journey";
import { browserOf } from "./keys";
import { startProject, title } from "./ticketing";

function hold() {
  let release!: () => void;
  const wait = new Promise<void>((resolve) => {
    release = resolve;
  });
  return { wait, release };
}

test("a quick correction keeps the first refusal next to the saved choice", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  await page.getByText("Channel settings").click();
  const field = page.getByLabel("Notifications");
  const first = hold();
  const sent: string[] = [];
  await page.route("**/channels/*/notify", async (route) => {
    sent.push(route.request().postDataJSON().notify);
    if (sent.length === 2) return route.continue();
    await first.wait;
    await route.fulfill({
      status: 409,
      json: { code: "changed_meanwhile", message: "Choice refused." },
    });
  });
  try {
    await field.selectOption("All messages");
    await expect(page.getByText("Saving…")).toBeVisible();
    await field.selectOption("Muted");
    expect(sent).toEqual(["all"]);
  } finally {
    first.release();
  }
  await expect(page.getByText("Saved.", { exact: true })).toBeVisible();
  await expect(page.getByRole("alert")).toContainText("Choice refused.");
  expect(sent).toEqual(["all", "muted"]);
  await page.reload();
  await page.getByText("Channel settings").click();
  await expect(field).toHaveValue("muted");
  await field.selectOption("Mentions only");
  await expect(page.getByRole("alert")).toHaveText("Choice refused.");
  await expect(field).toHaveValue("muted");
  expect(sent).toEqual(["all", "muted", "mentions"]);
});

test("a refused workspace keeps its submitted name", async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  const { page, button } = ana;
  const name = page.getByLabel("Name");
  await name.fill("Acme");
  const reply = hold();
  await page.route("**/workspaces", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await reply.wait;
    await route.fulfill({
      status: 409,
      json: { code: "taken", message: "Choose another name." },
    });
  });
  try {
    await button("Create workspace").click();
    await expect(name).not.toBeEditable();
    await expect(page.getByText("Saving…")).toBeVisible();
  } finally {
    reply.release();
  }
  await expect(page.getByRole("alert")).toContainText("Choose another name.");
  await expect(name).toBeEditable();
  await expect(name).toHaveValue("Acme");
});

test("a lost invitation reply shows the active link before another can be made", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page, button } = ana;
  await page.getByRole("link", { name: "Members" }).click();
  const welcome = page.getByLabel("What should they know first?");
  await welcome.fill("Welcome");
  let sent = 0;
  const reply = hold();
  await page.route("**/invitations", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    sent++;
    await reply.wait;
    await route.fetch();
    await route.abort();
  });
  const create = button("Create invite link");
  try {
    await create.click();
    await expect(welcome).not.toBeEditable();
    await expect(page.getByText("Saving…")).toBeVisible();
  } finally {
    reply.release();
  }
  await expect(page.locator(".invite").getByRole("alert")).toContainText(
    "may already work",
  );
  await expect(create).toBeDisabled();
  await create.click({ force: true });
  await expect(page.getByRole("button", { name: /^Cancel link:/ })).toHaveCount(
    1,
  );
  expect(sent).toBe(1);
});

test("after a refused link only the link is tried again", async ({ open }) => {
  const { ana } = await startTeam(open);
  await startProject(ana);
  const { page, button } = ana;
  await title(ana).fill("Parent task");
  await button("Create ticket").click();
  await button("Link a ticket").click();
  await page.getByLabel("This ticket").selectOption("has the sub-ticket");
  await page.getByLabel("Which ticket").fill("Child task");
  await button("Find").click();
  let created = 0;
  const links: string[] = [];
  await page.route("**/projects/*/tickets", (route) => {
    if (route.request().method() === "POST") created++;
    return route.continue();
  });
  await page.route("**/tickets/*/links", (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    links.push(route.request().postData() ?? "");
    if (links.length > 1) return route.continue();
    return route.fulfill({
      status: 409,
      json: { code: "conflict", message: "Link refused." },
    });
  });
  await button("Create “Child task” as a new sub-ticket").click();
  await expect(page.getByRole("alert")).toContainText("was created");
  await expect(page.getByRole("alert")).toContainText("Link refused.");
  await button("Try linking again").click();
  await expect(page.getByRole("region", { name: "Sub-tickets" })).toContainText(
    "Child task",
  );
  expect(created).toBe(1);
  expect(links).toEqual([links[0], links[0]]);
});

test("both example answers wait for one reply", async ({ open }) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.page.getByLabel("Name").fill("Acme");
  await ana.button("Create workspace").click();
  await expect(ana.heading("Example: small shop")).toBeVisible();
  const { page, button } = ana;
  const reply = hold();
  let sent = 0;
  await page.route("**/example", async (route) => {
    sent++;
    await reply.wait;
    await route.fulfill({
      status: 409,
      json: { code: "changed_meanwhile", message: "Decision refused." },
    });
  });
  try {
    await button("Accept result").click();
    await expect(button("Send back")).toBeDisabled();
    await button("Send back").click({ force: true });
    await expect(page.getByText("Saving…")).toBeVisible();
  } finally {
    reply.release();
  }
  await expect(page.getByRole("alert")).toContainText("Decision refused.");
  expect(sent).toBe(1);
  await expect(button("Send back")).toBeEnabled();
});

test("a conversation that starts late leaves the new page open", async ({
  open,
}) => {
  const { bo } = await startTeam(open);
  const { page } = bo;
  const search = page
    .getByRole("banner")
    .getByRole("searchbox", { name: "Search" });
  await search.fill("ana");
  await search.press("Enter");
  const reply = hold();
  await page.route("**/direct-messages", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await reply.wait;
    await route.continue();
  });
  const answered = page.waitForResponse(
    (response) =>
      response.url().endsWith("/direct-messages") &&
      response.request().method() === "POST",
  );
  try {
    await page
      .getByRole("list", { name: "Places", exact: true })
      .getByRole("button", { name: /Ana/ })
      .click();
    await expect(page.getByText("Saving…")).toBeVisible();
    await page.getByRole("link", { name: "# general", exact: true }).click();
    await expect(bo.heading("# general")).toBeVisible();
  } finally {
    reply.release();
  }
  await (await answered).finished();
  await page.evaluate(
    () =>
      new Promise<void>((done) =>
        requestAnimationFrame(() => requestAnimationFrame(() => done())),
      ),
  );
  await expect(bo.heading("# general")).toBeVisible();
});

test("the submitted people stay chosen through a refusal", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page, button } = ana;
  await page.getByRole("link", { name: "All direct messages" }).click();
  await button("New message").click();
  const field = page.getByRole("combobox", { name: "Write to" });
  await field.fill("Bo");
  await field.press("Enter");
  const reply = hold();
  await page.route("**/direct-messages", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await reply.wait;
    await route.fulfill({
      status: 409,
      json: { code: "conflict", message: "Conversation refused." },
    });
  });
  try {
    await button("Start conversation").click();
    await expect(field).not.toBeEditable();
    await expect(button("Remove Bo")).toBeDisabled();
    // Playwright's WebKit goes back a page with this key, which Safari doesn't.
    if (browserOf(page) !== "webkit") await field.press("Backspace");
    await expect(
      page.getByRole("status").filter({ hasText: "Saving…" }),
    ).toHaveCount(1);
  } finally {
    reply.release();
  }
  await expect(page.getByText("Conversation refused.")).toBeVisible();
  await expect(field).toBeEditable();
  await expect(button("Remove Bo")).toBeEnabled();
});

test("nothing says that it saves while the page asks whether to start an agent", async ({
  open,
  newRunner,
}) => {
  const { ana } = await agentTeam(open, newRunner());
  const { page, button } = ana;
  await title(ana).fill("Paying fails");
  await button("Create ticket").click();
  const reply = hold();
  await page.route(/\/tickets\/[^/]+$/, async (route) => {
    const sent = route.request().postDataJSON();
    if (route.request().method() === "PATCH" && sent.start) await reply.wait;
    await route.continue();
  });
  await page.getByLabel("Assignee").selectOption("Claude");
  await expect(button("Start Claude")).toBeVisible();
  await page.waitForTimeout(800); // the words come after half a second
  await expect(page.getByText("Saving…")).toHaveCount(0);
  await button("Start Claude").click();
  await expect(page.getByText("Saving…")).toBeVisible();
  reply.release();
  await expect(page.getByText("Saved.", { exact: true })).toBeVisible();
});
