import { expect, type Page } from "@playwright/test";
import { otherPages, workspacePages } from "./addressCases";
import { agentTeam } from "./agentRuns";
import { choose } from "./choosing";
import { startTeam, test } from "./journey";
import { openAccount, openMenu } from "./menu";
import { title } from "./ticketing";
import { pageAddress } from "./worker";

const missingMessage = crypto.randomUUID();

// Most headings are the tab title. A panel also needs its own heading.
const headings: Record<string, string> = {
  Home: "Welcome, Ana",
  "Invite link": "This link has ended",
  "Page not found": "This page doesn't exist",
  "Ticket not found": "This ticket doesn't exist",
  "Run not found": "This run doesn't exist",
  "#general": "# general",
  "Direct message": "Bo",
  "Thread in a direct message": "Thread with Bo",
  "Checkout, board": "Checkout",
  "Checkout, settings": "Checkout",
  "PAY-1 Prices": "Prices",
  "Changes in PAY-1": "What Claude changed",
  "Computers of Acme": "Computers",
  "Connect a computer to Acme": "Connect a computer",
  "AI help in Acme": "AI help",
  "Connected tools in Acme": "Connected tools",
  "Agents of Acme": "Agents",
  "Create an agent in Acme": "Create an agent",
  "Claude – Acme": "Claude Agent",
  "Edit an agent of Acme": "Edit Claude",
  "Skills of Acme": "Skills",
  "Write a skill in Acme": "Write a skill",
  "Import a skill into Acme": "Import a skill",
  "notes – Acme": "notes",
  "notes, version 1 – Acme": "notes",
  "notes, version 1 compared with version 2 – Acme":
    "notes, version 1 compared with version 2",
  "Edit notes – Acme": "Edit notes",
  "Invite people – Acme": "Invite people",
};

async function check(
  page: Page,
  name: string,
  menu?: string,
  heading = headings[name] ?? name,
) {
  await expect(page).toHaveTitle(`${name} – Workngn`);
  await expect(
    page.getByRole("heading", { name: heading, exact: true }),
  ).toBeVisible();
  await expect(page.locator(".w-question, dialog[open]")).toHaveCount(0);
  if (
    menu?.endsWith("/example") ||
    menu?.startsWith("/account/") ||
    menu === "/password"
  )
    await openAccount(page);
  const current = page.locator('.sidebar a[aria-current="page"]');
  if (menu) await expect(current).toHaveAttribute("href", menu);
  else await expect(current).toHaveCount(0);
  if (name === "Search")
    await expect(page.locator(".sidebar").getByRole("searchbox")).toBeVisible();
}

async function bookmark(
  owner: Page,
  path: string,
  name: string,
  menu?: string,
  heading?: string,
) {
  await test.step(path, async () => {
    const saved = new URL(path, pageAddress).href;
    const page = await owner.context().newPage();
    const second = await owner.context().newPage();
    const verify = async (tab: Page) => {
      await tab.bringToFront();
      await check(tab, name, menu, heading);
      if (path.includes("label=")) {
        await expect(tab.locator(".ticket-filters-missing")).toContainText(
          "a label",
        );
        await expect(tab.getByRole("main")).toContainText("Prices");
      }
      if (path.includes("?status=")) {
        const filters = tab.getByRole("region", { name: "Filters" });
        await expect(filters.getByLabel("Status")).toHaveValue("backlog");
        await expect(filters.getByLabel("Sort by")).toHaveValue("oldest");
      }
      const message = new URL(saved).searchParams.get("message");
      if (message === missingMessage) {
        await expect(tab.getByRole("main")).toContainText(
          "This message doesn't exist, or it was deleted.",
        );
      } else if (message) {
        const row = tab.locator(`[data-message-id="${message}"]`);
        await expect(row).toBeFocused();
        await expect(row).toBeInViewport();
      }
      if (path.includes("#who-may-use-it"))
        await expect(
          tab.getByRole("heading", { name: "Who may use it" }),
        ).toBeFocused();
      if (path.endsWith("#run-1") || path.endsWith("#current-run")) {
        const run = tab.locator(".ticket-runs > li");
        await expect(run).toBeFocused();
        await expect(run).toBeInViewport();
      }
      if (path.endsWith("/changes/1"))
        await expect(tab.locator(".changes-run")).toContainText("Run 1");
      if (path.endsWith("/versions/1"))
        await expect(tab.getByRole("main")).toContainText("This is version 1.");
    };
    const openSaved = async (tab: Page) => {
      // Playwright's new tab already has about:blank in its history.
      // Replace it so there really is no page before the bookmark.
      await tab.evaluate((url) => location.replace(url), saved);
      await verify(tab);
      expect(await tab.evaluate(() => history.length)).toBe(1);
    };
    try {
      await openSaved(page);
      const landed = page.url();
      if (name === "Home") expect(landed).toBe(new URL("/", saved).href);
      else if (menu && /^\/w\/[^/]+$/.test(path))
        expect(landed).toBe(new URL(menu, saved).href);
      else expect(landed).toBe(saved);
      await page.goBack();
      await expect(page).toHaveURL(landed);
      await verify(page);
      await page.reload();
      await verify(page);
      await expect(page).toHaveURL(landed);
      await openSaved(second);
      await expect(second).toHaveURL(landed);
      // Put a distinct document between visits, so both directions are observable.
      const away = new URL(
        path === "/forgot-password" ? "/reset-password" : "/forgot-password",
        pageAddress,
      ).href;
      const awayHeading = page.getByRole("heading", {
        name:
          path === "/forgot-password"
            ? "Open the link again"
            : "Forgot your password?",
        exact: true,
      });
      await page.goto(away);
      await expect(awayHeading).toBeVisible();
      await page.goBack();
      await expect(page).toHaveURL(landed);
      await verify(page);
      await page.goForward();
      await expect(page).toHaveURL(away);
      await expect(awayHeading).toBeVisible();
      await page.goto(saved);
      await verify(page);
      await page.goBack();
      await expect(page).toHaveURL(away);
      await expect(awayHeading).toBeVisible();
      await page.goForward();
      await expect(page).toHaveURL(landed);
      await verify(page);
      await expect(second).toHaveURL(landed);
      await verify(second);
    } finally {
      await second.close();
      await page.close();
    }
  });
}

test("account and public bookmarks in fresh tabs", async ({ open }) => {
  test.setTimeout(180_000);
  const { ana } = await startTeam(open);
  await ana.ask("POST", "/workspaces", { name: "Other" });
  const guest = await open("Guest");
  for (const [route, name, publicName] of otherPages) {
    const path = route === "*" ? "/unknown" : route;
    const menu =
      name === "Home"
        ? "/"
        : path.startsWith("/account/") || path === "/password"
          ? path
          : undefined;
    await bookmark(ana.page, path, name, menu);
    if (publicName) await bookmark(guest.page, path, publicName);
  }
});

test("a closed picture leaves no step after Forward", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await choose(ana, [
    { name: "sky.png", mimeType: "image/png", buffer: await page.screenshot() },
  ]);
  await expect(page.getByRole("progressbar")).toHaveCount(0);
  await ana.button("Send").click();
  await ana.hasSentAll();
  const photo = page.getByRole("link", { name: "sky.png" });
  await expect(photo).toBeVisible();
  await page.locator(".sidebar").getByRole("link", { name: /Inbox/ }).click();
  await expect(ana.heading("Inbox")).toBeVisible();
  await page
    .locator(".sidebar")
    .getByRole("link", { name: /^# general/ })
    .click();
  await expect(ana.heading("# general")).toBeVisible();
  await photo.click();
  const dialog = page.getByRole("dialog", { name: "sky.png" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(dialog).toBeHidden();
  await page.goForward();
  await expect
    .poll(() => page.evaluate(() => history.state?.largePicture))
    .toBeUndefined();
  await expect(dialog).toBeHidden();
  await page.goBack();
  await expect(ana.heading("Inbox")).toBeVisible();
});

test("workspace bookmarks in fresh tabs", async ({ open, newRunner }) => {
  test.setTimeout(420_000);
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
  await expect(ana.button("Stop Claude")).toBeVisible();
  await ana.button("Stop Claude").click();
  await expect(page.getByLabel("Status")).toHaveValue("backlog");
  const { agents } = await ana.ask("GET", `${api}/agents`);
  const agentId = agents[0].id;
  const skillId = crypto.randomUUID();
  const content = {
    description: "Write notes.",
    instructions: "Write.",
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
  const channel = new URL(bo.page.url()).pathname;
  const channelId = channel.split("/")[4];
  const threadId = crypto.randomUUID();
  await ana.ask("POST", `${api}/channels/${channelId}/messages`, {
    id: threadId,
    text: "Agenda",
  });
  const ids: Record<string, string | undefined> = {
    projectId,
    ticketId,
    channelId,
    threadId,
    skillId,
    agentId,
    number: "1",
    other: "2",
  };
  const project = `${base}/p/${projectId}`;
  for (const [route, name] of workspacePages) {
    const suffix = route.replace(/:(\w+)/g, (_, key) => ids[key] ?? "missing");
    const path = route
      ? `${base}/${suffix === "*" ? "unknown" : suffix}`
      : base;
    const group = route.split("/")[0] ?? "";
    const menu =
      !route || group === "c"
        ? channel
        : group === "p"
          ? project
          : ["search", "notifications", "invite", "tools", "*"].includes(group)
            ? undefined
            : `${base}/${group}`;
    await bookmark(page, path, name, menu);
  }
  await bookmark(page, `${channel}?message=${threadId}`, "#general", channel);
  await bookmark(
    page,
    `${channel}?message=${missingMessage}`,
    "#general",
    channel,
  );
  const reply = crypto.randomUUID();
  await ana.ask(
    "POST",
    `${api}/channels/${channelId}/messages/${threadId}/replies`,
    {
      id: reply,
      text: "Tomorrow",
    },
  );
  await bookmark(
    page,
    `${channel}/t/${threadId}?message=${reply}`,
    "Thread in #general",
    channel,
  );
  const { id: boId } = await bo.ask("GET", "/me");
  const talk = await ana.ask("POST", `${api}/direct-messages`, {
    people: [boId],
  });
  const message = crypto.randomUUID();
  await ana.ask("POST", `${api}/channels/${talk.id}/messages`, {
    id: message,
    text: "Lunch?",
  });
  const direct = `${base}/c/${talk.id}`;
  await bookmark(page, direct, "Direct message", direct);
  await bookmark(
    page,
    `${direct}/t/${message}`,
    "Thread in a direct message",
    direct,
  );
  await bookmark(
    page,
    `${project}?status=backlog&sort=oldest&label=${crypto.randomUUID()}`,
    "Checkout",
    project,
  );
  await bookmark(page, `${ticket}#run-1`, "PAY-1 Prices", project);
  await bookmark(page, `${ticket}#current-run`, "PAY-1 Prices", project);
  await bookmark(page, `${ticket}/changes/99`, "Run not found", project);
  await bookmark(
    page,
    `${base}/my-work?left=${boId}`,
    "Tickets to reassign",
    `${base}/my-work`,
  );
  await bookmark(
    page,
    `${project}/board?label=${crypto.randomUUID()}`,
    "Checkout, board",
    project,
  );
  const agent = `${base}/agents/${agentId}`;
  await bookmark(
    page,
    `${agent}#who-may-use-it`,
    "Claude – Acme",
    `${base}/agents`,
  );
  const missing = crypto.randomUUID();
  await bookmark(
    page,
    `${base}/c/${missing}`,
    "Channel not found",
    undefined,
    "This channel doesn't exist",
  );
  await bookmark(
    page,
    `${base}/p/${missing}`,
    "Project not found",
    undefined,
    "This project doesn't exist",
  );
  await bookmark(
    page,
    `${base}/skills/${skillId}/versions/99`,
    "notes – Acme",
    `${base}/skills`,
    "This version doesn't exist",
  );
  await bookmark(
    page,
    `${base}/skills/${missing}`,
    "Skill – Acme",
    `${base}/skills`,
    "This skill doesn't exist",
  );
  await bookmark(
    page,
    `${base}/agents/${missing}`,
    "Agent – Acme",
    `${base}/agents`,
    "This agent doesn't exist",
  );
  for (const view of [project, `${project}/board`])
    await bookmark(page, `${view}/t/${missing}`, "Ticket not found", project);
});

test("closing People leaves one Back to Inbox and Forward returns to the channel", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.locator(".sidebar").getByRole("link", { name: /Inbox/ }).click();
  await expect(ana.heading("Inbox")).toBeVisible();
  await page
    .locator(".sidebar")
    .getByRole("link", { name: /^# general/ })
    .click();
  await expect(ana.heading("# general")).toBeVisible();
  await page.getByRole("link", { name: "Show people" }).press("Enter");
  const people = ana.heading("People in #general");
  await expect(people).toBeVisible();
  await page.reload();
  await expect(people).toBeVisible();
  await page
    .getByRole("complementary", { name: "People in #general" })
    .getByRole("button", { name: "Close", exact: true })
    .click();
  await expect(people).toHaveCount(0);
  await expect(ana.heading("# general")).toBeVisible();
  await page.goBack();
  await expect(ana.heading("Inbox")).toBeVisible();
  await page.goForward();
  await expect(ana.heading("# general")).toBeVisible();
  await expect(people).toHaveCount(0);
});

test("a changed list returns to the row and never restores the archive question", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const api = `/workspaces/${new URL(page.url()).pathname.split("/")[2]}/skills`;
  const add = (name: string) =>
    ana.ask("POST", api, {
      id: crypto.randomUUID(),
      name,
      content: {
        description: "Write notes.",
        instructions: "Write.",
        files: [],
      },
    });
  for (let n = 10; n <= 40; n++) await add(`notes-${n}`);
  await page.getByRole("link", { name: "Skills", exact: true }).click();
  await expect(ana.heading("Skills")).toBeVisible();
  const row = page.getByRole("link", { name: /^notes-36/ });
  await row.scrollIntoViewIfNeeded();
  await expect(row).toBeInViewport();
  await row.press("Enter");
  await expect(ana.heading("notes-36")).toBeVisible();
  const ask = async () => {
    await ana.button("Archive skill").click();
    await expect(ana.button("Keep skill")).toBeVisible();
  };
  await ask();
  const copy = await page.context().newPage();
  try {
    await copy.goto(page.url());
    await expect(
      copy.getByRole("heading", { name: "notes-36", exact: true }),
    ).toBeVisible();
    await expect(
      copy.getByRole("button", { name: "Archive skill" }),
    ).toBeVisible();
    await expect(copy.getByRole("button", { name: "Keep skill" })).toHaveCount(
      0,
    );
  } finally {
    await copy.close();
  }
  await page.bringToFront();
  await expect(ana.button("Keep skill")).toBeVisible();
  await page.reload();
  await expect(ana.heading("notes-36")).toBeVisible();
  await expect(ana.button("Keep skill")).toHaveCount(0);
  await ask();
  await add("notes-01");
  await page.goBack();
  await expect(ana.heading("Skills")).toBeVisible();
  await expect(page.getByRole("link", { name: /^notes-01/ })).toBeAttached();
  await expect(row).toBeFocused();
  await expect(row).toBeInViewport();
  await page.goForward();
  await expect(ana.heading("notes-36")).toBeVisible();
  await expect(ana.button("Keep skill")).toHaveCount(0);
});

test("Forward after closing the phone menu leaves one Back to the channel", {
  tag: "@webkit",
}, async ({ open }) => {
  const { bo } = await startTeam(open, { phone: true });
  const { page } = bo;
  await openMenu(page);
  await page.locator(".sidebar").getByRole("link", { name: /Inbox/ }).tap();
  await expect(bo.heading("Inbox")).toBeVisible();
  await openMenu(page);
  await page.goBack();
  const menu = page.getByRole("button", { name: /^Menu/ });
  await expect(menu).toHaveAttribute("aria-expanded", "false");
  await page.goForward();
  await expect
    .poll(() => page.evaluate(() => history.state?.overPage))
    .toBeUndefined();
  await expect(bo.heading("Inbox")).toBeVisible();
  await page.goBack();
  await expect(bo.heading("# general")).toBeVisible();
});

test("a folded group keeps the open channel marked across visits and tabs", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const channel = page.url();
  const folded = async (tab: Page) => {
    await expect(
      tab.getByRole("button", { name: "Channels", exact: true }),
    ).toHaveAttribute("aria-expanded", "false");
    await expect(
      tab.locator('.sidebar a[aria-current="page"]'),
    ).toHaveAttribute("href", new URL(channel).pathname);
  };
  await ana.button("Channels").press("Space");
  await folded(page);
  await page.locator(".sidebar").getByRole("link", { name: /Inbox/ }).click();
  await expect(ana.heading("Inbox")).toBeVisible();
  await page.goBack();
  await expect(ana.heading("# general")).toBeVisible();
  await folded(page);
  await page.reload();
  await expect(ana.heading("# general")).toBeVisible();
  await folded(page);
  const other = await page.context().newPage();
  try {
    await other.goto(channel);
    await expect(
      other.getByRole("heading", { name: "# general", exact: true }),
    ).toBeVisible();
    await folded(other);
    await page.bringToFront();
    await page.goForward();
    await expect(ana.heading("Inbox")).toBeVisible();
    await expect(ana.button("Channels")).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    await folded(other);
  } finally {
    await other.close();
  }
});
