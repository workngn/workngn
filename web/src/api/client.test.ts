import { readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { expect, test, vi } from "vitest";
import { connect } from "./client";

/** Answers every request with this status, and remembers it. */
function server(status: number) {
  return vi.fn(async (_request: Request) => Response.json({}, { status }));
}

async function headerFor(accountId: string | null) {
  const fetchFn = server(200);
  const client = connect(
    "http://test.local",
    accountId,
    () => {},
    fetchFn as typeof fetch,
  );
  await client.GET("/api/v1/me");
  return fetchFn.mock.calls[0]?.[0].headers.get("Workbench-Account");
}

test("each request says whose page it comes from", async () => {
  expect(await headerFor("ana-1")).toBe("ana-1");
  expect(await headerFor(null)).toBeNull(); // nobody is signed in on this page
});

// The type of connect asks for the account. This finds code that goes around it.
test("only connect and the live connection reach the server", () => {
  const ways =
    /\bcreateClient\b|\bfetch\(|new \w*Socket|EventSource|XMLHttp|sendBeacon/;
  const src = fileURLToPath(new URL("../", import.meta.url));
  const files = readdirSync(src, { recursive: true, encoding: "utf8" })
    .filter((file) => /\.tsx?$/.test(file) && !file.includes(".test."))
    .filter((file) => ways.test(readFileSync(src + file, "utf8")));
  expect(files.sort()).toEqual(["api/client.ts", "live.ts"]);
});

test("only a retired request asks the page to reload", async () => {
  const { staleText } = await import("../versionNotice");
  const client = connect(
    "http://test.local",
    "ana",
    vi.fn(),
    server(404) as typeof fetch,
  );
  await client.GET("/api/v1/me");
  expect(staleText()).toBe("");
  const old = connect("http://test.local", "ana", vi.fn(), async () =>
    Response.json({}, { status: 404, headers: { "Workbench-Reload": "1" } }),
  );
  await old.GET("/api/v1/me");
  expect(staleText()).toContain("This page is out of date.");
});

test.each([200, 502, 503])(
  "a proxy page with status %i is a readable failure",
  async (status) => {
    const client = connect(
      "https://example.com",
      null,
      vi.fn(),
      async () =>
        new Response("<html>Maintenance</html>", {
          status,
          headers: { "Content-Type": "text/html; charset=utf-8" },
        }),
    );
    const result = await client.GET("/api/v1/workspaces");
    expect(result.response.ok).toBe(false);
    expect(result.error).toMatchObject({
      message:
        "The proxy sent a page instead of an answer. The server may still be starting. Try again in a moment.",
    });
  },
);
