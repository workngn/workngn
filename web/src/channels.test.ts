import { expect, test, vi } from "vitest";
import { type Channel, createChannels, putChannel } from "./channels";

const url = "http://test.local";
const app: Channel = {
  id: "7",
  name: "app",
  joined: true,
  notify: "mentions",
  archived: false,
  general: false,
  private: false,
};
const unreachable = "The server can't be reached. Try again in a moment.";

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createChannels(
    url,
    "1",
    "ana-1",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    expect(request.headers.get("Workbench-Account")).toBe("ana-1");
    const path = request.url.replace(`${url}/api/v1/workspaces/1/channels`, "");
    return `${request.method} ${path} ${await request.text()}`.trim();
  };
  return { api, sent, onSignedOut };
}

test("the list", async () => {
  const { api, sent } = setup(200, { channels: [app] });
  expect(await api.list()).toEqual({ ok: true, channels: [app] });
  expect(await sent()).toBe("GET");
});

test.each<
  [string, (api: ReturnType<typeof createChannels>) => Promise<unknown>]
>([
  ['POST  {"name":"app","requestId":"r"}', (api) => api.create("app", "r")],
  ['PATCH /7 {"name":"app"}', (api) => api.rename("7", "app")],
  ["PUT /7/membership", (api) => api.join("7")],
  ["DELETE /7/membership", (api) => api.leave("7")],
  ['PUT /7/notify {"notify":"all"}', (api) => api.notify("7", "all")],
  ["PUT /7/archive", (api) => api.archive("7")],
  ["DELETE /7/archive", (api) => api.restore("7")],
])("%s", async (request, call) => {
  const works = setup(200, app);
  expect(await call(works.api)).toEqual({ ok: true, channel: app });
  expect(await works.sent()).toBe(request);

  const refused = setup(409, { code: "name_taken", message: "Taken." });
  expect(await call(refused.api)).toEqual({ ok: false, message: "Taken." });

  const wrong = setup(200, { id: "7" });
  expect(await call(wrong.api)).toEqual({ ok: false, message: unreachable });

  const signedOut = setup(401, { code: "not_signed_in", message: "No." });
  await call(signedOut.api);
  expect(signedOut.onSignedOut).toHaveBeenCalledOnce();
});

test("a broken list is not an empty one", async () => {
  const failed = { ok: false, message: unreachable };
  expect(await setup(200, {}).api.list()).toEqual(failed);
  expect(await setup(200, { channels: [{}] }).api.list()).toEqual(failed);
});

test("a changed channel takes its place in the list, sorted by name", () => {
  const web = { ...app, id: "8", name: "web" };
  expect(putChannel([web], app)).toEqual([app, web]);
  const renamed = { ...app, name: "zoo" };
  expect(putChannel([app, web], renamed)).toEqual([web, renamed]);
});

test("a private channel leaves the list with the person, but a public one stays", () => {
  const left = { ...app, joined: false };
  expect(putChannel([app], left)).toEqual([left]);
  expect(putChannel([app], { ...left, private: true })).toEqual([]);
});
