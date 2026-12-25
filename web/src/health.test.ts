import { afterEach, expect, test, vi } from "vitest";
import { loadHealth } from "./health";

const url = "http://test.local";
const unreachable = {
  kind: "problem",
  message: "The server can't be reached.",
};

afterEach(() => vi.restoreAllMocks());

/** Pretends to be the server: always gives the same reply. */
function reply(status: number, body: string, type = "application/json") {
  return async () =>
    new Response(body, { status, headers: { "Content-Type": type } });
}

test("everything works", async () => {
  const server = reply(200, '{"version":"1.2.3","database":"ok"}');
  expect(await loadHealth(url, server)).toEqual({
    kind: "ok",
    version: "1.2.3",
  });
});

test("the address of the source is only ever a website", async () => {
  const about = async (source: string) =>
    loadHealth(
      url,
      reply(200, JSON.stringify({ version: "1", source, database: "ok" })),
    );
  const source = "https://git.example.com/ours";
  expect(await about(source)).toEqual({ kind: "ok", version: "1", source });
  expect(await about("javascript:alert(1)")).toEqual({
    kind: "ok",
    version: "1",
  });
});

test("the database is down", async () => {
  const server = reply(503, '{"version":"1.2.3","database":"unavailable"}');
  expect(await loadHealth(url, server)).toEqual({
    kind: "problem",
    message: "The database isn't responding.",
  });
});

test.each([
  ["an error page", reply(502, "<h1>Bad gateway</h1>", "text/html")],
  ["success that isn't JSON", reply(200, "<h1>Hi</h1>", "text/html")],
  ["wrong data", reply(200, "{}")],
  ["empty data", reply(200, "null")],
])("the reply is %s", async (_name, server) => {
  expect(await loadHealth(url, server)).toEqual(unreachable);
});

test("nothing is listening", async () => {
  const server = async () => {
    throw new TypeError("failed");
  };
  expect(await loadHealth(url, server)).toEqual(unreachable);
});

test("the server never answers", async () => {
  const limit = vi
    .spyOn(AbortSignal, "timeout")
    .mockImplementation(() => AbortSignal.abort()); // time is up at once
  const server = (request: RequestInfo | URL) =>
    new Promise<Response>((_resolve, reject) => {
      const { signal } = request as Request;
      if (signal.aborted) reject(signal.reason);
    });
  expect(await loadHealth(url, server)).toEqual(unreachable);
  expect(limit).toHaveBeenCalledWith(5000);
});

test("it asks for the right address", async () => {
  const server = vi.fn(reply(200, '{"version":"1.2.3","database":"ok"}'));
  await loadHealth(url, server as typeof fetch);
  const [request] = server.mock.calls[0] as unknown as [Request];
  expect(`${request.method} ${request.url}`).toBe(
    "GET http://test.local/api/v1/health",
  );
});
