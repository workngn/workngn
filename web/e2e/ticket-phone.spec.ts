import { expect, type Locator } from "@playwright/test";
import { connectComputer, createAgent } from "./agentPages";
import { startTeam, test } from "./journey";
import { openMenu } from "./menu";
import {
  description,
  main,
  openProject,
  startProject,
  title,
  ways,
} from "./ticketing";

const phone = { width: 360, height: 640 };

test(
  "from an inbox question to a labelled ticket in My work on a phone",
  {
    tag: "@webkit",
  },
  async ({ open, newRunner }, info) => {
    const { ana } = await startTeam((name) =>
      open(name, { phone: name === "Ana" }),
    );
    const { page, button } = ana;
    const body = main(ana);
    const laptop = newRunner();
    await page.setViewportSize({ width: 1280, height: 900 });
    await laptop.connectClaude();
    await connectComputer(ana, laptop);
    await createAgent(ana, "Claude");
    await startProject(ana);
    await laptop.command("allow", "PAY", laptop.newProject("checkout"));
    await laptop.showChanges("PAY");

    // Keep a ticket of Ana's own for the list while Claude works on the other.
    const long = "ReturnsAndExchanges".repeat(7);
    await title(ana).fill(long);
    await button("Create ticket").click();
    await expect(ana.heading(long)).toBeVisible();
    await page.getByLabel("Assignee").selectOption("Ana");
    await button("New label").click();
    await page.getByLabel("Name of the new label").fill("Bug");
    await button("Add label").click();
    await expect(button("Remove the label Bug")).toBeVisible();
    await openProject(ana);
    await title(ana).fill("Paying fails");
    await description(ana).fill(
      ["Check the account.", "```", "account".repeat(40), "```"].join("\n"),
    );
    await button("Create ticket").click();
    await expect(ana.heading("Paying fails")).toBeVisible();
    laptop.letAgentAsk();
    await page.getByLabel("Assignee").selectOption("Claude");
    await button("Start Claude").click();
    await expect(body).toContainText("Needs you", { timeout: 30_000 });

    const report = ["360 × 640 | px from page top | px from screen top"];
    async function measure(step: string, target: Locator) {
      await expect(target).toBeVisible();
      const [y, top] = await target.evaluate((node) => {
        const { top } = node.getBoundingClientRect();
        return [Math.round(scrollY + top), Math.round(top)];
      });
      report.push([step, y, top].join(" | "));
      // The page may still scroll to its place or close the menu.
      await expect
        .poll(
          () =>
            target.evaluate((node) => {
              node.scrollIntoView({ block: "center", inline: "nearest" });
              const box = node.getBoundingClientRect();
              const hit = document.elementFromPoint(
                box.left + box.width / 2,
                box.top + box.height / 2,
              );
              return node.contains(hit);
            }),
          { message: `${step}: nothing covers it` },
        )
        .toBe(true);
      const { overflow, width } = await page.evaluate(() => ({
        width: document.documentElement.scrollWidth,
        overflow: [...document.querySelectorAll("main *")]
          .filter((el) => {
            if (
              el.closest(".code *, .changes-scroll *, .w-hidden-text") ||
              !el.clientWidth
            )
              return false;
            const rect = el.getBoundingClientRect();
            return (
              rect.left < -0.5 ||
              rect.right > innerWidth + 0.5 ||
              (!el.matches(".code, .changes-scroll") &&
                el.scrollWidth > el.clientWidth &&
                ["auto", "scroll"].includes(getComputedStyle(el).overflowX))
            );
          })
          .map((el) => el.className || el.tagName),
      }));
      expect.soft(width, step).toBe(phone.width);
      expect.soft(overflow, step).toEqual([]);
      return target;
    }
    async function tap(step: string, target: Locator) {
      await (await measure(step, target)).tap();
    }

    await page.setViewportSize(phone);
    try {
      const menu = page.getByRole("button", { name: /^Menu/ });
      await measure("Open menu for Inbox", menu);
      await openMenu(page);
      await tap("Inbox", page.getByRole("link", { name: /^Inbox/ }));
      await tap(
        "Open ticket",
        body.getByRole("link", { name: "Open question" }),
      );
      const text = body.locator(".ticket-text");
      await measure("Read description", text);
      await expect(text).toContainText("Check the account.");
      expect(
        await text
          .locator(".code")
          .evaluate((el) => el.scrollWidth > el.clientWidth),
      ).toBe(true);
      const runs = body.locator(".ticket-runs");
      await tap(
        "Choose answer",
        runs.getByText("The older one", { exact: true }),
      );
      await tap("Answer", button("Answer Claude"));
      await expect(body).toContainText("It works on this ticket now.");
      laptop.letAgentFinish();
      const read = runs.getByRole("link", { name: "Read the changes" });
      await expect(read).toBeVisible();
      const log = runs.getByText("Log", { exact: true });
      await expect(log).toBeVisible();
      expect(
        await read.evaluate((el) => el.getBoundingClientRect().top),
      ).toBeLessThan(
        await log.evaluate((el) => el.getBoundingClientRect().top),
      );
      await tap("Review result", read);
      await measure("File name", body.locator(".changes-name"));
      const lines = body.getByRole("table", { name: "retry.txt" });
      await measure("Read changed lines", lines);
      await expect(lines).toContainText("Try again");
      await expect(body.locator(".changes-name")).toHaveCSS(
        "position",
        "static",
      );
      const comment = await measure(
        "Write feedback",
        page.getByLabel("Comment on the whole result"),
      );
      await comment.fill("Please limit the retries.");
      await tap("Add comment", button("Add comment"));
      await tap("Send back to Claude", button("Send back to Claude"));
      await tap("Confirm", button("Send back"));
      await expect(body).toContainText("Ana sent this back to Claude.");
      await tap(
        "Return to ticket",
        body.getByRole("link", { name: "PAY-2 Paying fails" }),
      );
      await tap(
        "Open project",
        body.getByRole("link", { name: "Checkout", exact: true }),
      );

      const filters = body.getByRole("region", { name: "Filters" });
      await tap("Open filters", filters.getByText("Filters", { exact: true }));
      await (
        await measure("Filter for Ana", filters.getByLabel("Assignee"))
      ).selectOption("Ana");
      await expect(filters).toContainText("1 of 2 tickets");
      await tap("Edit row", button("Change PAY-1"));
      const status = body.locator(".ticket-row-fields").getByLabel("Status");
      await (await measure("Change status", status)).selectOption(
        "In progress",
      );
      const own = body.getByRole("link", { name: /PAY-1/ });
      await expect(own).toContainText("In progress");
      await tap("Close row", button("Change PAY-1"));
      const view = ways(ana, "View");
      await tap("Open board", view.getByRole("link", { name: "Board" }));
      await tap("Move card", button("Move PAY-1"));
      await tap("Choose Todo", button("Todo"));
      await expect(body.locator(".board-said")).toContainText(
        "PAY-1 is now in Todo",
      );
      await tap("Return to list", view.getByRole("link", { name: "List" }));
      await tap("New ticket", button("Create ticket"));
      const draft = await measure("Write title", title(ana));
      await draft.fill("Check retries");
      const details = await measure("Write description", description(ana));
      await details.fill("Keep the first attempt.");
      // Turn the phone and reduce the available height as a keyboard would.
      for (const size of [
        { width: 640, height: 360 },
        { width: 360, height: 320 },
        phone,
      ]) {
        await page.setViewportSize(size);
        await expect(draft).toHaveValue("Check retries");
        await expect(description(ana)).toHaveValue("Keep the first attempt.");
      }
      await tap("Visit another ticket", own);
      await expect(ana.heading(long)).toBeVisible();
      await page.goBack();
      await expect(draft).toHaveValue("Check retries");
      await expect(description(ana)).toHaveValue("Keep the first attempt.");
      const more = body.locator(".ticket-more");
      await tap("More", more.getByText("More", { exact: true }));
      await (
        await measure("Assign to Ana", more.getByLabel("Assignee"))
      ).selectOption("Ana");
      await tap("Labels", more.getByText("Labels", { exact: true }));
      await expect(more.locator(".w-tag-list")).toHaveCSS("position", "static");
      await tap("Choose Bug", more.getByRole("checkbox", { name: "Bug" }));
      await tap("Close labels", more.locator(".w-tag-menu summary"));
      await tap("Create ticket", button("Create ticket"));
      await expect(ana.heading("Check retries")).toBeVisible();
      await expect(button("Remove the label Bug")).toBeVisible();
      await measure("Open menu for My work", menu);
      await openMenu(page);
      await tap("My work", page.getByRole("link", { name: "My work" }));
      await tap(
        "Find ticket",
        body.getByRole("link", { name: /PAY-3 Check retries/ }),
      );
      await expect(ana.heading("Check retries")).toBeVisible();
      await measure("Check label", button("Remove the label Bug"));
    } finally {
      await info.attach("Phone ticket journey", {
        body: report.join("\n"),
        contentType: "text/plain",
      });
    }
  },
);
