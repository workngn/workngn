import {
  createContext,
  Fragment,
  useContext,
  useEffect,
  useMemo,
  useSyncExternalStore,
} from "react";
import { PersonSign, TicketLink } from "./design";
import { RowLink } from "./RowLink";
import { splitNames, type TicketCards } from "./ticketCards";
import type { Ticket } from "./tickets";
import { assigneeWords, stages, statusWords, titleOf } from "./ticketWords";

type Context = { cards: TicketCards; addressOf: (ticket: Ticket) => string };
export const TicketCardsContext = createContext<Context | undefined>(undefined);

const none: ReturnType<TicketCards["current"]> = new Map();
const nothing = () => () => {};

/** The tickets that the page shows in its texts. It is another object whenever one changes. */
export function useTicketCards() {
  const cards = useContext(TicketCardsContext)?.cards;
  return useSyncExternalStore(
    cards?.subscribe ?? nothing,
    cards?.current ?? (() => none),
  );
}

/**
 * A text in which the names of tickets, such as APP-12, show the ticket as it is now. For someone
 * who can't see a ticket its name stays as it was typed, like one that belongs to no ticket.
 */
export function TicketText({ text }: { text: string }) {
  const context = useContext(TicketCardsContext);
  const pieces = useMemo(() => splitNames(text), [text]);
  if (!context || pieces.length === 1) return text;
  return <Named {...context} pieces={pieces} />;
}

/** Every second piece is a name. */
function Named({ cards, addressOf, pieces }: Context & { pieces: string[] }) {
  useEffect(
    () => cards.want(pieces.filter((_, place) => place % 2 === 1)),
    [cards, pieces],
  );
  const found = useTicketCards();
  return pieces.map((piece, place) => {
    const ticket = place % 2 === 1 ? found.get(piece) : undefined;
    // biome-ignore lint/suspicious/noArrayIndexKey: the pieces of a text never move
    if (!ticket) return <Fragment key={place}>{piece}</Fragment>;
    return (
      <TicketCard
        // biome-ignore lint/suspicious/noArrayIndexKey: see above
        key={place}
        ticket={ticket}
        number={piece}
        href={addressOf(ticket)}
      />
    );
  });
}

type CardProps = { ticket: Ticket; number: string; href: string };

/** A ticket inside a text, as it is now. */
export function TicketCard({ ticket, number, href }: CardProps) {
  const { status, assignee } = ticket;
  return (
    <TicketLink
      number={number}
      title={titleOf(ticket)}
      status={statusWords[status]}
      stage={stages[status]}
      {...(assignee && {
        assignee: {
          name: assigneeWords(ticket),
          sign: <PersonSign name={assignee.name} small />,
        },
      })}
      href={href}
      link={RowLink}
    />
  );
}
