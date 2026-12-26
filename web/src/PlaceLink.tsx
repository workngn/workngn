import {
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useMemo,
  useSyncExternalStore,
} from "react";
import { Link } from "react-router";
import type { Channel } from "./channels";
import { MessageLink } from "./design";
import type { Conversation } from "./direct";
import {
  type Found,
  isAt,
  keyOf,
  type Links,
  type Place,
  readPlace,
  workspacePath,
} from "./links";
import type { Project } from "./projects";
import { RowLink } from "./RowLink";
import { TicketCard, useTicketCards } from "./TicketText";
import type { Ticket } from "./tickets";
import { ticketNumber } from "./ticketWords";

type Context = {
  links: Links;
  base: string; // the workspace's address, such as "/w/123"
  channels: Channel[];
  conversations: Conversation[];
  projects: Project[];
};
/** What the addresses in this workspace's messages lead to. */
export const LinksContext = createContext<Context | undefined>(undefined);

const none: ReturnType<Links["current"]> = new Map();
const nothing = () => () => {};

function useFound() {
  const links = useContext(LinksContext)?.links;
  return useSyncExternalStore(
    links?.subscribe ?? nothing,
    links?.current ?? (() => none),
  );
}

/** Another object whenever something that a text names comes, changes or goes. */
export function useNamedInTexts() {
  const tickets = useTicketCards();
  const found = useFound();
  return useMemo(() => ({ tickets, found }), [tickets, found]);
}

type Props = {
  address: string;
  /** Whether the text of the link is only its address. Then what it leads to can take its place. */
  bare: boolean;
  children: ReactNode;
};

/**
 * A link in what a person wrote. One to this workspace opens in the same window.
 * Its address becomes a name if the reader can see what it leads to. If not, the address stays, exactly as
 * for one that leads nowhere.
 */
export function TextLink({ address, bare, children }: Props) {
  const context = useContext(LinksContext);
  const place =
    context && readPlace(address, window.location.origin, context.base);
  const path =
    place?.path ??
    (context && workspacePath(address, window.location.origin, context.base));
  if (!path)
    // "noopener noreferrer" keeps the other site away from our page and its address.
    return (
      <a href={address} target="_blank" rel="noopener noreferrer">
        {children}
      </a>
    );
  const link = <Link to={path}>{children}</Link>;
  return bare && place && context ? (
    <Named context={context} place={place}>
      {link}
    </Named>
  ) : (
    link
  );
}

type NamedProps = { context: Context; place: Place; children: ReactNode };

function Named({ context, place, children }: NamedProps) {
  const { links } = context;
  const key = keyOf(place);
  useEffect(() => links.want([key]), [links, key]);
  const found = useFound().get(key);
  const ticket = found && ticketAt(context, place, found);
  if (ticket) return <TicketCard {...ticket} href={place.path} />;
  const name = found && nameOf(context, place, found);
  if (!name) return children;
  return <MessageLink name={name} href={place.path} link={RowLink} />;
}

function ticketAt(
  { projects }: Context,
  place: Place,
  found: Found,
): { ticket: Ticket; number: string } | undefined {
  if (found.kind !== "ticket" || place.kind !== "ticket") return undefined;
  const { ticket } = found;
  const project = projects.find(({ id }) => id === ticket.projectId);
  return project && project.id === place.projectId
    ? { ticket, number: ticketNumber(project.prefix, ticket.number) }
    : undefined;
}

/** The name comes from the person's own lists, so it goes as soon as they lose the channel. */
function nameOf(
  { channels, conversations }: Context,
  place: Place,
  found: Found,
) {
  if (found.kind !== "message" || place.kind !== "message") return undefined;
  const { message } = found;
  if (!isAt(message, place)) return undefined;
  const channel = channels.find(({ id }) => id === message.channelId);
  const direct = conversations.some(({ id }) => id === message.channelId);
  if (!channel && !direct) return undefined;
  if (message.deleted) return "Message deleted";
  // Without the names, because the link can stand in a channel, where others look at it too.
  return channel ? `Message in # ${channel.name}` : "Direct message";
}
