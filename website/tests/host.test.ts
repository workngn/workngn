import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { gunzipSync } from "node:zlib";
import { afterAll, beforeAll, beforeEach, expect, test } from "vitest";
import { headers } from "../src/headers.ts";
import { hostConfig, movedTo, project } from "../src/host.ts";
import {
  back,
  type Host,
  makeVersion,
  previewAddress,
  release,
  releases,
  run,
  serving,
} from "../src/publish.ts";

const here = join(import.meta.dirname, "..");
const main = hostConfig().hosting;

test("firebase.json is what src/host.ts says. To write it again: pnpm host", () => {
  expect(JSON.parse(readFileSync(join(here, "firebase.json"), "utf8"))).toEqual(
    hostConfig(),
  );
});

test("the host sends the same headers as the preview on this computer", () => {
  const sent = Object.fromEntries(
    main.headers.map((one) => [
      one.source,
      Object.fromEntries(one.headers.map((h) => [h.key, h.value])),
    ]),
  );
  expect(sent).toEqual({
    "**": headers["/*"],
    "/fonts/**": headers["/fonts/*"],
  });
  expect(Object.keys(headers)).toHaveLength(2);
  expect(serving(main).headers[0]).toEqual({
    glob: "**",
    headers: headers["/*"],
  });
});

test("the old address of the releases leads to the changelog for good", () => {
  expect(main.redirects).toEqual([
    { source: "/releases{,/**}", destination: "/changelog/", type: 301 },
  ]);
  expect(serving(main).redirects).toEqual([
    { glob: "/releases{,/**}", location: "/changelog/", statusCode: 301 },
  ]);
  for (const path of ["/releases", "/releases/", "/releases/0.1.0/"])
    expect(movedTo(path), path).toBe("/changelog/");
  expect(movedTo("/changelog/")).toBeUndefined();
  expect(movedTo("/releases-of-others/")).toBeUndefined();
});

// A small server that behaves like the parts of Firebase Hosting that we use.
// No test calls Google, and no test needs gcloud.
type Seen = {
  method: string;
  path: string;
  body: unknown;
  project?: string;
  token?: string;
};
const seen: Seen[] = [];
const stored = new Set<string>();
const said: string[] = [];
let live = "";
let address = "";
let trick = "";

const server = createServer((request, answer) => {
  const parts: Uint8Array[] = [];
  request.on("data", (part) => parts.push(part));
  request.on("end", () => {
    const bytes = new Uint8Array(
      parts.reduce((sum, part) => sum + part.length, 0),
    );
    let at = 0;
    for (const part of parts) {
      bytes.set(part, at);
      at += part.length;
    }
    const [path = "", query = ""] = request.url.split("?");
    const upload = path.startsWith("/upload/");
    const body =
      upload || bytes.length === 0
        ? bytes
        : JSON.parse(new TextDecoder().decode(bytes));
    seen.push({
      method: request.method,
      path: request.url,
      body,
      project: request.headers["x-goog-user-project"],
      token: request.headers.authorization,
    });
    const reply = (status: number, value: unknown) =>
      answer
        .writeHead(status, { "Content-Type": "application/json" })
        .end(JSON.stringify(value));
    const version = new URLSearchParams(query).get("versionName") ?? "";
    if (request.headers.authorization !== "Bearer made-up-token")
      return reply(401, { error: { message: "Who are you?" } });
    if (upload) {
      const hash = path.split("/").at(-1) ?? "";
      const real = createHash("sha256").update(bytes).digest("hex");
      if (real !== hash)
        return reply(400, { error: { message: "The hash is wrong" } });
      gunzipSync(bytes);
      stored.add(hash);
      return reply(200, {});
    }
    if (request.method === "POST" && path.endsWith("/versions"))
      return reply(200, {
        name: `${path.slice(9)}/v${seen.length}`,
        status: "CREATED",
      });
    if (path.endsWith(":populateFiles")) {
      const hashes = Object.values(
        (body as { files: Record<string, string> }).files,
      );
      return reply(200, {
        uploadRequiredHashes: hashes.filter((hash) => !stored.has(hash)),
        uploadUrl:
          trick ||
          `${address}/upload${path.slice(8).replace(":populateFiles", "/files")}`,
      });
    }
    if (request.method === "PATCH") return reply(200, { status: "FINALIZED" });
    if (request.method === "POST" && path.endsWith("/channels"))
      return query.includes("taken")
        ? reply(409, { error: { message: "It exists" } })
        : reply(200, {});
    if (request.method === "GET" && path.includes("/channels/"))
      return reply(200, {
        url: "https://workngn-website--preview-abc123.web.app",
      });
    if (request.method === "POST" && path.endsWith("/releases")) {
      if (!path.includes("/channels/")) live = version;
      return reply(200, { type: "DEPLOY" });
    }
    if (request.method === "GET" && path.endsWith("/releases"))
      return reply(200, {
        releases: [
          {
            releaseTime: "2027-01-02T10:00:00Z",
            type: "DEPLOY",
            version: {
              name: "sites/workngn-website/versions/bbb",
              status: "FINALIZED",
            },
          },
          {
            releaseTime: "2027-01-01T10:00:00Z",
            message: "First",
            version: {
              name: "sites/workngn-website/versions/aaa",
              status: "FINALIZED",
            },
          },
        ],
      });
    reply(404, { error: { message: "No such call" } });
  });
});

let host: Host;

// Node closes a connection that is idle for 5 seconds. Building the website between two requests can take longer.
server.keepAliveTimeout = 0;

beforeAll(
  () =>
    new Promise<void>((ready) =>
      server.listen(0, "127.0.0.1", () => {
        address = `http://127.0.0.1:${server.address().port}`;
        ready();
      }),
    ),
);
afterAll(() => server.close());
beforeEach(() => {
  seen.length = 0;
  said.length = 0;
  stored.clear();
  live = "";
  trick = "";
  host = {
    api: address,
    uploads: [address],
    token: "made-up-token",
    project,
    say: (line) => said.push(line),
  };
});

const files = new Map([
  ["/index.html", new TextEncoder().encode("<h1>Home</h1>")],
  ["/changelog/index.html", new TextEncoder().encode("<h1>Changes</h1>")],
]);
const uploads = () => seen.filter((one) => one.path.startsWith("/upload/"));

test("a version gets the settings and every file, and nothing is public yet", async () => {
  const name = await makeVersion(host, main, files);
  expect(name).toMatch(/^sites\/workngn-website\/versions\/v\d+$/);
  expect(seen[0]?.body).toEqual({ config: serving(main) });
  expect(seen[1]?.body).toEqual({
    files: {
      "/index.html": expect.stringMatching(/^[0-9a-f]{64}$/),
      "/changelog/index.html": expect.stringMatching(/^[0-9a-f]{64}$/),
    },
  });
  expect(uploads()).toHaveLength(2);
  expect(seen.at(-1)).toMatchObject({
    method: "PATCH",
    body: { status: "FINALIZED" },
  });
  expect(live).toBe("");
});

test("a file that the host already has isn't sent again", async () => {
  await makeVersion(host, main, files);
  seen.length = 0;
  await makeVersion(
    host,
    main,
    new Map([...files, ["/new.txt", new TextEncoder().encode("new")]]),
  );
  expect(uploads()).toHaveLength(1);
  expect(said.at(-1)).toContain("3 files, 1 of them new");
});

test("every call names the project, and the token is in no address and no line", async () => {
  const name = await makeVersion(host, main, files);
  await previewAddress(host, main.site, "preview");
  await release(host, main.site, name, { channel: "preview" });
  await release(host, main.site, name);
  await releases(host, main.site);
  await back(host, main.site, "aaa");
  expect(seen.length).toBeGreaterThan(10);
  for (const one of seen) {
    expect(one.project, one.path).toBe("workngn-website");
    expect(one.token, one.path).toBe("Bearer made-up-token");
    expect(one.path).not.toContain("made-up-token");
  }
  expect(said.join("\n")).not.toContain("made-up-token");
});

test("a preview goes to its channel and leaves the real address alone", async () => {
  const name = await makeVersion(host, main, files);
  expect(await previewAddress(host, main.site, "preview")).toBe(
    "https://workngn-website--preview-abc123.web.app",
  );
  expect(seen.at(-2)?.body).toEqual({ ttl: "604800s" });
  await release(host, main.site, name, { channel: "preview" });
  expect(seen.at(-1)?.path).toContain(
    "/sites/workngn-website/channels/preview/releases?versionName=",
  );
  expect(live).toBe("");
  await release(host, main.site, name);
  expect(live).toBe(name);
});

test("a preview name that exists is used again, and a bad name is refused", async () => {
  expect(await previewAddress(host, main.site, "taken")).toContain("web.app");
  await expect(previewAddress(host, main.site, "live")).rejects.toThrow(
    "preview name",
  );
  await expect(previewAddress(host, main.site, "A/b")).rejects.toThrow(
    "preview name",
  );
});

test("going back puts an earlier version at the real address", async () => {
  expect(await releases(host, main.site)).toEqual([
    "2027-01-02T10:00:00Z  bbb  FINALIZED  DEPLOY",
    "2027-01-01T10:00:00Z  aaa  FINALIZED  First",
  ]);
  await back(host, main.site, "aaa");
  expect(live).toBe("sites/workngn-website/versions/aaa");
  expect(seen.at(-1)?.body).toEqual({ message: "Back to aaa" });
  await expect(back(host, main.site, "../x")).rejects.toThrow(
    "pnpm online releases",
  );
});

test("a refusal stops with the host's reason, and files go to no other place", async () => {
  await expect(
    makeVersion({ ...host, token: "wrong" }, main, files),
  ).rejects.toThrow(
    "POST /v1beta1/sites/workngn-website/versions answered 401: Who are you?",
  );
  trick = "https://example.com/upload";
  await expect(makeVersion(host, main, files)).rejects.toThrow(
    "unknown place for files",
  );
  expect(uploads()).toHaveLength(0);
});

test("the commands: a preview builds and shows its address, and live changes the real address", async () => {
  await run(host, ["preview"]);
  expect(said.at(-1)).toBe(
    "Preview: https://workngn-website--preview-abc123.web.app",
  );
  expect(live).toBe("");
  await run(host, ["live"]);
  expect(live).toContain("sites/workngn-website/versions/");
  expect(said.at(-1)).toBe("It is at the real address.");
  await run(host, ["back", "aaa"]);
  expect(live).toBe("sites/workngn-website/versions/aaa");
  await expect(run(host, ["sites"])).rejects.toThrow("Use: pnpm online");
}, 60_000); // it builds the whole website twice, which takes long on a busy disk
