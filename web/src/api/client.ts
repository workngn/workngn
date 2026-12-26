import createClient from "openapi-fetch";
import { requestReload } from "../versionNotice";
import type { paths } from "./schema.gen";

// A failed fetch can reveal a lost connection before the browser notices: "lost". Every answer says "answered".
export const connection = new EventTarget();
export class NoReply extends Error {}

const proxyPage = {
  code: "server_error",
  message:
    "The proxy sent a page instead of an answer. The server may still be starting. Try again in a moment.",
};
const proxyRefusal = {
  code: "refused_by_proxy",
  message:
    "Something in front of the server refused this. Ask whoever runs the server to check its proxy.",
};
const isRefusal = (status: number) => status >= 400 && status < 500;

/**
 * Sends the described requests. Every request to the server goes through here, so nobody can
 * forget to say whose page it comes from: the ID of the account that the page shows, or null
 * where nobody is signed in. The tabs of a browser share one sign-in, so without it a request
 * would count as sent by whoever signed in last. The server refuses it then.
 * It calls onSignedOut when the person of this page isn't signed in any more.
 */
export function connect(
  baseUrl: string,
  accountId: string | null,
  onSignedOut: () => void,
  fetchFn: typeof fetch,
) {
  const client = createClient<paths>({
    baseUrl,
    fetch: fetchFn,
    ...(accountId !== null && {
      headers: { "Workbench-Account": accountId },
    }),
  });
  client.use({
    onError({ error }) {
      connection.dispatchEvent(new Event("lost"));
      return new NoReply("No reply", { cause: error });
    },
    onResponse({ response }) {
      connection.dispatchEvent(new Event("answered"));
      if (response.headers.get("Workbench-Reload") === "1") requestReload();
      if (response.status === 401) onSignedOut();
      if (/^text\/html\b/i.test(response.headers.get("Content-Type") ?? "")) {
        // A refusal stays one. Otherwise its message would go out again and again.
        if (isRefusal(response.status))
          return Response.json(proxyRefusal, { status: response.status });
        // Even a maintenance page with status 200 isn't a successful request.
        return Response.json(proxyPage, { status: 503 });
      }
    },
  });
  return client;
}

const silence = 60_000; // milliseconds without any progress, before an upload counts as lost

/**
 * Sends one file, with the same words about whose page it is. It isn't part of connect, because
 * fetch can't tell how far an upload is. There is no answer if the connection was lost.
 */
export function sendFile(
  address: string,
  accountId: string,
  onSignedOut: () => void,
  file: File,
  onProgress: (done: number) => void,
) {
  const request = new XMLHttpRequest();
  const answer = new Promise<{ status: number; body: unknown } | undefined>(
    (resolve) => {
      let timer: ReturnType<typeof setTimeout>;
      const alive = () => {
        clearTimeout(timer);
        timer = setTimeout(() => request.abort(), silence);
      };
      const lost = () => {
        clearTimeout(timer);
        resolve(undefined);
      };
      request.upload.onprogress = ({ loaded, total }) => {
        alive();
        if (total > 0) onProgress(loaded / total);
      };
      request.onload = () => {
        clearTimeout(timer);
        if (
          request.status === 404 &&
          request.getResponseHeader("Workbench-Reload") === "1"
        )
          requestReload();
        if (request.status === 401) onSignedOut();
        const { status, responseText } = request;
        let body = parsed(responseText);
        if (status === 413 && !body)
          body = {
            code: "file_too_large",
            message:
              "The proxy refused this file. Ask whoever runs the server to allow uploads of up to 25 MB.",
          };
        else if (isRefusal(status) && responseText.trimStart().startsWith("<"))
          body = proxyRefusal;
        resolve({ status, body });
      };
      request.onerror = lost;
      request.onabort = lost;
      request.open("POST", address);
      request.setRequestHeader("Workbench-Account", accountId);
      request.setRequestHeader("Content-Type", "application/octet-stream");
      request.setRequestHeader("Workbench-File-Name", forHeader(file.name));
      alive();
      request.send(file);
    },
  );
  return { answer, stop: () => request.abort() };
}

/** A header can only have simple characters. Half of an emoji would make the encoding fail. */
const forHeader = (name: string) =>
  encodeURIComponent(name.replace(/\p{Surrogate}/gu, "\ufffd"));

function parsed(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}
