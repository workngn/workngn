import { Note } from "./design";

/** Until agents really work. Every page that offers one says it, so that nobody waits for nothing. */
export function NotYet({
  start,
  ownerName,
  archived,
}: {
  start?: string;
  ownerName?: string;
  archived?: boolean;
}) {
  return (
    <Note>
      Agents can't work yet.{" "}
      {start
        ? `If you start ${start}, it waits until they can.`
        : archived
          ? "An archived agent can't be edited."
          : ownerName
            ? `Only ${ownerName} can edit this agent.`
            : "You can prepare them."}
    </Note>
  );
}
