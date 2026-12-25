import { connect, createServer, type Socket } from "node:net";

export type Cable = Awaited<ReturnType<typeof createCable>>;

/**
 * A network cable that a test can pull out. It passes everything on between one browser and
 * the page. The browser's own "offline" switch leaves open live connections alone.
 */
export async function createCable(pagePort: number) {
  const ends = new Set<Socket>();
  let pulled = false;
  let onAnswer: (() => void) | undefined; // someone waits for the next answer to a change

  const listener = createServer((browser) => {
    if (pulled) {
      browser.destroy();
      return;
    }
    const page = connect(pagePort, "127.0.0.1");
    let asked = false; // whether the browser's last request wants to change something
    link(browser, page, (data) => {
      // A browser may send the rest of a request later, as WebKit does. That isn't a new one.
      const start = /^([A-Z]+) \//.exec(String(data));
      if (start) asked = start[1] === "POST";
    });
    link(page, browser, () => {
      if (asked) onAnswer?.();
    });
  });

  /** Passes data on, after "look" has seen it. */
  function link(from: Socket, to: Socket, look: (data: unknown) => void) {
    ends.add(from);
    from.on("data", (data) => {
      look(data);
      if (!pulled) to.write(data);
    });
    from.on("end", () => to.end());
    from.on("error", () => to.destroy());
    from.on("close", () => ends.delete(from));
  }

  /** Ends every connection at once, and refuses new ones. */
  function pullOut() {
    pulled = true;
    onAnswer = undefined;
    for (const end of ends) end.destroy();
  }

  // 0 lets the system choose a free port.
  await new Promise<void>((ready) => listener.listen(0, "127.0.0.1", ready));

  return {
    address: `http://127.0.0.1:${listener.address().port}`,
    pullOut,
    /** Pulls it out when the server has saved the next change, but before the browser hears so. */
    pullOutBeforeAnswer: () =>
      new Promise<void>((done) => {
        onAnswer = () => {
          pullOut();
          done();
        };
      }),
    plugIn() {
      pulled = false;
    },
    close() {
      listener.close();
      pullOut();
    },
  };
}
