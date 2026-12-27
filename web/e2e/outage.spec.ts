import { expect } from "@playwright/test";
import { startTeam, test } from "./journey";
import type { Person } from "./person";
import { afterPaint } from "./wait";

test("seven people work through an hour of trouble in #app", async ({
  open,
}) => {
  test.setTimeout(120_000);
  const { ana, bo } = await startTeam(open);
  const workspace = ana.page.url().split("/w/")[1]?.split("/")[0];
  const base = `/workspaces/${workspace}`;
  const { id } = await ana.ask("POST", `${base}/channels`, {
    name: "app",
    private: false,
  });
  const channel = `${base}/channels/${id}`;
  const path = `/w/${workspace}/c/${id}`;
  const join = async (name: string) => {
    const person = await open(name, { phone: name === "Cem" });
    const invite = await ana.ask("POST", `${base}/invitations`);
    await person.createAccount({ invitation: invite.code });
    await person.ask("PUT", `${channel}/membership`);
    return person;
  };
  await bo.ask("PUT", `${channel}/membership`);
  const cem = await join("Cem");
  const dan = await join("Dan");
  const eva = await join("Eva");
  const flo = await join("Flo");
  const gia = await join("Gia");
  const writer = ({ page }: Person) =>
    page.getByRole("textbox", { name: "Message #app" });
  async function arrive(person: Person) {
    await person.page.goto(path);
    await expect(writer(person)).toBeVisible();
  }
  const rows = ({ page }: Person) =>
    page.locator(".channel .messages > .message");
  const send = (who: Person, text: string, thread?: string) =>
    who.ask(
      "POST",
      `${channel}/messages${thread ? `/${thread}/replies` : ""}`,
      { id: crypto.randomUUID(), text },
    );

  // Dan wants the first warning and then only a mention by name.
  await dan.page.addInitScript(() => {
    const notices: string[] = [];
    Object.defineProperty(window, "Notification", {
      value: class {
        static permission = "granted";
        constructor(_title: string, options: { body: string }) {
          notices.push(options.body);
          document.documentElement.dataset.notices = JSON.stringify(notices);
        }
        close() {}
      },
    });
  });
  const notices = () =>
    dan.page.evaluate(() =>
      JSON.parse(document.documentElement.dataset.notices ?? "[]"),
    );
  // Deliver the ten real messages in one burst even on a slow test server.
  let hold = false;
  const pending: (() => void)[] = [];
  let sent = 0;
  await bo.page.routeWebSocket(/\/live/, (route) => {
    route.connectToServer().onMessage((frame) => {
      if (hold) {
        pending.push(() => route.send(frame));
        if (JSON.parse(String(frame)).kind === "message_sent") sent++;
      } else route.send(frame);
    });
  });
  await arrive(ana);
  await arrive(bo);
  const firstInbox = dan.page.waitForResponse(`**${base}/inbox`);
  await dan.page.goto(`/w/${workspace}/channels`);
  await expect(dan.heading("All channels")).toBeVisible();

  await (await firstInbox).finished();

  // 14:05. Ana gives each investigation a thread.
  const topics = ["Checkout is down", "Database", "Network", "Rollback"];
  const roots: string[] = [];
  for (const topic of topics) roots.push((await send(ana, topic)).id);
  await send(ana, "<@channel> Shop closed");
  await expect.poll(notices).toEqual(["@channel Shop closed"]);
  await dan.page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name: /^# app/ })
    .click();
  await expect(writer(dan)).toBeVisible();
  await dan.page.getByText("Channel settings", { exact: true }).click();
  await dan.page
    .getByLabel("Notifications", { exact: true })
    .selectOption("Muted");
  await expect(dan.page.getByText("Saved.", { exact: true })).toBeVisible();
  await dan.page
    .getByRole("link", { name: "All channels", exact: true })
    .first()
    .click();
  await expect(dan.heading("All channels")).toBeVisible();

  const log = Array.from({ length: 900 }, (_, i) => `error ${i}`).join("\n");
  await writer(bo).fill(["~~~log", log, "~~~"].join("\n"));
  await writer(bo).press("Enter");
  const details = rows(ana).locator("details").filter({ hasText: "900 lines" });
  const summary = details.locator("summary");
  await expect(summary).toBeVisible();
  await expect(details.locator("pre")).toBeHidden();
  await ana.page.evaluate(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: {
        writeText: async (text: string) => {
          document.documentElement.dataset.copied = text;
        },
      },
    });
  });
  await summary.press("Enter");
  await expect(details.locator("pre")).toBeVisible();
  expect(
    await details.evaluate((element) => element.clientHeight < innerHeight),
  ).toBe(true);
  // The box to write in can cover the end of a newly opened log.
  const copy = details.getByRole("button", { name: "Copy text" });
  await expect
    .poll(() =>
      copy.evaluate((button) => {
        const { x, y, width, height } = button.getBoundingClientRect();
        return button.contains(
          document.elementFromPoint(x + width / 2, y + height / 2),
        );
      }),
    )
    .toBe(true);
  await copy.click();
  await expect
    .poll(() =>
      ana.page.evaluate(() => document.documentElement.dataset.copied),
    )
    .toBe(log);
  await summary.press("Enter");
  await expect(details.locator("pre")).toBeHidden();
  const chooser = bo.page.waitForEvent("filechooser");
  await bo.button("Add files").click();
  await (await chooser).setFiles({
    name: "shop.png",
    mimeType: "image/png",
    buffer: await bo.page.screenshot(),
  });
  await expect(bo.page.getByText("shop.png is ready to send.")).toBeAttached();
  await bo.button("Send").click();
  await expect(ana.page.getByRole("link", { name: "shop.png" })).toBeVisible();

  const first = rows(bo).first();
  await ana.page.locator(".channel .message").first().hover();
  await rows(ana)
    .first()
    .getByRole("link", { name: "Reply", exact: true })
    .click();
  const reply = ana.page.getByRole("textbox", { name: "Reply", exact: true });
  await expect(reply).toBeFocused();
  await reply.fill("Eva checks the queue");
  await Promise.all(roots.map((root, i) => send(eva, `Checking ${i}`, root)));
  for (const root of roots)
    await expect(
      bo.page.locator(`[data-message-id="${root}"] .thread-links`),
    ).toContainText("1 reply");
  await send(flo, "Found the delay", roots[2]);
  await expect(rows(bo).nth(2)).toContainText("2 replies");
  await ana.ask("PATCH", `${channel}/messages/${roots[0]}`, {
    textFrom: topics[0],
    text: "Card checkout is down",
  });
  await expect(first).toContainText("Card checkout is down");
  await expect(first).toHaveAttribute("data-message-id", roots[0] as string);
  await expect(reply).toHaveValue("Eva checks the queue");
  await reply.press("Enter");
  await expect(first).toContainText("2 replies");
  await expect(rows(bo)).toHaveCount(7);

  await bo.saveAll(Array.from({ length: 243 }, (_, i) => `Update ${i + 8}`));
  await expect(rows(bo)).toHaveCount(250);
  // 14:40. Cem is a member opening the channel on a phone for the first time.
  await arrive(cem);
  const line = cem.page.locator(".channel .new-line");
  await expect(line).toBeInViewport();
  await expect(cem.page.locator(".channel .new-line + .message")).toContainText(
    "Card checkout is down",
  );
  await expect(rows(cem)).toHaveCount(250);
  const latest = cem.page.getByRole("button", {
    name: /^Go to newest \(\d+\)$/,
  });
  await expect(latest).toBeVisible();
  await afterPaint(cem.page);
  const remaining = Number(/\((\d+)\)/.exec(await latest.innerText())?.[1]);
  expect(remaining).toBeGreaterThan(200);
  await latest.tap();
  await expect(cem.message("Update 250")).toBeInViewport();
  await cem.button("Go to new messages").tap();
  await expect(line).toBeInViewport();
  await expect(
    cem.page.locator(".channel .new-line + .message"),
  ).toHaveAttribute(
    "data-message-id",
    (await rows(cem)
      .nth(250 - remaining)
      .getAttribute("data-message-id")) as string,
  );

  // Bo reads an earlier update while the others send ten messages together.
  await expect(
    bo.page
      .getByRole("navigation", { name: "Channels" })
      .getByRole("link", { name: "# app", exact: true }),
  ).toBeVisible();
  const box = writer(bo);
  await box.fill("Keep ");
  const anchor = bo.message("Update 100");
  await anchor.evaluate((row) => row.scrollIntoView({ block: "center" }));
  await afterPaint(bo.page);
  const top = () => anchor.evaluate((row) => row.getBoundingClientRect().top);
  const before = await top();
  hold = true;
  await Promise.all(
    Array.from({ length: 10 }, (_, i) => send(i % 2 ? eva : gia, `Burst ${i}`)),
  );
  await expect.poll(() => sent).toBe(10);
  const typing = bo.page.keyboard.type("the queue open", { delay: 50 });
  await expect(box).toHaveValue(/^Keep t/);
  hold = false;
  for (const deliver of pending) deliver();
  await typing;
  await expect(rows(bo)).toHaveCount(260);
  await expect(box).toHaveValue("Keep the queue open");
  await expect(bo.button("Go to newest (10)")).toBeVisible();
  expect(await top()).toBeCloseTo(before, 0);
  await ana.ask("PATCH", `${channel}/messages/${roots[0]}`, {
    textFrom: "Card checkout is down",
    text: "Card checkout is down\nEva is checking the queue",
  });
  await expect(first).toContainText("Eva is checking the queue");
  expect(await top()).toBeCloseTo(before, 0);
  await ana.ask("DELETE", `${channel}/messages/${roots[1]}`);
  await expect(rows(bo).nth(1)).toContainText("Message deleted");
  await expect(rows(bo).nth(1)).toHaveAttribute(
    "data-message-id",
    roots[1] as string,
  );
  expect(await top()).toBeCloseTo(before, 0);

  await send(gia, "<@channel> Retrying");
  await bo.saveAll(Array.from({ length: 38 }, (_, i) => `Retry ${i + 1}`));
  const danId = (await dan.ask("GET", "/me")).id;
  await send(ana, `<@person:${danId}> Shop open again`);
  await expect(rows(bo)).toHaveCount(300);
  await expect
    .poll(notices)
    .toEqual(["@channel Shop closed", "@Dan Shop open again"]);
  await dan.page.getByRole("link", { name: /^Inbox/ }).click();
  const inbox = dan.page.getByRole("list", { name: "Your inbox" });
  await expect(inbox).toContainText("Shop closed");
  await expect(inbox).toContainText("Shop open again");
});
