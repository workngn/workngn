import { createServer } from "node:net";
import { test as withoutMail } from "./journey";
import { pageAddress } from "./worker";

type Mail = { to: string; text: string };
export type FakeMail = Awaited<ReturnType<typeof startFakeMail>>;

/** Plays a mail server on this computer. It keeps emails and never passes them on. */
async function startFakeMail() {
  const mails: Mail[] = [];
  const server = createServer((visitor) => {
    let to = "";
    let text: string | undefined; // while an email is coming in
    let rest = "";
    visitor.on("error", () => {});
    visitor.write("220 fake\r\n");
    visitor.on("data", (piece) => {
      const lines = (rest + String(piece)).split("\r\n");
      rest = lines.pop() ?? "";
      for (const line of lines) {
        if (text !== undefined) {
          if (line !== ".") {
            text += `${line}\n`;
            continue;
          }
          mails.push({ to, text });
          text = undefined;
        }
        if (line.startsWith("RCPT")) to = /<(.*)>/.exec(line)?.[1] ?? "";
        if (line === "DATA") text = "";
        visitor.write(line === "DATA" ? "354 go on\r\n" : "250 ok\r\n");
        if (line === "QUIT") visitor.end();
      }
    });
  });
  await new Promise<void>((ready) => server.listen(0, "127.0.0.1", ready));
  const { port } = server.address();
  let read = 0;
  return {
    address: `127.0.0.1:${port}`,
    /** The next email that nobody has read yet. */
    async next(): Promise<Mail> {
      for (const end = Date.now() + 10_000; Date.now() < end; ) {
        const mail = mails[read];
        if (mail) {
          read++;
          return mail;
        }
        await new Promise((wait) => setTimeout(wait, 20));
      }
      throw new Error("No email came");
    },
    close: () => server.close(),
  };
}

/** Tests with a server that can send email, to the pretended mail server. */
export const test = withoutMail.extend<{ mail: FakeMail }>({
  // biome-ignore lint/correctness/noEmptyPattern: Playwright insists on it
  mail: async ({}, use) => {
    const mail = await startFakeMail();
    await use(mail);
    mail.close();
  },
  settings: async ({ mail }, use) =>
    use({
      MAIL_SERVER: mail.address,
      MAIL_FROM: "workngn@example.com",
      PUBLIC_URL: pageAddress,
    }),
});
