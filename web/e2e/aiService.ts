import { createServer } from "node:http";

export type FakeAI = Awaited<ReturnType<typeof startFakeAI>>;

export const goodKey = "a-key-for-tests-only";

/** Plays an AI service on this computer, in OpenAI's format. No test ever asks a real one. */
export async function startFakeAI() {
  let waiting: Promise<void> | undefined;
  let tokens = 1;
  let text = "OK";
  let finish: "length" | undefined;
  let silent = false;
  let refusal = 0;
  let breaks = false;
  const asked: string[] = [];
  const server = createServer((request, response) => {
    const answer = (status: number, body: unknown) => {
      response.writeHead(status, { "Content-Type": "application/json" });
      response.end(JSON.stringify(body));
    };
    let body = "";
    request.on("data", (piece) => {
      body += String(piece);
    });
    request.on("end", async () => {
      if (request.method === "POST") asked.push(body);
      await waiting;
      const key = request.headers.authorization;
      if (key !== `Bearer ${goodKey}`)
        answer(401, { error: { message: `Wrong key: ${key}` } });
      else if (request.url?.endsWith("/v1/models"))
        answer(200, { data: [{ id: "small" }, { id: "only-pictures" }] });
      else if (silent) response.destroy();
      else if (breaks) {
        response.writeHead(200, { "Content-Length": "1000" });
        response.write('{"choices":[{"mess', () => response.destroy());
      } else if (refusal) answer(refusal, { error: { message: "No" } });
      else if (JSON.parse(body).model === "small")
        answer(200, {
          choices: [{ message: { content: text }, finish_reason: finish }],
          usage: { prompt_tokens: 9, completion_tokens: tokens },
        });
      else answer(400, { error: { message: "This isn't a chat model" } });
    });
  });
  await new Promise<void>((ready) => server.listen(0, "127.0.0.1", ready));
  const { port } = server.address();
  return {
    address: `127.0.0.1:${port}`,
    /** The next answers count this many tokens. */
    count(answered: number) {
      tokens = answered;
    },
    /** The next answers say this. */
    say(answered: string, reason?: "length") {
      text = answered;
      finish = reason;
    },
    /** Whether the next questions get no answer at all. */
    hangUp(now: boolean) {
      silent = now;
    },
    /** The next questions fail with this status. 0 ends that. */
    refuse(status: number) {
      refusal = status;
    },
    /** Whether the next answers break off in the middle. */
    breakOff(does: boolean) {
      breaks = does;
    },
    /** Every question to a model so far. */
    asked,
    /** Answers nothing until the test calls what this returns. */
    hold() {
      let goOn = () => {};
      waiting = new Promise((done) => {
        goOn = done;
      });
      return goOn;
    },
    close: () => new Promise<void>((closed) => server.close(closed)),
  };
}
