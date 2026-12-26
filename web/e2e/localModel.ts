import { createServer } from "node:http";

/** Plays a model on someone's own computer, which answers OpenCode. */
export async function startLocalModel() {
  const asked: string[] = [];
  const server = createServer((request, response) => {
    let text = "";
    request.on("data", (part) => {
      text += String(part);
    });
    request.on("end", () => {
      const key = request.headers.authorization ?? "no key";
      asked.push(`${JSON.parse(text).model}, ${key}`);
      response.end(
        'data: {"choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":200}}\n\ndata: [DONE]\n\n',
      );
    });
  });
  await new Promise<void>((ready) => server.listen(0, "127.0.0.1", ready));
  return {
    address: `http://127.0.0.1:${server.address().port}/v1`,
    /** The model and the key of every question so far. */
    asked,
    close: () => new Promise<void>((closed) => server.close(closed)),
  };
}
