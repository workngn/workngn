import { expect } from "@playwright/test";
import { choose, text } from "./choosing";
import { startTeam, test } from "./journey";
import { leaveOut } from "./keys";
import { openAccount } from "./menu";
import type { Person } from "./person";
import { refuse } from "./refusal";

/** Drops or pastes files on the box to write in, as the browser would tell the page. */
const give = (
  { writeBox }: Person,
  how: "drop" | "paste",
  name: string,
  words = "",
) =>
  writeBox.evaluate(
    (box, { how, name, words }) => {
      const data = new DataTransfer();
      data.items.add(new File(["given"], name, { type: "text/plain" }));
      if (words) data.setData("text/plain", words);
      const options = { bubbles: true, cancelable: true };
      box.dispatchEvent(
        how === "drop"
          ? new DragEvent("drop", { ...options, dataTransfer: data })
          : new ClipboardEvent("paste", { ...options, clipboardData: data }),
      );
    },
    { how, name, words },
  );
const waiting = ({ page }: Person) =>
  page.getByRole("list", { name: "Files of this message" });

test("files by button, by dropping and by pasting reach the others", async ({
  open,
}) => {
  leaveOut("firefox", "a made-up paste has no file");
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: /^# general/ }).click();
  // A real picture, of the page itself.
  const buffer = await ana.page.screenshot();
  const picture = { name: "sketch.png", mimeType: "image/png", buffer };
  const pdf = text("plan.pdf", "%PDF-1.4 a plan");
  await choose(ana, [picture, text("notes.txt"), pdf]);
  await expect(waiting(ana).getByRole("listitem")).toHaveCount(3);
  await give(ana, "drop", "dropped.txt");
  await give(ana, "paste", "pasted.txt");
  await give(ana, "paste", "cells.txt", "cells as text"); // the text counts, not its picture
  await expect(waiting(ana).getByRole("listitem")).toHaveCount(5);
  await ana.button("Remove dropped.txt").click();
  await expect(
    waiting(ana).getByText("dropped.txt", { exact: true }),
  ).toBeHidden();

  // They wait for her while she looks elsewhere.
  await ana.page.getByRole("link", { name: "All channels" }).first().click();
  await ana.page
    .getByRole("link", { name: /^# general/ })
    .first()
    .click();
  await expect(
    waiting(ana).getByText("pasted.txt", { exact: true }),
  ).toBeVisible();
  await expect(waiting(ana).getByRole("progressbar")).toHaveCount(0);

  await ana.say("Here is the plan");
  await expect(waiting(ana)).toBeHidden();
  const { page } = bo;
  await page.getByRole("link", { name: /^# general/ }).click();
  const image = page.getByRole("img", { name: "sketch.png" });
  await expect(image).toBeVisible();
  // The picture has really loaded, with his own access.
  await expect
    .poll(() => image.evaluate((one: HTMLImageElement) => one.naturalWidth))
    .toBeGreaterThan(1);
  // A click shows it large over the page, and Escape leads back to it.
  await page.getByRole("link", { name: "sketch.png" }).click();
  const large = page.getByRole("dialog", { name: "sketch.png" });
  await expect(large.getByRole("img")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(large).toBeHidden();
  await expect(page.getByRole("link", { name: "sketch.png" })).toBeFocused();
  // A PDF gets a tab of its own, which knows nothing about this page.
  const opens = page.getByRole("link", { name: /plan\.pdf/ });
  await expect(opens).toHaveAttribute("target", "_blank");
  await expect(opens).toHaveAttribute("rel", /noreferrer/);

  const download = page.waitForEvent("download");
  await page.getByRole("link", { name: /notes\.txt/ }).click();
  expect((await download).suggestedFilename()).toBe("notes.txt");

  const search = page
    .getByRole("banner")
    .getByRole("searchbox", { name: "Search" });
  await search.fill("plan");
  await search.press("Enter");
  await expect(page.getByText(/sketch\.png, notes\.txt/)).toBeVisible();
});

test("a message of only files, in a thread, and its name in the inbox", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  await page.getByRole("link", { name: /^# general/ }).click();
  await bo.say("Who has the plan?");
  await page.getByRole("link", { name: /^Inbox/ }).click();
  await ana.page.getByRole("link", { name: /^# general/ }).click();
  const question = ana.message("Who has the plan?");
  await question.hover();
  await question.getByRole("link", { name: "Reply" }).click();
  const thread = ana.page.locator(".thread");
  const chooser = ana.page.waitForEvent("filechooser");
  await thread.getByRole("button", { name: "Add files" }).click();
  await (await chooser).setFiles([text("the_plan.txt")]);
  await expect(thread.getByRole("progressbar")).toHaveCount(0);
  await thread.getByRole("button", { name: "Send" }).click();
  await expect(thread.getByRole("link", { name: /the_plan/ })).toBeVisible();
  await expect(page.getByText("the_plan.txt")).toBeVisible();

  // Whoever remembers only what the file is called finds its message.
  await page.getByRole("searchbox", { name: "Search" }).fill("plan");
  await page.getByRole("searchbox", { name: "Search" }).press("Enter");
  const found = page.getByRole("list", { name: "Messages", exact: true });
  await expect(found.getByRole("listitem")).toHaveCount(2); // the question, and the file
  await expect(found).toContainText("the_plan.txt");

  await page.getByRole("link", { name: /^Inbox/ }).click();
  const preview = page.getByText("the_plan.txt");
  await expect(preview).toBeVisible();
  const reply = thread.locator(".message").filter({ hasText: "the_plan.txt" });
  await reply.hover();
  await reply.getByText("Delete", { exact: true }).click();
  await ana.button("Delete message").click();
  await expect(preview).toHaveCount(0);
  await expect(reply).toHaveCount(0);
});

test("what can't be sent says why, and the text stays", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page, writeBox } = ana;
  await page.getByRole("link", { name: /^# general/ }).click();
  const files = "**/api/v1/workspaces/*/files";
  await page.route(files, refuse);
  await writeBox.fill("Look at this");
  await choose(ana, [text("a.txt")]);
  await expect(page.getByText("Something went wrong here.")).toBeVisible();
  await writeBox.press("Enter");
  await expect(
    page.getByText('Nothing was sent. "a.txt" isn\'t uploaded.'),
  ).toBeVisible();
  await expect(writeBox).toHaveValue("Look at this");

  await page.unroute(files);
  await ana.button("Try again with a.txt").focus();
  await ana.button("Try again with a.txt").click();
  await expect(writeBox).toBeFocused();
  await expect(page.getByText("Something went wrong here.")).toBeHidden();
  // A screen reader says it too.
  const spoken = page.getByRole("status");
  await expect(spoken.getByText("a.txt is ready to send.")).toHaveCount(1);
  await choose(
    ana,
    Array.from({ length: 11 }, (_, n) => text(`more-${n}.txt`)),
  );
  await expect(page.getByText(/A message can have 10 files\./)).toBeVisible();
  await expect(waiting(ana).getByRole("listitem")).toHaveCount(10);
  await expect(spoken.getByText("10 files are ready to send.")).toHaveCount(1);
  await writeBox.press("Enter");
  await expect(writeBox).toHaveValue("");
  await expect(ana.message("Look at this")).toBeVisible();
  await expect(page.getByRole("link", { name: /a\.txt/ })).toBeVisible();
});

test("a picture stays large when its message is sent meanwhile", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const buffer = await page.screenshot();
  let answer = () => {};
  const held = new Promise<void>((go) => {
    answer = go;
  });
  await page.route(/\/messages$/, async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    const response = await route.fetch();
    await held;
    await route.fulfill({ response });
  });
  await choose(ana, [{ name: "sketch.png", mimeType: "image/png", buffer }]);
  await expect(waiting(ana).getByRole("progressbar")).toHaveCount(0);
  await ana.button("Send").click();
  const link = page.getByRole("link", { name: "sketch.png" });
  await link.click();
  const large = page.getByRole("dialog", { name: "sketch.png" });
  await expect(large).toBeVisible();
  // Says whether it was ever closed, also for a moment.
  await large.evaluate((view) => view.setAttribute("data-same", "yes"));
  answer();
  await expect(page.getByText("Sending…")).toHaveCount(0);
  await expect(large).toHaveAttribute("data-same", "yes");
  await page.keyboard.press("Escape");
  await expect(large).toBeHidden();
  await expect(link).toBeFocused();
});

test("the keyboard stays on a picture when its message is sent meanwhile", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  const buffer = await page.screenshot();
  let answer = () => {};
  const held = new Promise<void>((go) => {
    answer = go;
  });
  await page.route(/\/messages$/, async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    await held;
    await route.continue();
  });
  await choose(ana, [{ name: "sketch.png", mimeType: "image/png", buffer }]);
  await expect(waiting(ana).getByRole("progressbar")).toHaveCount(0);
  await ana.button("Send").click();
  const link = page
    .locator(".messages")
    .getByRole("link", { name: "sketch.png" });
  await link.focus();
  await expect(page.getByText("Sending…")).toBeVisible();
  answer();
  await expect(page.getByText("Sending…")).toHaveCount(0);
  await expect(link).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog", { name: "sketch.png" })).toBeVisible();
});

test("Send waits for an upload and keeps the text", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page, writeBox } = ana;
  await page.getByRole("link", { name: /^# general/ }).click();
  let release = () => {};
  const held = new Promise<void>((go) => {
    release = go;
  });
  await page.route("**/api/v1/workspaces/*/files", async (route) => {
    await held;
    await route.continue();
  });
  const posts: string[] = [];
  page.on("request", (request) => {
    if (request.method() === "POST" && request.url().endsWith("/messages"))
      posts.push(request.url());
  });
  await writeBox.fill("Look at this");
  await choose(ana, [text("plan.txt")]);
  const progress = waiting(ana).getByRole("progressbar");
  try {
    await expect(progress).toBeVisible();
    await ana.button("Send").click();
    await expect(
      page.getByText(/Your files are still uploading/),
    ).toBeVisible();
    await expect(writeBox).toHaveValue("Look at this");
    expect(posts).toHaveLength(0);
  } finally {
    release();
  }
  await expect(progress).toBeHidden();
  await expect(page.getByText(/Your files are still uploading/)).toBeHidden();
  expect(posts).toHaveLength(0);
  await expect(writeBox).toHaveValue("Look at this");
  await ana.button("Send").click();
  await expect.poll(() => posts.length).toBe(1);
});

test("the upload warning clears even when the last file fails", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page, writeBox } = ana;
  await page.getByRole("link", { name: /^# general/ }).click();
  let release = () => {};
  const held = new Promise<void>((go) => {
    release = go;
  });
  await page.route("**/api/v1/workspaces/*/files", async (route) => {
    await held;
    await refuse(route);
  });
  const warning = page.getByText(/Your files are still uploading/);
  try {
    await choose(ana, [text("plan.txt")]);
    await expect(waiting(ana).getByRole("progressbar")).toBeVisible();
    await writeBox.press("Enter");
    await expect(warning).toBeVisible();
  } finally {
    release();
  }
  await expect(page.getByText("Something went wrong here.")).toBeVisible();
  await expect(warning).toBeHidden();
});

test("signing out asks first when only a file waits", async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page, writeBox } = ana;
  await page.getByRole("link", { name: /^# general/ }).click();
  await choose(ana, [text("plan.txt")]);
  await expect(waiting(ana)).toContainText("plan.txt");
  await expect(waiting(ana).getByRole("progressbar")).toHaveCount(0);
  await expect(writeBox).toHaveValue("");
  await openAccount(page);
  await ana.button("Sign out").click();
  await expect(ana.button("Sign out anyway")).toBeVisible();
  await ana.button("Stay signed in").click();
  await expect(waiting(ana)).toContainText("plan.txt");
});

test("Escape closes a reply picture first and the thread second", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.getByRole("link", { name: /^# general/ }).click();
  await ana.say("Which sketch?");
  const question = ana.message("Which sketch?");
  await question.hover();
  await question.getByRole("link", { name: "Reply" }).click();
  const thread = page.getByRole("complementary", {
    name: "Thread in #general",
  });
  const name = "sketch.png";
  const buffer = await page.screenshot();
  const chooser = page.waitForEvent("filechooser");
  await thread.getByRole("button", { name: "Add files" }).click();
  await (await chooser).setFiles({ name, mimeType: "image/png", buffer });
  await expect(thread.getByRole("progressbar")).toHaveCount(0);
  await thread.getByRole("button", { name: "Send" }).click();
  const picture = thread.getByRole("link", { name });
  await picture.click();
  const dialog = page.getByRole("dialog", { name });
  await expect(dialog).toBeVisible();

  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(picture).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(thread).toBeHidden();
});

test("Back, Close and Escape each leave one Back from the thread to the channel", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.getByRole("link", { name: /^# general/ }).click();
  await ana.say("Which drawing?");
  const question = ana.message("Which drawing?");
  const thread = page.getByRole("complementary", {
    name: "Thread in #general",
  });
  const first = thread.getByRole("link", { name: "first.png" });
  const dialog = page.getByRole("dialog");
  for (const how of ["Back", "Close", "Escape"]) {
    await question.hover();
    await question.getByRole("link", { name: "Reply", exact: true }).click();
    if (how === "Back") {
      const buffer = await page.screenshot();
      const chooser = page.waitForEvent("filechooser");
      await thread.getByRole("button", { name: "Add files" }).click();
      await (await chooser).setFiles(
        ["first.png", "second.png"].map((name) => ({
          name,
          mimeType: "image/png",
          buffer,
        })),
      );
      await expect(thread.getByRole("progressbar")).toHaveCount(0);
      await thread.getByRole("button", { name: "Send" }).click();
    }
    await first.click();
    await expect(dialog).toHaveAccessibleName("first.png");
    await page.keyboard.press("ArrowRight");
    await expect(dialog).toHaveAccessibleName("second.png");
    if (how === "Back") await page.goBack();
    else if (how === "Close")
      await dialog.getByRole("button", { name: "Close" }).click();
    else await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    await expect(first).toBeFocused();
    await page.goBack();
    await expect(thread).toBeHidden();
    await expect(question).toBeVisible();
  }
});

test("a picture loads again with Enter and on reconnect", async ({ open }) => {
  const { ana, bo } = await startTeam(open, { cable: true });
  const { page } = bo;
  const name = "map.png";
  await page.route("**/files/*", (route) => route.abort(), { times: 2 });
  const buffer = await ana.page.screenshot();
  await choose(ana, [{ name, mimeType: "image/png", buffer }]);
  await expect(waiting(ana).getByRole("progressbar")).toHaveCount(0);
  await ana.say("Here is the map");

  const retry = page.getByRole("button", { name: /Try again with map\.png/ });
  await expect(retry).toContainText("This picture couldn't load.");
  const place = await retry.boundingBox();
  await retry.press("Enter");
  await expect(retry).toBeFocused(); // it failed once more
  await retry.press("Enter");
  const image = page.getByRole("img", { name });
  await expect
    .poll(() => image.evaluate((one: HTMLImageElement) => one.naturalWidth))
    .toBeGreaterThan(0);
  const link = page.getByRole("link", { name });
  await expect(link).toBeFocused();
  expect(await link.boundingBox()).toEqual(place);

  // The large view can reuse the loaded picture without a request.
  await link.click();
  const large = page.getByRole("dialog", { name }).getByRole("img");
  await bo.loseConnection("now", true);
  await large.dispatchEvent("error");
  await expect(retry).toBeVisible();
  await expect(bo.button("Close")).toBeFocused();
  await bo.getConnectionBack();
  await expect
    .poll(() => large.evaluate((one: HTMLImageElement) => one.naturalWidth))
    .toBeGreaterThan(0);
});

test("long names wrap in messages and the large picture view", async ({
  open,
}) => {
  const { ana } = await startTeam(open);
  const { page } = ana;
  await page.getByRole("link", { name: /^# general/ }).click();
  const offer =
    "Offer for the new office in the harbour, second floor, with furniture - ";
  const long = "w".repeat(251);
  const picture = `${long}.png`;
  await choose(ana, [
    text(`${offer}draft.pdf`, "%PDF-1.4 draft"),
    text(`${offer}final.pdf`, "%PDF-1.4 final"),
    text(`${long}.txt`),
    { name: picture, mimeType: "image/png", buffer: await page.screenshot() },
  ]);
  await expect(waiting(ana).getByRole("progressbar")).toHaveCount(0);
  await ana.say("Compare the files");
  const files = page.locator(".messages .w-files");
  const dialog = page.getByRole("dialog", { name: picture });
  async function checkFrame(frame: typeof files) {
    const items = frame.locator(".w-file-name, .w-file-does, .w-button");
    const clipped = await items.evaluateAll((items) =>
      items
        .filter((item) => {
          const box = item.getBoundingClientRect();
          const bounds = item
            .closest(".w-file-row, figure, dialog")
            ?.getBoundingClientRect();
          return (
            !bounds ||
            box.left < Math.max(0, bounds.left) ||
            box.right > Math.min(innerWidth, bounds.right) ||
            item.scrollWidth > item.clientWidth ||
            item.scrollHeight > item.clientHeight
          );
        })
        .map((item) => item.textContent),
    );
    expect(clipped).toEqual([]);
  }
  await expect(files.locator(".w-file-name")).toHaveText([
    picture,
    `${offer}draft.pdf`,
    `${offer}final.pdf`,
    `${long}.txt`,
  ]);
  for (const width of [1280, 320]) {
    await page.setViewportSize({ width, height: 800 });
    await checkFrame(files);
    await files.getByRole("link", { name: picture }).press("Enter");
    await expect(dialog.getByText(picture, { exact: true })).toBeVisible();
    await checkFrame(dialog);
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  }
});

test("an upload stays with its channel through a rename, privacy change and archive", async ({
  open,
}) => {
  const { ana, bo } = await startTeam(open);
  await ana.page.getByRole("link", { name: "All channels" }).click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("app");
  await ana.button("Create channel").click();
  await expect(ana.heading("# app")).toBeVisible();
  await bo.page.goto(ana.page.url());
  await bo.button("Join channel").click();
  let release = () => {};
  const held = new Promise<void>((go) => {
    release = go;
  });
  await bo.page.route("**/api/v1/workspaces/*/files", async (route) => {
    await held;
    await route.continue();
  });
  const draft = bo.page.getByRole("textbox", { name: /^Message #/ });
  const progress = waiting(bo).getByRole("progressbar");
  try {
    await draft.fill("The plan");
    await choose(bo, [text("plan.txt")]);
    await expect(progress).toBeVisible();
    await ana.page.getByText("Channel settings").click();
    await ana.page.locator(".name-form").getByRole("textbox").fill("plans");
    await ana.button("Rename").click();
    await expect(bo.heading("# plans")).toBeVisible();
    await expect(draft).toHaveValue("The plan");
    await ana.page.getByRole("link", { name: "Show people" }).click();
    await ana.button("Make channel private").click();
    await ana.button("Make channel private").click();
    await expect(bo.heading("# plans Private")).toBeVisible();
    await expect(progress).toBeVisible();
    await bo.page.getByText("Channel settings").click();
    await bo.button("Archive channel").click();
    await bo.button("Archive channel").click();
    await expect(bo.page.getByLabel("Your unfinished message")).toHaveValue(
      "The plan",
    );
    await expect(bo.button("Send")).toHaveCount(0);
  } finally {
    release();
  }
  await bo.button("Restore channel").click();
  await expect(draft).toHaveValue("The plan");
  await expect(waiting(bo)).toContainText("plan.txt");
  await expect(progress).toBeHidden();
  await bo.button("Send").click();
  await ana.sees("The plan");
  await expect(ana.message("The plan")).toContainText("plan.txt");
});

test("ten files survive a channel change and reload, then leave the other screen together", {
  tag: "@webkit",
}, async ({ open }) => {
  const { ana, bo } = await startTeam(open);
  const { page } = bo;
  const limit = 25 * 1024 * 1024;
  const photo = "صورة 📷.jpg";
  const long = "a".repeat(200);
  const [jpeg, wide] = await ana.page.evaluate(() => {
    const canvas = document.createElement("canvas");
    canvas.width = 640;
    canvas.height = 480;
    const jpeg = atob(canvas.toDataURL("image/jpeg").split(",")[1] ?? "");
    // The phone stored the photo sideways. Exif orientation 6 turns it upright.
    const turn = atob("/+EAIkV4aWYAAE1NACoAAAAIAAEBEgADAAAAAQAGAAAAAAAA");
    canvas.width = 8000;
    canvas.height = 200;
    return [
      btoa(jpeg.slice(0, 2) + turn + jpeg.slice(2)),
      canvas.toDataURL().split(",")[1] ?? "",
    ] as const;
  });
  // Two frames, black then white.
  const gif = Buffer.from(
    "R0lGODlhAQABAIAAAAAAAP///yH5BAAKAAAALAAAAAABAAEAAAICRAEAIfkEAAoAAAAsAAAAAAEAAQAAAgJMAQA7",
    "base64",
  );
  const large = text("large", "x".repeat(limit));
  await choose(ana, [text("over", "x".repeat(limit + 1))]);
  await expect(ana.page.getByText(/"over" is larger than 25 MB/)).toBeVisible();
  await expect(waiting(ana)).toBeHidden();
  await choose(ana, [
    {
      name: photo,
      mimeType: "image/jpeg",
      buffer: Buffer.from(jpeg, "base64"),
    },
    {
      name: "wide.png",
      mimeType: "image/png",
      buffer: Buffer.from(wide, "base64"),
    },
    { name: "moving.gif", mimeType: "image/gif", buffer: gif },
    text("empty", ""),
    large,
    text(long),
    text("تقرير"),
    text("📦.txt"),
    text("nine"),
    text("ten", "x".repeat(1000)),
  ]);
  const ready = ana.page.getByText("10 files are ready to send.");
  await expect(ready).toBeAttached();
  await expect(waiting(ana)).toContainText("0 bytes");
  await expect(waiting(ana)).toContainText("1 kB");
  await expect(waiting(ana)).toContainText("26.2 MB");
  await ana.page.getByRole("link", { name: "All channels" }).click();
  await ana.button("Create channel").click();
  await ana.page.getByLabel("Name").fill("other");
  await ana.button("Create channel").click();
  await expect(ana.heading("# other")).toBeVisible();
  await expect(waiting(ana)).toBeHidden();
  await ana.page.getByRole("link", { name: /^# general/ }).click();
  await expect(ready).toBeAttached();
  ana.page.on("dialog", (dialog) => dialog.accept());
  await ana.page.reload();
  await expect(ready).toBeAttached();
  await expect(waiting(ana).getByRole("listitem")).toHaveCount(10);
  let release = () => {};
  const held = new Promise<void>((go) => {
    release = go;
  });
  await page.route("**/files/*", async (route) => {
    await held;
    await route.continue();
  });
  const message = bo.message("Ten attachments");
  const image = message.getByRole("img", { name: photo });
  const height = () =>
    message.locator(".w-files").evaluate((box) => box.clientHeight);
  let reserved: number;
  try {
    await ana.say("Ten attachments");
    await expect(image).toHaveAttribute("width", "480");
    await expect(image).toHaveAttribute("height", "640");
    await expect(message).toContainText("1 kB");
    await image.scrollIntoViewIfNeeded();
    reserved = await height();
  } finally {
    release();
  }
  await expect
    .poll(() => image.evaluate((img: HTMLImageElement) => img.naturalWidth))
    .toBe(480);
  expect(await height()).toBe(reserved);
  await page.unroute("**/files/*");
  const download = async (link: typeof image, name: string) => {
    const started = page.waitForEvent("download");
    await link.click();
    const file = await started;
    expect(file.suggestedFilename()).toBe(name);
    expect(await file.failure()).toBeNull();
  };
  for (const name of [
    "empty",
    "large",
    long,
    "تقرير",
    "📦.txt",
    "nine",
    "ten",
  ]) {
    await download(message.getByRole("link").filter({ hasText: name }), name);
  }
  await image.click();
  const dialog = page.getByRole("dialog");
  await download(
    dialog.getByRole("link", { name: `Download ${photo}` }),
    photo,
  );
  for (const name of ["wide.png", "moving.gif"]) {
    await page.keyboard.press("ArrowRight");
    await expect(dialog).toHaveAccessibleName(name);
    await expect
      .poll(() =>
        dialog
          .getByRole("img")
          .evaluate((img: HTMLImageElement) => img.naturalWidth),
      )
      .toBe(name === "wide.png" ? 8000 : 1);
  }
  const sent = ana.message("Ten attachments");
  await sent.hover();
  await sent.getByText("Delete", { exact: true }).click();
  await ana.button("Delete message").click();
  await expect(dialog).toHaveCount(0);
  await expect(message).toHaveCount(0);
  await expect(page.locator(".w-files")).toHaveCount(0);
});
