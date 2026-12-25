import { Note } from "./design";

/** Until agents really work. Every page that offers one says it, so that nobody waits for nothing. */
export function NotYet({ start }: { start?: string }) {
  return (
    <Note>
      Agents can't work yet.{" "}
      {start
        ? `If you start ${start}, it waits until they can.`
        : "You can prepare them."}
    </Note>
  );
}
