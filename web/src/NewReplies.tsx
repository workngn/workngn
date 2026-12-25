import { Link } from "react-router";
import { Icon, MentionSign } from "./design";
import { mentionsYou, type UnreadPlace } from "./unread";

type Props = {
  address: string; // the channel's or conversation's own
  /** What is new there, in threads and outside of them. */
  here: UnreadPlace[];
  /** Such as "in #general". Only screen readers say it, unless it has to be shown. */
  where: string;
  shown?: boolean; // where the channel has no row of its own
};

/** A row under a channel or conversation that leads to new replies, first to one that mentions the person. */
export function NewReplies({ address, here, where, shown }: Props) {
  const threads = here
    .filter((place) => place.threadId)
    .sort(
      (a, b) =>
        Number(mentionsYou(b)) - Number(mentionsYou(a)) || a.first - b.first,
    );
  const [next] = threads;
  if (!next) return null;
  return (
    <Link className="w-row new-replies" to={`${address}/t/${next.threadId}`}>
      <Icon name="reply" />
      <span>
        {threads.length === 1
          ? "New replies in a thread"
          : `New replies in ${threads.length} threads`}
        {shown ? (
          ` ${where}`
        ) : (
          <span className="w-hidden-text">{` ${where}`}</span>
        )}
      </span>
      {mentionsYou(next) && (
        <span className="w-row-end">
          <MentionSign />
        </span>
      )}
    </Link>
  );
}
