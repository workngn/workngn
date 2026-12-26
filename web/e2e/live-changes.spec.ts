import { expect, type WebSocketRoute } from "@playwright/test";
import type { components } from "../src/api/schema.gen";
import { startTeam, test } from "./journey";

type Update = components["schemas"]["LiveUpdate"];
// Messages carry their contents. The other changes tell the page what to read.
type Change = Exclude<
  Update["kind"],
  "alive" | "message_sent" | "message_changed" | "message_deleted"
>;

test("each kind of live update reaches the open pages that show it", async ({
  open,
}) => {
  test.setTimeout(30_000);
  const { ana, bo } = await startTeam(open);
  const { page } = ana;
  const [base, channelId] = new URL(page.url()).pathname.split("/c/");
  if (!base || !channelId) throw new Error("Expected an open channel");
  const workspace = base.replace("/w/", "/workspaces/");
  const project = crypto.randomUUID();
  await ana.ask("POST", `${workspace}/projects`, {
    id: project,
    name: "Shop",
    prefix: "SHOP",
    homeChannelId: channelId,
  });
  const { id: ticket } = await ana.ask(
    "POST",
    `${workspace}/projects/${project}/tickets`,
    { id: crypto.randomUUID(), title: "Check the order" },
  );

  let socket: WebSocketRoute | undefined;
  let number = 0;
  function send(kind: Update["kind"], data: Partial<Update> = {}) {
    if (!socket) throw new Error("No live connection");
    socket.send(JSON.stringify({ number: ++number, kind, channelId, ...data }));
  }
  await page.routeWebSocket(/\/live/, (connection) => {
    socket = connection;
    send("ready");
  });

  // Wait for a new request, so an earlier answer can't pass the check.
  async function reads(paths: string[]) {
    await Promise.all(
      paths.map(async (path) => {
        const target =
          path === "workspaces" ? "/workspaces" : `${workspace}/${path}`;
        const request = await page.waitForRequest(
          (request) =>
            request.method() === "GET" &&
            new URL(request.url()).pathname === `/api/v1${target}`,
        );
        const response = await request.response();
        expect(response?.ok(), path).toBe(true);
        await response?.finished();
      }),
    );
  }

  async function visit(route: string, paths: string[]) {
    socket = undefined;
    await Promise.all([reads(paths), page.goto(`${base}/${route}`)]);
    await expect.poll(() => !!socket).toBe(true);
  }

  await visit(`c/${channelId}`, [`channels/${channelId}/messages`]);
  await expect(ana.writeBox).toBeVisible();
  const messages = `${workspace}/channels/${channelId}/messages`;
  const id = crypto.randomUUID();
  const message = await bo.ask("POST", messages, { id, text: "First draft" });
  send("message_sent", { message, messageId: id });
  await expect(ana.message("First draft")).toBeVisible();
  const edited = await bo.ask("PATCH", `${messages}/${id}`, {
    text: "Second draft",
  });
  send("message_changed", { message: edited, messageId: id });
  await expect(ana.message("Second draft")).toBeVisible();
  await bo.ask("DELETE", `${messages}/${id}`);
  send("message_deleted", { messageId: id });
  await expect(ana.message("Second draft")).toHaveCount(0);

  const mine = ["my-tickets", "my-runs"];
  const board = `p/${project}`;
  const tickets = `projects/${project}/tickets`;
  const labels = `projects/${project}/labels`;
  const detail = `${board}/t/${ticket}`;
  const item = `tickets/${ticket}`;
  const suggestions = `${item}/suggestions`;
  const runs = `${item}/runs`;
  const related = [item, suggestions, runs, `${item}/links`];
  // A new kind in the API needs a page here or a direct check above.
  const checks: Record<Change, Record<string, string[]>> = {
    ready: { members: ["workspaces", "channels", "projects", "members"] },
    workspace_changed: { members: ["workspaces"] },
    members_changed: {
      members: ["members", "invitations", "direct-messages", "workspaces"],
      agents: ["agents"],
      computers: ["computers"],
      inbox: ["inbox"],
      "my-work": mine,
      [board]: [tickets],
      [detail]: [item, suggestions, "agents"],
    },
    channels_changed: {
      [board]: ["channels", "projects", labels, tickets],
      [detail]: related,
      inbox: ["inbox"],
      "my-work": mine,
    },
    projects_changed: {
      [board]: ["projects", labels],
      "my-work": mine,
    },
    tickets_changed: {
      [board]: [tickets],
      [detail]: related,
      inbox: ["inbox"],
      "my-work": mine,
      ai: ["agent-use"],
    },
    agents_changed: {
      agents: ["agents"],
      [detail]: ["agents"],
      inbox: ["inbox"],
      "my-work": mine,
    },
    computers_changed: {
      computers: ["computers"],
      agents: ["agents", "computers"],
      [detail]: ["agents", "computers", runs],
    },
    skills_changed: { skills: ["skills"] },
    connected_tools_changed: { tools: ["connected-tools"] },
    ai_changed: {
      ai: ["ai/services", "ai/use", "ai/summaries", "ai/drafts"],
    },
    own_state: { inbox: ["inbox"] },
  };

  // Visit each page once. Finish its initial reads before sending any news.
  const kinds = Object.keys(checks) as Change[];
  const routes = new Set(kinds.flatMap((kind) => Object.keys(checks[kind])));
  for (const route of routes) {
    const paths = kinds.flatMap((kind) => checks[kind][route] ?? []);
    await visit(route, [...new Set(paths)]);
    for (const kind of kinds) {
      const expected = checks[kind][route];
      if (!expected) continue;
      await test.step(`${route} after ${kind}`, async () => {
        const refreshed = reads(expected);
        if (kind === "own_state") {
          send(kind, { state: { inbox: { open: 2, mark: "new" } } });
          const inbox = page.getByRole("link", { name: /^Inbox/ });
          await expect(inbox).toHaveAccessibleName("Inbox 2 waiting for you");
        } else {
          send(kind, kind === "ready" ? { reload: true } : {});
        }
        await refreshed;
      });
    }
  }
});
