import { expect, type Route } from "@playwright/test";
import { startTeam, test } from "./journey";
import { tabKey } from "./keys";
import { openMenu } from "./menu";
import type { Person } from "./person";
import { signIn, signOut } from "./signing";
import { slowList } from "./slowList";
import { openForm, title } from "./ticketing";

const sidebar = (person: Person) =>
  person.page.getByRole("navigation", { name: "Projects" });
const main = (person: Person) => person.page.getByRole("main");

const openSettings = (person: Person) =>
  person.page.getByText("Project settings").click();

async function createProject(
  person: Person,
  name: string,
  prefix: string,
  home = "# general",
) {
  await sidebar(person).getByRole("link", { name: "All projects" }).click();
  await expect(person.heading("All projects")).toBeVisible();
  await person.button("Create project").click();
  await person.page.getByLabel("Name").fill(name);
  await person.page.getByLabel("Prefix").fill(prefix);
  await expect(
    person.page.getByLabel("Home channel"),
  ).toHaveAccessibleDescription(
    /Each ticket you create in the project starts a conversation in the home channel/,
  );
  await person.page.getByLabel("Home channel").selectOption(home);
  await person.button("Create project").click();
}

test("Ana creates a project, and both change it without reloading", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await createProject(ana, "Web app", "app");
  await expect(ana.heading("Web app")).toBeVisible();
  await expect(main(ana)).toContainText("Tickets start with APP.");
  await expect(main(ana)).toContainText("Talk about them in # general.");

  // Bo sees it appear, and opens it.
  await sidebar(bo).getByRole("link", { name: "APP Web app" }).click();
  await expect(bo.heading("Web app")).toBeVisible();

  await openSettings(ana);
  await openSettings(bo);
  // Bo is typing a prefix while Ana changes the name. Both changes stay.
  await bo.page.getByLabel("Prefix").fill("web");
  await ana.page.getByLabel("Name").fill("Website");
  await ana.button("Save changes").click();
  await expect(ana.page.getByText("The changes are saved.")).toBeVisible();
  await expect(bo.heading("Website")).toBeVisible();
  await expect(bo.page.getByLabel("Name")).toHaveValue("Website");
  await expect(bo.page.getByLabel("Prefix")).toHaveValue("web");
  await bo.button("Save changes").click();
  await expect(
    sidebar(ana).getByRole("link", { name: "WEB Website" }),
  ).toBeVisible();
  await expect(ana.page.getByLabel("Prefix")).toHaveValue("WEB");

  // The same prefix again is refused, and what Ana typed stays.
  await createProject(ana, "Another", "web");
  await expect(ana.page.getByRole("alert")).toHaveText(
    "This prefix can't be used. Choose another one.",
  );
  await expect(ana.page.getByLabel("Name")).toHaveValue("Another");
});

test("a project in an archived channel can be read, but not changed", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  await page.getByRole("link", { name: "All channels" }).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await ana.button("Create channel").click();
  await page.getByLabel("Name").fill("shop");
  await ana.button("Create channel").click();
  await expect(ana.heading("# shop")).toBeVisible();

  // Bo has picked the channel for a project when Ana archives it. Bo has to pick again.
  await sidebar(bo).getByRole("link", { name: "All projects" }).click();
  await bo.button("Create project").click();
  await bo.page.getByLabel("Home channel").selectOption("# shop");

  await sidebar(ana).getByRole("link", { name: "All projects" }).click();
  await expect(ana.heading("All projects")).toBeVisible();
  await ana.button("Create project").click();
  await page.getByLabel("Name").fill("Checkout");
  await page.getByLabel("Prefix").fill("PAY");
  await page.getByLabel("Home channel").selectOption("# shop");
  await ana.button("Create project").click();
  await expect(ana.heading("Checkout")).toBeVisible();
  await main(ana).getByRole("link", { name: "# shop" }).click();
  await page.getByText("Channel settings").click();
  await ana.button("Archive channel").click();
  await ana.button("Archive channel").click();

  await expect(
    bo.page.getByLabel("Home channel").locator("option:checked"),
  ).toHaveText("Choose a channel");
  await expect(bo.heading("In archived channels")).toBeVisible();
  const link = { name: "PAY Checkout" };
  await expect(sidebar(bo).getByRole("link", link)).toHaveCount(0);
  await main(bo).getByRole("link", link).click();
  await expect(main(bo)).toContainText("nobody can change this project");
  await openSettings(bo);
  await expect(bo.heading("Name and prefix")).toBeVisible();
  await expect(bo.button("New label")).toHaveCount(0);
  await expect(bo.button("Save changes")).toHaveCount(0);

  await ana.button("Restore channel").click();
  await expect(bo.button("Save changes")).toBeVisible();
  await expect(sidebar(bo).getByRole("link", link)).toBeVisible();
});

test("Ana creates a project with only the keyboard", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { keyboard } = ana.page;
  await sidebar(ana).getByRole("link", { name: "All projects" }).focus();
  await keyboard.press("Enter");
  await expect(ana.heading("All projects")).toBeVisible();
  await ana.button("Create project").focus();
  await keyboard.press("Enter");
  await expect(ana.page.getByLabel("Name")).toBeFocused();
  await keyboard.type("Web app");
  await keyboard.press(tabKey(ana.page));
  await expect(ana.page.getByLabel("Prefix")).toHaveValue("WA");
  await keyboard.press("ControlOrMeta+a");
  await keyboard.type("app");
  await keyboard.press(tabKey(ana.page));
  await expect(ana.page.getByLabel("Home channel")).toBeFocused();
  await keyboard.type("# gen");
  await keyboard.press(tabKey(ana.page));
  await expect(ana.button("Create project")).toBeFocused();
  await keyboard.press("Enter");
  await expect(ana.heading("Web app")).toBeVisible();
  await expect(
    sidebar(ana).getByRole("link", { name: "APP Web app" }),
  ).toBeVisible();
});

test("the projects fit on a phone, also with long names", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { phone: true });
  const name = "Verylongword".repeat(6);
  await bo.page.setViewportSize({ width: 320, height: 640 });
  await createProject(ana, name, "LONGER");
  const fits = async () => {
    const tooWide = await bo.page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(tooWide, "pixels that stick out at the side").toBeLessThanOrEqual(0);
  };
  await openMenu(bo.page); // closed on a phone
  await sidebar(bo).getByRole("link", { name: "All projects" }).tap();
  const link = main(bo).getByRole("link", { name: `LONGER ${name}` });
  await expect(link).toBeVisible();
  await fits();
  await link.tap();
  await expect(bo.heading(name)).toBeVisible();
  await fits();
});

/** Holds back the answers to one kind of request, after the server has done the work. */
async function holdAnswers(person: Person, method: string) {
  let letGo = () => {};
  const free = new Promise<void>((done) => {
    letGo = done;
  });
  const bodies: unknown[] = [];
  await person.page.route(/\/projects(\/[^/]+)?$/, async (route: Route) => {
    if (route.request().method() !== method) return route.fallback();
    bodies.push(route.request().postDataJSON());
    const response = await route.fetch();
    await free;
    await route.fulfill({ response });
  });
  return { bodies, letGo };
}

/** Everything the server says live goes through "pass". Returns a way to say something else. */
async function listenIn(person: Person, pass: (update: Update) => boolean) {
  let say: (update: Update) => void = () => {};
  let number = 0;
  await person.page.routeWebSocket(/\/live/, (page) => {
    const server = page.connectToServer();
    server.onMessage((text) => {
      const update: Update = JSON.parse(String(text));
      number = update.number ?? number;
      if (pass(update)) page.send(text);
    });
    say = (update) => page.send(JSON.stringify({ number, ...update }));
  });
  await person.page.reload();
  await expect(person.heading("# general")).toBeVisible();
  return (update: Update) => say(update);
}
type Update = { kind: string; number?: number; reload?: boolean };

test("what Ana types during a slow save stays, and only changes are sent", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const name = page.getByLabel("Name");
  const prefix = page.getByLabel("Prefix");
  await createProject(ana, "Billing", "BILL");
  await expect(ana.heading("Billing")).toBeVisible();
  await createProject(ana, "Web app", "APP");
  await expect(ana.heading("Web app")).toBeVisible();

  await openSettings(ana);
  const { bodies, letGo } = await holdAnswers(ana, "PATCH");
  await name.fill("Website");
  await ana.button("Save changes").click();
  const first = { name: "Website", nameFrom: "Web app" };
  await expect.poll(() => bodies).toEqual([first]);
  await ana.button("Save changes").click({ force: true }); // too fast
  await name.fill("Website and shop");
  await prefix.fill("web");
  letGo();
  await expect(ana.heading("Website")).toBeVisible();
  await expect(ana.button("Save changes")).toHaveAttribute(
    "aria-disabled",
    "false",
  );
  await expect(name).toHaveValue("Website and shop");
  await expect(prefix).toHaveValue("web");
  await expect(page.getByText("The changes are saved.")).toHaveCount(0);
  await ana.button("Save changes").click();
  await expect(page.getByText("The changes are saved.")).toBeVisible();
  expect(bodies).toEqual([
    first,
    {
      name: "Website and shop",
      nameFrom: "Website",
      prefix: "web",
      prefixFrom: "APP",
    },
  ]);

  // After a save the fields follow what others change.
  await sidebar(bo).getByRole("link", { name: "WEB Website and shop" }).click();
  await expect(bo.heading("Website and shop")).toBeVisible();
  await openSettings(bo);
  await bo.page.getByLabel("Name").fill("Shop");
  await bo.button("Save changes").click();
  await expect(name).toHaveValue("Shop");

  // What she types here doesn't follow her to another project.
  await name.fill("Half a na");
  await sidebar(ana).getByRole("link", { name: "BILL Billing" }).click();
  await expect(ana.heading("Billing")).toBeVisible();
  await openSettings(ana);
  await expect(name).toHaveValue("Billing");
});

test("a slow new project is created once, and doesn't pull Ana back", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { bodies, letGo } = await holdAnswers(ana, "POST");
  await createProject(ana, "Web app", "APP");
  await ana.button("Create project").click({ force: true }); // too fast
  await expect.poll(() => bodies.length).toBe(1);
  // The news about the project can be faster than the answer. Then its row names the channel too.
  await expect(
    sidebar(ana).getByRole("link", { name: "APP Web app" }),
  ).toBeVisible();
  await ana.page.getByRole("link", { name: "# general", exact: true }).click();
  await expect(ana.heading("# general")).toBeVisible();
  const answered = ana.page.waitForResponse(
    (response) => response.request().method() === "POST",
  );
  letGo();
  await (await answered).finished();
  await ana.say("Still here");
  await ana.sees("Still here");
  await expect(ana.heading("# general")).toBeVisible();
  await expect(
    sidebar(ana).getByRole("link", { name: "APP Web app" }),
  ).toBeVisible();
  expect(bodies).toHaveLength(1);
});

test("Ana tries again after a lost answer, and gets the one project", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  let lost = 0;
  await page.route(/\/projects$/, async (route: Route) => {
    if (route.request().method() !== "POST" || lost++) return route.fallback();
    await route.fetch(); // the server has saved it
    await route.abort();
  });
  await createProject(ana, "Web app", "APP");
  await expect(page.getByRole("alert")).toContainText("can't be reached");
  await page.getByLabel("Name").fill("Website"); // she also changes her mind
  await ana.button("Create project").click();
  await expect(ana.heading("Website")).toBeVisible();
  await expect(sidebar(ana).getByRole("link")).toHaveText([
    "APP Website",
    "All projects",
  ]);
});

test("typed text stays while the home channel is archived and restored", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "All channels" }).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("shop");
  await ana.button("Create channel").click();
  await expect(ana.heading("# shop")).toBeVisible();
  await createProject(bo, "Checkout", "PAY", "# shop");
  await expect(bo.heading("Checkout")).toBeVisible();
  await openSettings(bo);
  await bo.page.getByLabel("Name").fill("Checkout and more");

  await ana.page.getByText("Channel settings").click();
  await ana.button("Archive channel").click();
  await ana.button("Archive channel").click();
  await expect(bo.button("Save changes")).toHaveCount(0);
  await expect(bo.heading("Checkout")).toBeFocused();
  await expect(
    bo.page
      .getByRole("status")
      .filter({ hasText: "The home channel is archived" }),
  ).toBeVisible();
  await ana.button("Restore channel").click();
  await expect(bo.page.getByLabel("Name")).toHaveValue("Checkout and more");
  await expect(bo.button("Save changes")).toBeVisible(); // the settings are open again
});

test("the list is loaded again after news about channels", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  await listenIn(bo, (update) => update.kind !== "projects_changed");
  await createProject(ana, "Web app", "APP");
  await expect(ana.heading("Web app")).toBeVisible();
  await ana.page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name: "# general" })
    .click();
  await ana.say("Created");
  await bo.sees("Created"); // so the news about the project was held back
  const link = sidebar(bo).getByRole("link", { name: "APP Web app" });
  await expect(link).toHaveCount(0);
  await ana.page.getByRole("link", { name: "All channels" }).click();
  await expect(ana.heading("All channels")).toBeVisible();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("shop");
  await ana.button("Create channel").click();
  await expect(link).toBeVisible();
});

test("the list is loaded again after missed updates", async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const say = await listenIn(
    bo,
    (update) => update.kind !== "projects_changed",
  );
  await createProject(ana, "Web app", "APP");
  await expect(ana.heading("Web app")).toBeVisible();
  await ana.page
    .getByRole("navigation", { name: "Channels" })
    .getByRole("link", { name: "# general" })
    .click();
  await ana.say("Created");
  await bo.sees("Created");
  const link = sidebar(bo).getByRole("link", { name: "APP Web app" });
  await expect(link).toHaveCount(0);
  say({ kind: "ready", reload: true });
  await expect(link).toBeVisible();
});

test("a busy list keeps up on a slow line, without a load for each change", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await createProject(ana, "Web app", "APP");
  const link = sidebar(bo).getByRole("link", { name: /^APP/ });
  await expect(link).toHaveText("APP Web app");
  /** Renames the project through the server, much faster than anyone could type. */
  const rename = (names: string[]) =>
    ana.page.evaluate(async (names) => {
      const [, , workspace, , project] = location.pathname.split("/");
      const { id } = await (await fetch("/api/v1/me")).json();
      for (const name of names) {
        const reply = await fetch(
          `/api/v1/workspaces/${workspace}/projects/${project}`,
          {
            method: "PATCH",
            headers: {
              "Content-Type": "application/json",
              "Workbench-Account": id,
            },
            body: JSON.stringify({ name }),
          },
        );
        if (!reply.ok) throw new Error(await reply.text());
      }
    }, names);
  await expect(ana.heading("Web app")).toBeVisible();
  const list = await slowList(bo.page, /\/projects$/);
  // Change the name while each of the first two answers is on its way.
  for (let n = 1; n <= 8; n++) {
    await rename([`Busy ${n}`]);
    if (n === 1 || n === 5) await list.held();
    if (n === 4) {
      list.next();
      await expect(link).toContainText("Busy");
    }
  }
  expect(await link.textContent()).toContain("Busy"); // while it's still busy
  list.release();
  await expect(link).toHaveText("APP Busy 8"); // and it doesn't stop too early
  list.reset();
  await rename(Array.from({ length: 40 }, (_, n) => `Fast ${n + 1}`));
  await list.held();
  list.release();
  await expect(link).toHaveText("APP Fast 40");
  expect(list.loads()).toBeLessThan(10);
});

test("a changed name that isn't saved waits for Bo while Ana uses the browser", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await createProject(ana, "Web app", "APP");
  await sidebar(bo).getByRole("link", { name: "APP Web app" }).click();
  await openSettings(bo);
  const name = bo.page.getByLabel("Name");
  const unsent = bo.page.getByText("Bo has unsent text here.");
  await name.fill("Website");
  const look = () =>
    bo.page.evaluate(() => window.dispatchEvent(new Event("focus")));
  const goBack = async () => {
    await sidebar(bo).getByRole("link", { name: /^APP/ }).click();
  };
  const other = await bo.page.context().newPage();
  await other.goto(new URL("/", bo.page.url()).href);
  await signOut(other);
  await signIn(other, "ana");
  await look();
  await expect(unsent).toBeVisible();
  await bo.button("Continue as Ana").click();
  await goBack();
  await openSettings(bo);
  await expect(name).toHaveValue("Web app"); // Ana sees nothing of it

  await signOut(other);
  await signIn(other, "bo");
  await look();
  await bo.button("Continue as Bo").click();
  await goBack();
  await bo.page.getByRole("link", { name: "Return to settings" }).click();
  await expect(name).toHaveValue("Website");
  await expect(name).toBeVisible();

  // Typing the old name again leaves nothing to save.
  await name.fill("Web app");
  await signOut(other);
  await signIn(other, "ana");
  await look();
  await expect(bo.button("Continue as Ana")).toBeVisible();
  await expect(unsent).toHaveCount(0);
});

test("Ana starts a workspace, project, channel and first ticket", async ({
  open,
}) => {
  const ana = await open("Ana");
  await ana.signUp();
  await ana.createWorkspace("Acme");
  const { page } = ana;
  await sidebar(ana).getByRole("link", { name: "All projects" }).click();
  await expect(ana.heading("No projects yet")).toBeVisible();
  await ana.button("Create project").click();
  await expect(ana.heading("No projects yet")).toHaveCount(0);
  const name = page.getByLabel("Name", { exact: true });
  const prefix = page.getByLabel("Prefix");
  await name.fill("Checkout");
  await expect(prefix).toHaveValue("CHE");
  await name.fill("Online shop");
  await expect(prefix).toHaveValue("OS");
  const home = page.getByLabel("Home channel");
  await expect(home).toHaveAccessibleDescription(
    /home channel can't change later/,
  );
  await expect(home.locator("option").last()).toHaveText("New channel");
  await home.selectOption("New channel");
  const channel = page.getByLabel("Channel name");
  await expect(channel).toHaveValue("online-shop");
  await expect(page.getByLabel("Who can see it")).toHaveValue("public");
  await channel.fill("general");
  await ana.button("Create project").click();
  await expect(channel).toHaveAccessibleDescription(
    /Another channel has that name/,
  );
  await expect(sidebar(ana).getByRole("link")).toHaveText(["All projects"]);
  await channel.fill("shop");
  await ana.button("Create project").click();
  await expect(ana.heading("Online shop")).toBeVisible();
  await expect(
    page.getByRole("navigation").getByRole("link", { name: /^# shop\b/ }),
  ).toBeVisible();
  await openForm(ana);
  await title(ana).fill("Add a cart");
  await ana.button("Create ticket").click();
  await expect(ana.heading("Add a cart")).toBeVisible();
  await expect(main(ana)).toContainText("OS-1");
});

test("a refused prefix keeps the new private channel, even after lost answers", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  await createProject(ana, "Web app", "APP");
  await expect(ana.heading("Web app")).toBeVisible();
  const { page } = ana;
  await sidebar(ana).getByRole("link", { name: "All projects" }).click();
  await ana.button("Create project").click();
  const name = page.getByLabel("Name", { exact: true });
  const prefix = page.getByLabel("Prefix");
  await name.fill("Apple");
  await expect(prefix).toHaveValue("");
  await name.fill("Shop");
  await expect(prefix).toHaveValue("SHO");
  await prefix.clear();
  await name.fill("Online shop");
  await expect(prefix).toHaveValue("");
  await prefix.fill("APP");
  await name.fill("Shop");
  await expect(prefix).toHaveValue("APP");
  const home = page.getByLabel("Home channel");
  await home.selectOption("New channel");
  await page.getByLabel("Who can see it").selectOption("private");
  const loseFirst = async (route: Route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await route.fetch();
    await route.abort();
  };
  await page.route("**/channels", loseFirst);
  await ana.button("Create project").click();
  await expect(page.getByRole("alert")).toContainText("can't be reached");
  await page.unroute("**/channels", loseFirst);
  await ana.button("Create project").click();
  await expect(prefix).toHaveAccessibleDescription(/This prefix can't be used/);
  await expect(name).toHaveValue("Shop");
  await expect(prefix).toHaveValue("APP");
  await expect(home.locator("option:checked")).toHaveText("# shop (private)");
  await prefix.fill("SHP");
  await page.route("**/projects", loseFirst);
  await ana.button("Create project").click();
  await expect(page.getByRole("alert")).toContainText("can't be reached");
  await page.unroute("**/projects", loseFirst);
  await ana.button("Create project").click();
  await expect(ana.heading("Shop")).toBeVisible();
  await expect(
    page.getByRole("navigation").getByRole("link", { name: /^# shop\b/ }),
  ).toHaveCount(1);
  await expect(
    sidebar(ana).getByRole("link", { name: "SHP Shop" }),
  ).toHaveCount(1);
});

test("a missed archive tells the writer who can restore the channel", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "All channels" }).click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("shop");
  await ana.button("Create channel").click();
  await expect(ana.heading("# shop")).toBeVisible();
  await listenIn(bo, (update) => update.kind !== "channels_changed");
  await createProject(bo, "Checkout", "PAY", "# shop");
  await expect(bo.heading("Checkout")).toBeVisible();
  await openSettings(bo);
  const name = bo.page.getByLabel("Name");
  await name.fill("New checkout");

  await ana.page.getByText("Channel settings").click();
  await ana.button("Archive channel").click();
  await ana.button("Archive channel").click();
  await expect(ana.button("Restore channel")).toBeVisible();
  await bo.button("Save changes").click();
  await expect(main(bo)).toContainText(
    "The project's home channel is archived. Anyone who can see it can restore it.",
  );
  await expect(name).toHaveValue("New checkout");

  await ana.button("Restore channel").click();
  await expect(ana.button("Restore channel")).toHaveCount(0);
  await bo.button("Save changes").click();
  await expect(bo.heading("New checkout")).toBeVisible();
});
