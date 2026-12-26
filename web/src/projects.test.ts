import { expect, test, vi } from "vitest";
import { createProjects, type Project, putProject } from "./projects";

const url = "http://test.local";
const web: Project = {
  id: "7",
  name: "Web app",
  prefix: "APP",
  homeChannelId: "c",
};
const unreachable = "The server can't be reached. Try again in a moment.";

/** Pretends to be the server: always gives the same reply, and remembers the request. */
function setup(status: number, body: unknown) {
  const fetchFn = vi.fn(async (_request: Request) =>
    Response.json(body, { status }),
  );
  const onSignedOut = vi.fn();
  const api = createProjects(
    url,
    "1",
    "a",
    onSignedOut,
    fetchFn as typeof fetch,
  );
  const sent = async () => {
    const request = fetchFn.mock.calls[0]?.[0] as Request;
    const path = request.url.replace(`${url}/api/v1/workspaces/1/projects`, "");
    return `${request.method} ${path} ${await request.text()}`.trim();
  };
  return { api, sent, onSignedOut };
}

test("the list, sorted by name whatever the capitals", async () => {
  const names = ["web", "App", "api"];
  const projects = names.map((name) => ({ ...web, id: name, name }));
  const { api, sent } = setup(200, { projects });
  const result = await api.list();
  expect(result.ok && result.projects.map((one) => one.name)).toEqual([
    "api",
    "App",
    "web",
  ]);
  expect(await sent()).toBe("GET");
});

test.each<
  [string, (api: ReturnType<typeof createProjects>) => Promise<unknown>]
>([
  [
    'POST  {"id":"7","name":"Web app","prefix":"APP","homeChannelId":"c"}',
    (api) =>
      api.create({
        id: "7",
        name: "Web app",
        prefix: "APP",
        homeChannelId: "c",
      }),
  ],
  ['PATCH /7 {"name":"Web"}', (api) => api.change("7", { name: "Web" })],
  ['PATCH /7 {"prefix":"WEB"}', (api) => api.change("7", { prefix: "WEB" })],
])("%s", async (request, call) => {
  const works = setup(200, web);
  expect(await call(works.api)).toEqual({ ok: true, project: web });
  expect(await works.sent()).toBe(request);

  const refused = setup(409, { code: "prefix_taken", message: "Taken." });
  expect(await call(refused.api)).toEqual({ ok: false, message: "Taken." });

  const wrong = setup(200, { id: "7" });
  expect(await call(wrong.api)).toEqual({ ok: false, message: unreachable });

  const signedOut = setup(401, { code: "not_signed_in", message: "No." });
  await call(signedOut.api);
  expect(signedOut.onSignedOut).toHaveBeenCalledOnce();
});

/** A server whose first answer gets lost. */
function lostAnswer(...answers: Project[]) {
  const fetchFn = vi.fn(async (_request: Request) => {
    const next = answers.shift();
    if (!next) throw new Error("Unexpected request");
    if (fetchFn.mock.calls.length === 1) throw new TypeError("Lost");
    return Response.json(next);
  });
  const api = createProjects(url, "1", "a", vi.fn(), fetchFn as typeof fetch);
  return { api, request: (n: number) => fetchFn.mock.calls[n]?.[0] };
}

test("a project that was already created gets what the person wants now", async () => {
  // The first answer got lost, and then they changed the name.
  const now = { ...web, name: "Website" };
  const { api, request } = lostAnswer(web, web, now);
  expect(await api.create(web)).toMatchObject({ ok: false });
  const wanted = { ...now, name: " Website ", prefix: "app" };
  expect(await api.create(wanted)).toEqual({ ok: true, project: now });
  const second = request(2) as Request;
  expect(second.method).toBe("PATCH");
  expect(second.url).toMatch(/\/projects\/7$/);
  expect(await second.json()).toEqual({
    name: " Website ",
    prefix: "app",
    nameFrom: "Web app",
    prefixFrom: "APP",
  });
});

test("a repeat doesn't undo what someone else changed since the first try", async () => {
  const theirs = { ...web, name: "Shop" };
  const { api } = lostAnswer(web, theirs);
  await api.create(web);
  // No third request: it would throw.
  expect(await api.create(web)).toEqual({ ok: true, project: theirs });
});

test("a broken list is not an empty one", async () => {
  const failed = { ok: false, message: unreachable };
  expect(await setup(200, {}).api.list()).toEqual(failed);
  expect(await setup(200, { projects: [{}] }).api.list()).toEqual(failed);
});

test("a changed project takes its place in the list", () => {
  const other = { ...web, id: "8", name: "Billing" };
  expect(putProject([web], other)).toEqual([other, web]);
  const renamed = { ...web, name: "About us" };
  expect(putProject([other, web], renamed)).toEqual([renamed, other]);
});

test("projects with the same name are sorted by prefix", () => {
  const second = { ...web, id: "1", prefix: "WEB" };
  expect(putProject([second], web)).toEqual([web, second]);
  expect(putProject([web], second)).toEqual([web, second]);
});

test("only a refused prefix points to the prefix field", async () => {
  const taken = vi.fn();
  const other = setup(409, { code: "id_taken", message: "Try again." });
  await other.api.create(web, taken);
  expect(taken).not.toHaveBeenCalled();
  const refused = setup(409, { code: "prefix_taken", message: "Taken." });
  expect(await refused.api.create(web, taken)).toEqual({
    ok: false,
    message: "Taken.",
  });
  expect(taken).toHaveBeenCalledOnce();
});
