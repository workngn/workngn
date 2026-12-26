/**
 * What to do with a link that leads nowhere. It stands there for everything that isn't found, so it gives away
 * nothing about what is private.
 */
export function PerhapsPrivate({ what }: { what: string }) {
  return (
    <p>
      The address may be wrong. If somebody sent you the link, ask them: {what}{" "}
      in a private channel opens only for the people in that channel.
    </p>
  );
}
