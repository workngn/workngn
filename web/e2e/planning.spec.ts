import { expect } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { agentTeam } from "./agentRuns";
import { test } from "./journey";
import type { Person } from "./person";
import { openProject, title, ways } from "./ticketing";

type Ticket = components["schemas"]["Ticket"];
const columns = [
  "backlog",
  "todo",
  "in_progress",
  "in_review",
  "done",
  "cancelled",
] as const;
const order = (person: Person) =>
  person.page
    .locator(".w-board .w-column")
    .evaluateAll((sections) =>
      sections.map((section) =>
        Array.from(
          section.querySelectorAll<HTMLElement>("[data-ticket]"),
          (card) => card.dataset.ticket,
        ),
      ),
    );
const card = (person: Person, n: number) =>
  person.page.locator("[data-ticket]").filter({
    has: person.page.locator(".w-ticket-number", {
      hasText: new RegExp(`^PAY-${n}$`),
    }),
  });

test("six people plan from 80 tickets and read back the same list", {
  tag: "@webkit",
}, async ({ open, newRunner }) => {
  test.setTimeout(180_000);
  const { ana, bo } = await agentTeam(open, newRunner());
  const [, , workspace, , project] = new URL(ana.page.url()).pathname.split(
    "/",
  );
  const root = `/workspaces/${workspace}`;
  const path = `${root}/projects/${project}/tickets`;
  async function join(name: string) {
    const person = await open(name, { cable: name === "Dan" });
    const invite = await ana.ask("POST", `${root}/invitations`);
    await person.createAccount({ invitation: invite.code });
    return person;
  }
  const cem = await join("Cem"),
    dan = await join("Dan"),
    eva = await join("Eva"),
    fay = await join("Fay");
  const general = new URL(bo.page.url()).pathname;
  const team = [ana, bo, cem, dan, eva, fay];
  const ids = new Map<number, string>();
  const ticket = (n: number) => `${root}/tickets/${ids.get(n)}`;
  for (let n = 1; n <= 80; n++) {
    const id = crypto.randomUUID();
    await ana.ask("POST", path, {
      id,
      title: `Plan ${n}`,
      status: columns[(n - 1) % 4],
    });
    ids.set(n, id);
  }
  await Promise.all(
    team.map(async (person) => {
      await person.page.setViewportSize({ width: 1900, height: 900 });
      if (person !== ana && person !== bo) await person.arriveAt(general);
      await openProject(person);
      await ways(person, "View").getByRole("link", { name: "Board" }).click();
      await expect(
        person.page.getByRole("group", { name: "Board of Checkout" }),
      ).toBeVisible();
    }),
  );
  const read = async (): Promise<Ticket[]> =>
    (await ana.ask("GET", path)).tickets;
  async function agree(filtered = false, people = team) {
    const rows = await read();
    await Promise.all(
      people.map(async (person) => {
        const expected = columns.map((status) =>
          rows
            .filter(
              (one) =>
                one.status === status &&
                (!filtered || person !== ana || one.priority === "none"),
            )
            .sort((a, b) => (a.place < b.place ? -1 : 1))
            .map((one) => one.id),
        );
        await expect
          .poll(() => order(person), { message: person.name, timeout: 2000 })
          .toEqual(expected);
      }),
    );
  }
  await agree();
  for (const person of team)
    await expect(card(person, 78)).toContainText("Plan 78");

  // Both menus are open before either person moves the same ticket.
  await Promise.all(
    [bo, cem].map((person) => person.button("Move PAY-78").click()),
  );
  const saved = bo.page.waitForResponse(
    (response) =>
      response.request().method() === "PATCH" &&
      response.url().endsWith(ticket(78)),
  );
  await bo.button("Done").click();
  expect((await saved).ok()).toBe(true);
  await expect(cem.button("Backlog")).toBeVisible();
  await cem.button("Backlog").click();
  await expect(card(bo, 78)).toContainText(
    "A later move put this ticket in Backlog.",
  );
  await expect(bo.page.locator(".board-said")).not.toContainText(
    "is now in Done",
  );
  await agree();
  await Promise.all([
    eva.ask("PATCH", ticket(79), { status: "done", place: {} }),
    fay.ask("PATCH", ticket(80), { status: "done", place: {} }),
  ]);
  expect((await read()).filter((one) => one.status === "done")).toHaveLength(2);
  await agree();

  // Check the text in the form and count actual card mutations for the saved edit.
  await card(ana, 77).getByRole("link").click();
  await expect(ana.heading("Plan 77")).toBeVisible();
  await ana.button("Edit title and description").click();
  await title(ana).fill("Review payments");
  await bo.ask("PATCH", ticket(77), { status: "todo" });
  await agree();
  await expect(title(ana)).toHaveValue("Review payments");
  const watches = await Promise.all(
    team.map((person) =>
      person.page.evaluateHandle(() => {
        const touched = new Set<Element>();
        const observer = new MutationObserver((records) => {
          for (const record of records) {
            const element =
              record.target instanceof Element
                ? record.target
                : record.target.parentElement;
            const item = element?.closest("[data-ticket]");
            if (item) touched.add(item);
          }
        });
        const board = document.querySelector(".w-board");
        if (!board) throw new Error("Missing board");
        observer.observe(board, {
          subtree: true,
          characterData: true,
          childList: true,
          attributes: true,
        });
        return { observer, touched };
      }),
    ),
  );
  await ana.button("Save changes").click();
  await expect(ana.heading("Review payments")).toBeVisible();
  await Promise.all(
    team.map((person) =>
      expect(card(person, 77)).toContainText("Review payments"),
    ),
  );
  const counts = await Promise.all(
    watches.map((watch) =>
      watch.evaluate(({ observer, touched }) => {
        observer.disconnect();
        return touched.size;
      }),
    ),
  );
  console.info("Cards changed in the page out of 80", counts);
  expect(counts).toEqual([1, 1, 1, 1, 1, 1]);
  await ana.button("Close").click();
  await expect(ana.heading("Review payments")).toHaveCount(0);
  await agree();

  for (const title of ["Receipts", "Refunds", "Retries"]) {
    const child = await eva.ask("POST", path, {
      id: crypto.randomUUID(),
      title,
    });
    await eva.ask("POST", `${ticket(77)}/links`, {
      kind: "sub_ticket",
      ticketId: child.id,
    });
    await agree();
  }
  const priority = ana.page
    .getByRole("region", { name: "Filters" })
    .getByLabel("Priority");
  await priority.selectOption("None");
  await card(ana, 74).press("Space");
  await expect(card(ana, 74)).toContainText("Picked up");
  await bo.ask("PATCH", ticket(74), { status: "done", priority: "urgent" });
  await expect(card(ana, 74)).toContainText("Urgent");
  await expect(card(ana, 74)).toBeFocused();
  await ana.page.keyboard.press("Escape");
  await expect(ana.page.getByText("Your filters hide PAY-74.")).toBeVisible();
  await expect(card(bo, 74)).toContainText("Urgent");
  await agree(true);
  await ana.button("Clear filters").click();
  await agree();

  await card(ana, 73).getByRole("link").click();
  await expect(ana.heading("Plan 73")).toBeVisible();
  const panel = ana.page.getByRole("complementary", { name: "PAY-73" });
  await panel.getByLabel("Assignee").selectOption("Claude");
  await expect(card(bo, 73)).toContainText("Claude");
  await expect(panel.getByLabel("Status")).toHaveValue("backlog");
  await ana.button("Close").click();
  await expect(ana.heading("Plan 73")).toHaveCount(0);
  await agree();

  // Hold a finger down on a narrow board. The move shows up on release.
  await dan.page.setViewportSize({ width: 375, height: 800 });
  const held = card(dan, 70);
  await expect(held).toBeVisible();
  await held.dispatchEvent("pointerdown", { pointerType: "touch" });
  await cem.ask("PATCH", ticket(70), { status: "in_review", priority: "high" });
  await expect(held).toContainText("High");
  await expect(held).toBeVisible();
  await held.dispatchEvent("pointerup", { pointerType: "touch" });
  await expect(held).toBeHidden();
  await agree();
  await dan.page.setViewportSize({ width: 1900, height: 900 });

  await dan.loseConnection("now", true);
  const minute = new Promise((resolve) => setTimeout(resolve, 60_000));
  await ana.button("Add a ticket to Todo").click();
  const draft = ana.page.getByLabel("New ticket in Todo");
  await draft.fill("Still writing");
  const scroll = await ana.page.evaluate(() => {
    window.scrollTo(0, 160);
    return window.scrollY;
  });
  expect(scroll).toBeGreaterThan(0);
  for (const status of ["done", "in_review", "backlog"]) {
    await fay.ask("PATCH", ticket(75), { status });
    await agree(
      false,
      team.filter((person) => person !== dan),
    );
  }
  await expect(draft).toBeFocused();
  await expect(draft).toHaveValue("Still writing");
  expect(await ana.page.evaluate(() => window.scrollY)).toBe(scroll);
  await draft.press("Escape");
  await expect(draft).toHaveCount(0);
  await minute;
  // What happened to the move was said, and doesn't stay on the card for the rest of the hour.
  await expect(card(bo, 78)).not.toContainText("A later move");
  const first = dan.page.waitForFunction((id) => {
    const at = Array.from(document.querySelectorAll(".w-column")).findIndex(
      (section) => section.querySelector(`[data-ticket="${id}"]`),
    );
    return at >= 0 && at !== 2 ? { at } : false;
  }, ids.get(75));
  await dan.getConnectionBack();
  await agree();
  expect(await (await first).jsonValue()).toEqual({ at: 0 });

  // Six independent clients send groups of changes without waiting for live news.
  for (let start = 0; start < 200; start += team.length) {
    await Promise.all(
      team.map(async (person, i) => {
        const n = start + i;
        if (n >= 200) return;
        const target = 1 + ((n * 37) % 72);
        await person.ask(
          "PATCH",
          ticket(target),
          n % 5 === 0
            ? { title: `Updated ${n}` }
            : n % 5 === 1
              ? { priority: n % 2 ? "low" : "high" }
              : { status: columns[(n + Math.floor(n / 6)) % 4], place: {} },
        );
      }),
    );
  }
  await agree();
  const newest = (await read())
    .sort((a, b) => b.number - a.number)
    .map((one) => one.id);
  await Promise.all(
    team.map(async (person) => {
      await ways(person, "View").getByRole("link", { name: "List" }).click();
      const rows = person.page.locator("a[data-list-row]");
      await expect(rows).toHaveCount(50);
      await person.button("Show more").click();
      await expect(rows).toHaveCount(83);
      expect(
        await rows.evaluateAll((links) =>
          links.map((link) => link.getAttribute("data-list-row")),
        ),
      ).toEqual(newest);
    }),
  );
});
