import { createServer } from "node:http";

export type FakeTool = Awaited<ReturnType<typeof startFakeTool>>;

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
  const server = createServer((request, response) => {
    let body = "";
    request.on("data", (piece) => {
      body += String(piece);
    });
    request.on("end", () => {
      const key = request.headers.authorization;
      if (key !== `Bearer ${goodToolKey}`) {
        response.writeHead(401, { "Content-Type": "text/plain" });
        response.end(`Wrong key: ${key}`);
        return;
      }
      response.writeHead(200, { "Content-Type": "application/json" });
      const { id, method, params } = JSON.parse(body);
      if (method === "tools/call") {
        calls.push(params.name);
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
    /** From now on, the tool can do this. */
    offer(now: Action[]) {
      actions = now;
    },
    close: () => new Promise<void>((closed) => server.close(closed)),
  };
}
