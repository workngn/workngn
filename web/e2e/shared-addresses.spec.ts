import { expect, type Page } from "@playwright/test";
import { cutTitle, otherPages, workspacePages } from "./addressCases";
import { agentTeam, work } from "./agentRuns";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { threadsOf } from "./thread";
import { main, startProject, title } from "./ticketing";

/** Someone in several workspaces also sees the name of this one behind the page's name. */
const titled = (name: string) =>
  new RegExp(
    `^${name.replace(/[\\?.]/g, "\\$&")}( – (Acme|Other))? – Workngn$`,
  );

async function visit(page: Page, path: string, name: string) {
  await page.goto(path);
  await expect(page).toHaveTitle(titled(name));
}

async function returnTo(ana: Person, path: string, name: string) {
  const { page } = ana;
  await page.context().clearCookies();
  await visit(page, path, "Sign in");
  await page.getByLabel("Email").fill("ana@example.com");
  await page.getByLabel("Password").fill("a few random words");
  await ana.button("Sign in").click();
  await expect(page).toHaveTitle(titled(name));
  // The workspace root redirects to its general channel.
  if (!/^\/w\/[^/?]+\?/.test(path))
    await expect(page).toHaveURL(new URL(path, page.url()).href);
}

test("account and public pages have no workspace requirement", async ({
  open,
}) => {
  test.setTimeout(120_000);
  const { ana } = await startTeam(open);
  await ana.ask("POST", "/workspaces", { name: "Other" });
  const guest = await open("Guest");
  for (const [route, name, publicName] of otherPages) {
    const path = route === "*" ? "/unknown" : route;
    await test.step(path, async () => {
      const { page } = ana;
      await page.setViewportSize({ width: 1280, height: 800 });
      await visit(page, path, name);
      await visit(page, `${path}.`, name);
      if (path !== "/") await visit(page, path.slice(0, -1), cutTitle);
      await page.setViewportSize({ width: 375, height: 800 });
      await visit(page, `${path}]`, name);
      const query = `${path}?source=mail`;
      await visit(page, query, name);
      if (publicName) await visit(guest.page, query, publicName);
      else if (route === "*") await visit(guest.page, query, "Sign in");
      else await returnTo(ana, query, name);
    });
  }
});

test("workspace links survive a change of device or session", async ({
  open,
  newRunner,
}) => {
  test.setTimeout(360_000);
  const { ana, bo } = await agentTeam(open, newRunner());
  const { page } = ana;
  await title(ana).fill("Prices");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Prices")).toBeVisible();
  const ticket = new URL(page.url()).pathname;
  const [, , workspace, , projectId, , ticketId] = ticket.split("/");
  const base = `/w/${workspace}`;
  const api = `/workspaces/${workspace}`;
  await page.getByLabel("Assignee").selectOption("Claude");
  await ana.button("Start Claude").click();
  await ana.button("Stop Claude").click();
  await expect(page.getByLabel("Status")).toHaveValue("backlog");
  await page.getByLabel("Status").selectOption("Todo");
  await ana.button("Start Claude").click();
  await expect(work(ana)).toContainText("Run 2");
  await ana.button("Stop Claude").click();
  await expect(page.getByLabel("Status")).toHaveValue("backlog");

  const { agents } = await ana.ask("GET", `${api}/agents`);
  const agentId = agents[0].id;
  const skillId = crypto.randomUUID();
  const content = {
    description: "Write notes.",
    instructions: "Keep it short.",
    files: [],
  };
  await ana.ask("POST", `${api}/skills`, {
    id: skillId,
    name: "notes",
    content,
  });
  await ana.ask("POST", `${api}/skills/${skillId}/versions`, {
    from: 1,
    content: { ...content, instructions: "Write clearly." },
  });

  const channelId = new URL(bo.page.url()).pathname.split("/")[4];
  const threadId = crypto.randomUUID();
  const messages = `${api}/channels/${channelId}/messages`;
  await ana.ask("POST", messages, { id: threadId, text: "Agenda" });
  const reply = crypto.randomUUID();
  await ana.ask("POST", `${messages}/${threadId}/replies`, {
    id: reply,
    text: "Tomorrow",
  });
  const ids: Record<string, string | undefined> = {
    projectId,
    ticketId,
    channelId,
    threadId,
    agentId,
    skillId,
    number: "1",
    other: "2",
  };
  const other = await ana.ask("POST", "/workspaces", { name: "Other" });
  const invitation = await ana.ask(
    "POST",
    `/workspaces/${other.id}/invitations`,
  );
  const cem = await open("Cem");
  await cem.createAccount({ invitation: invitation.code });
  const phone = await open("Ana", { phone: true });

  async function check(path: string, name: string, cut: string) {
    await test.step(path, async () => {
      await visit(page, `/w/${other.id}/members`, "Members");
      await visit(page, path, name);
      await visit(page, path.slice(0, -1), cut);
      if (path.endsWith(`/t/${threadId}`))
        await expect(threadsOf(ana).panel.getByRole("alert")).toBeVisible();
      if (path.includes("?message="))
        await expect(main(ana)).toContainText("This message doesn't exist");
      await visit(page, `${path}.`, name);
      await visit(page, `${path})`, name);
      await visit(cem.page, path, "Workspace not found");
      const query = path.replace(
        /(?=#|$)/,
        path.includes("?") ? "&source=mail" : "?source=mail&campaign=weekly",
      );
      await visit(page, query, name);
      await returnTo(phone, query, name);
    });
  }

  for (const [route, name, cut = cutTitle] of workspacePages) {
    const suffix = route.replace(/:(\w+)/g, (_, key) => ids[key] ?? "missing");
    const path = route
      ? `${base}/${suffix === "*" ? "unknown" : suffix}`
      : base;
    await check(path, name, cut);
    if (route.endsWith("/changes/:number"))
      await expect(main(ana).locator(".changes-run")).toContainText("Run 1");
    if (route.includes("/compare/"))
      await expect(
        ana.heading("notes, version 1 compared with version 2"),
      ).toBeVisible();
  }

  await check(
    `${base}/agents/${agentId}#who-may-use-it`,
    "Claude – Acme",
    "Claude – Acme",
  );
  await expect(phone.heading("Who may use it")).toBeFocused();
  await check(`${ticket}#run-1`, "PAY-1 Prices", "PAY-1 Prices");
  const first = work(phone).locator(".ticket-runs > li").last();
  await expect(first).toContainText("Run 1");
  await expect(first).toBeFocused();
  await expect(first).toBeInViewport();
  await expect(first).toContainText("Ana stopped it.");

  const channel = `${base}/c/${channelId}`;
  const thread = `${channel}/t/${threadId}`;
  await check(
    `${thread}?message=${reply}`,
    "Thread in #general",
    "Thread in #general",
  );
  const row = threadsOf(ana).inThread("Tomorrow");
  await expect(row).toBeFocused();
  await expect(row).toBeInViewport();
  await ana.ask("DELETE", `${messages}/${threadId}`);
  await check(`${channel}?message=${threadId}`, "#general", "#general");
  const deleted = page.locator(`[data-message-id="${threadId}"]`);
  await expect(deleted).toBeFocused();
  await expect(deleted).toContainText("Message deleted");
  await visit(page, thread, "Thread in #general");
  await expect(threadsOf(ana).inThread("Tomorrow")).toBeVisible();
  await ana.ask("DELETE", `${messages}/${reply}`);
  await check(`${channel}?message=${threadId}`, "#general", "#general");
  await expect(main(ana).getByText("Message deleted")).toBeInViewport();
  await expect(deleted).toHaveCount(0);

  await ana.ask("PATCH", `${api}/tickets/${ticketId}`, { status: "cancelled" });
  await check(ticket, "PAY-1 Prices", "Ticket not found");
  await expect(page.getByLabel("Status")).toHaveValue("cancelled");
  await ana.ask("PATCH", `${api}/projects/${projectId}`, {
    nameFrom: "Checkout",
    name: "Shop",
  });
  await check(`${base}/p/${projectId}`, "Shop", "Project not found");
  const { projects } = await ana.ask("GET", `${api}/projects`);
  const shop = projects[0].homeChannelId;
  await ana.ask("PUT", `${api}/channels/${shop}/archive`);
  await check(`${base}/c/${shop}`, "#shop", "Channel not found");
  await expect(main(ana)).toContainText("This channel is archived");
  await ana.ask("PUT", `${api}/skills/${skillId}/archive`);
  await check(`${base}/skills/${skillId}`, "notes – Acme", "Skill – Acme");
  await expect(ana.button("Restore skill")).toBeVisible();
  await ana.ask("PUT", `${api}/agents/${agentId}/archive`);
  await check(`${base}/agents/${agentId}`, "Claude – Acme", "Agent – Acme");
  await expect(ana.button("Restore agent")).toBeVisible();
});

test("a shared list keeps its filters, document and one Back step", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const project = ana.page.url();
  await title(ana).fill("Prices");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Prices")).toBeVisible();
  const before = bo.page.url();
  await ana.page.goto(before);
  await expect(ana.writeBox).toBeVisible();
  const list = `${project}?status=todo&sort=oldest&source=mail`;
  await ana.say(`[Open prices](${list})`);
  const link = main(bo).getByRole("link", { name: "Open prices" });
  await link.focus();
  await bo.page.evaluate(() => {
    document.documentElement.dataset.visit = "original";
  });
  await link.press("Enter");
  await expect(bo.page).toHaveURL(list);
  const filters = main(bo).getByRole("region", { name: "Filters" });
  await expect(filters.getByLabel("Status")).toHaveValue("todo");
  await expect(filters.getByLabel("Sort by")).toHaveValue("oldest");
  await expect(main(bo)).toContainText("Prices");
  expect(bo.page.context().pages()).toHaveLength(1);
  await expect(bo.page.locator("html")).toHaveAttribute(
    "data-visit",
    "original",
  );
  await bo.page.goBack();
  await expect(bo.page).toHaveURL(before);
  await expect(link).toBeVisible();
  await bo.page.goForward();
  await expect(bo.page).toHaveURL(list);
  await bo.page.goBack();
  await expect(bo.page).toHaveURL(before);
});

async function missingPage(person: Person, path: string, title: string) {
  await visit(person.page, path, title);
  const area = main(person);
  return {
    title: await person.page.title(),
    text: await area.innerText(),
    structure: await area.evaluate((element) =>
      [...element.querySelectorAll("*")].map((node) => [
        node.tagName,
        node.className,
        node.getAttribute("role"),
        node.getAttribute("aria-label"),
        node.getAttribute("href"),
      ]),
    ),
  };
}

test("a hidden page and a missing page give the same answer", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await startProject(ana);
  const project = new URL(ana.page.url()).pathname;
  await title(ana).fill("Prices");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Prices")).toBeVisible();
  const ticket = new URL(ana.page.url()).pathname;
  const workspace = project.split("/")[2];
  const base = `/w/${workspace}`;
  const api = `/workspaces/${workspace}`;
  const { projects } = await ana.ask("GET", `${api}/projects`);
  const channel = projects[0].homeChannelId;
  const id = crypto.randomUUID();
  await ana.ask("POST", `${api}/channels/${channel}/messages`, {
    id,
    text: "Prices",
  });
  await ana.ask("PUT", `${api}/channels/${channel}/private`);
  const other = await ana.ask("POST", "/workspaces", { name: "Other" });
  const absent = crypto.randomUUID();
  for (const [hidden, missing, name] of [
    [`/w/${other.id}/members`, `/w/${absent}/members`, "Workspace not found"],
    [
      `${base}/c/${channel}?message=${id}`,
      `${base}/c/${absent}?message=${absent}`,
      "Channel not found",
    ],
    [
      `${base}/c/${channel}/t/${id}`,
      `${base}/c/${absent}/t/${absent}`,
      "Channel not found",
    ],
    [project, `${base}/p/${absent}`, "Project not found"],
    [ticket, `${base}/p/${absent}/t/${absent}`, "Ticket not found"],
    [
      `${ticket}/changes/1`,
      `${base}/p/${absent}/t/${absent}/changes/1`,
      "Ticket not found",
    ],
  ] as const) {
    expect(await missingPage(bo, hidden, name)).toEqual(
      await missingPage(bo, missing, name),
    );
  }
});
