import { createServer, type ServerResponse } from "node:http";
import { pageAddress } from "./worker";

export type FakeTool = Awaited<ReturnType<typeof startFakeTool>>;

/** The only address that it sends people back to. */
const returnTo = `${pageAddress}/api/v1/tool-sign-in/callback`;

export const goodToolKey = "a-tool-key-for-tests-only";

type Action = { name: string; description: string };

/** Plays a tool that owners connect, on this computer. No test ever asks a real one. */
export async function startFakeTool() {
  let actions: Action[] = [
    {
      name: "list_errors",
      description: "Lists the newest errors of a project.",
    },
    { name: "delete_project", description: "Deletes a project for good." },
  ];
  const calls: string[] = [];
  let nextResult: object | null | undefined;
  let access: string | undefined; // set if it wants a sign-in instead of a key
  let renews = true;
  let known = ""; // set if it lets in only this program, with this secret

  /** Plays the service where people sign in. It has one account, and asks before it lets anybody in. */
  function signIn(
    path: string,
    ask: URLSearchParams,
    credentials: string | undefined,
    response: ServerResponse,
  ) {
    const root = `http://127.0.0.1:${server.address().port}`;
    const say = (answer: object, status = 200) => {
      response.writeHead(status, { "Content-Type": "application/json" });
      response.end(JSON.stringify(answer));
    };
    switch (path) {
      case "/.well-known/oauth-protected-resource/mcp":
        return say({ resource: `${root}/mcp`, authorization_servers: [root] });
      case "/.well-known/oauth-authorization-server":
        return say({
          issuer: root,
          authorization_endpoint: `${root}/authorize`,
          token_endpoint: `${root}/token`,
          registration_endpoint: `${root}/register`,
          code_challenge_methods_supported: ["S256"],
        });
      case "/register":
        if (known) return say({ error: "access_denied" }, 403);
        return say({ client_id: "workngn" }, 201);
      case "/authorize": {
        // Nothing from the request gets into the page as it came.
        if (ask.get("redirect_uri") !== returnTo)
          return say({ error: "invalid_request" }, 400);
        const state = encodeURIComponent(`${ask.get("state")}`);
        const back = (how: string) => `${returnTo}?state=${state}&amp;${how}`;
        response.writeHead(200, { "Content-Type": "text/html" });
        response.end(
          `<h1>Let Workngn in?</h1><a href="${back("code=one")}">Yes</a> <a href="${back("error=access_denied")}">No</a>`,
        );
        return;
      }
      case "/token":
        if (known && credentials !== known)
          return say({ error: "invalid_client" }, 401);
        if (!renews) return say({ error: "invalid_grant" }, 400);
        access = `an-access-${Math.random()}`;
        return say({
          access_token: access,
          token_type: "Bearer",
          refresh_token: "a-renewal",
        });
      default:
        return say({}, 404);
    }
  }

  const server = createServer((request, response) => {
    let body = "";
    request.on("data", (piece) => {
      body += String(piece);
    });
    request.on("end", () => {
      const { pathname, searchParams } = new URL(`http://x${request.url}`);
      const key = request.headers.authorization;
      if (access !== undefined && pathname !== "/mcp")
        return signIn(pathname, searchParams, key, response);
      if (key !== `Bearer ${access ?? goodToolKey}`) {
        response.writeHead(401, { "Content-Type": "text/plain" });
        response.end(`Wrong key: ${key}`);
        return;
      }
      response.writeHead(200, { "Content-Type": "application/json" });
      const { id, method, params } = JSON.parse(body);
      if (method === "tools/call") {
        calls.push(params.name);
        if (nextResult !== undefined) {
          response.end(
            JSON.stringify({ jsonrpc: "2.0", id, result: nextResult }),
          );
          nextResult = undefined;
          return;
        }
        const text = `Two errors in ${params.arguments.project}. Your key: ${key}`;
        const result = {
          resultType: "complete",
          content: [{ type: "text", text }],
        };
        response.end(JSON.stringify({ jsonrpc: "2.0", id, result }));
        return;
      }
      const tools = actions.map((action) => ({
        ...action,
        inputSchema: {
          type: "object",
          properties: { project: { type: "string", description: "Its name" } },
          required: ["project"],
        },
      }));
      response.end(
        JSON.stringify({
          jsonrpc: "2.0",
          id,
          result: { resultType: "complete", tools },
        }),
      );
    });
  });
  await new Promise<void>((ready) => server.listen(0, "127.0.0.1", ready));
  const { port } = server.address();
  return {
    address: `127.0.0.1:${port}`,
    /** The actions of all calls that arrived. */
    calls: () => calls,
    answerNextCall(result: object | null) {
      nextResult = result;
    },
    /** From now on, the tool can do this. */
    offer(now: Action[]) {
      actions = now;
    },
    /** From now on, it takes no key, and wants a sign-in. */
    wantSignIn() {
      access = "nobody yet";
      renews = true;
    },
    /** From now on, it only lets in this program. */
    onlyLetIn(id: string, secret: string) {
      known = `Basic ${btoa(`${id}:${secret}`)}`;
    },
    /** Nobody is signed in any more, and nobody can renew it. */
    endSignIn() {
      access = "nobody any more";
      renews = false;
    },
    close: () => new Promise<void>((closed) => server.close(closed)),
  };
}
