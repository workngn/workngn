import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { expect, test, vi } from "vitest";
import { DirectList } from "./BrowseDirect";
import { createDirect } from "./direct";
import { createOutbox } from "./outbox";
import { remembered } from "./remembered";

test("New keeps a read conversation and marks a thread, an unsent reply and a closed group", async () => {
  const bo = { id: "b", name: "Bo" };
  const cy = { id: "c", name: "Cy" };
  const outbox = createOutbox(
    async () => ({ ok: false, message: "No." }),
    () => true,
  );
  outbox.add({ channelId: "group", threadId: "t" }, "Lunch?");
  const saved = vi.spyOn(remembered, "page").mockReturnValue({
    row: "person-b",
    directChoice: "new",
    directSearch: "bo",
    keptNew: ["pair", "gone"],
  });
  const draw = () =>
    renderToStaticMarkup(
      createElement(
        MemoryRouter,
        {
          initialEntries: [
            { pathname: "/w/1/direct", state: { listPlace: "here" } },
          ],
        },
        createElement(DirectList, {
          accountId: "a",
          workspaceId: "1",
          base: "/w/1",
          owner: true,
          ready: true,
          api: createDirect("https://example.com", "1", "a", () => {}),
          outbox,
          writeToPerson: () => {},
          conversations: [
            { id: "pair", people: [bo], closed: false },
            {
              id: "group",
              people: [bo, cy],
              closed: true,
              lastAt: "2026-12-24T10:00:00Z",
            },
          ],
          members: [bo, cy],
          places: [
            {
              channelId: "group",
              threadId: "t",
              first: 1,
              newest: 2,
              readTo: 0,
            },
            { channelId: "outside", first: 1, newest: 2, readTo: 0 },
          ],
        }),
      ),
    );
  try {
    await vi.waitFor(() => expect(draw()).toContain("Not sent"));
    const html = draw();
    expect(html).toContain("New (1)");
    expect(html).toContain("Groups (1)");
    expect(html).toContain('href="/w/1/c/pair"');
    expect(html).toMatch(
      /<strong>Bo, Cy New<\/strong>.*Not sent.*Closed.*<time.*title=/,
    );
    expect(html).not.toMatch(/outside|gone|Lunch\?/);
  } finally {
    saved.mockRestore();
  }
});
