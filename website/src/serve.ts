import { createServer } from "node:http";
import { headers } from "./headers.ts";
import { movedTo } from "./host.ts";
import { toFile } from "./links.ts";
import { makeSite, readContent } from "./makeSite.ts";

// Shows the site on this computer. Every visit reads the content again,
// so after a change to a text it's enough to load the page again.
const port = Number(process.env.PORT ?? 4321);

const types: Record<string, string> = {
  html: "text/html; charset=utf-8",
  css: "text/css; charset=utf-8",
  xml: "application/xml; charset=utf-8",
  txt: "text/plain; charset=utf-8",
  svg: "image/svg+xml",
  png: "image/png",
  webp: "image/webp",
  woff2: "font/woff2",
};

const server = createServer((request, answer) => {
  const path = request.url.split("?")[0] ?? "/";
  try {
    const moved = movedTo(path);
    if (moved) {
      answer.writeHead(301, { Location: moved }).end();
      return;
    }
    const files = makeSite(readContent());
    const file = toFile(path);
    if (files.has(`${file}/index.html`)) {
      answer.writeHead(307, { Location: `${path}/` }).end();
      return;
    }
    const found = files.has(file) ? file : "404.html";
    const type = types[found.split(".").at(-1) ?? ""] ?? "text/plain";
    answer
      .writeHead(found === file ? 200 : 404, {
        ...headers["/*"],
        "Content-Type": type,
      })
      .end(files.get(found));
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    console.error(message);
    answer.writeHead(500, { "Content-Type": "text/plain; charset=utf-8" });
    answer.end(message);
  }
});
server.on("error", (error) => {
  console.error(`${error.message}\nTo use another port: PORT=4322 pnpm start`);
  process.exitCode = 1;
});
server.listen(port, "127.0.0.1", () =>
  console.log(`The website is at http://127.0.0.1:${port}`),
);
