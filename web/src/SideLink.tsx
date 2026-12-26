import type { ReactNode } from "react";
import { NavLink, useMatch } from "react-router";
import { ListRow, type RowLinkProps } from "./design";
import { hint } from "./shortcuts";

// NavLink marks the open page itself, so the row's own mark is left out.
const link = ({ href, "aria-current": _, ...rest }: RowLinkProps) => (
  <NavLink
    to={href}
    {...rest}
    {...(href.endsWith("/inbox")
      ? hint("inbox")
      : href.endsWith("/my-work")
        ? hint("mine")
        : {})}
  />
);
const exactLink = ({ href, "aria-current": _, ...rest }: RowLinkProps) => (
  <NavLink to={href} end {...rest} />
);

/** A row of the side list that opens a page of the product. "end" marks only that exact page. */
export function SideLink(props: {
  to: string;
  end?: boolean;
  /** In a folded group or archived project, keep just the open page. */
  currentOnly?: boolean;
  /** Something behind this link is new for the person. */
  unread?: boolean;
  /** Something new there mentions them. */
  mention?: boolean;
  /** Something set aside. "count" then has a word that says what it is. */
  quiet?: boolean;
  /** How many things wait behind this link. */
  count?: ReactNode;
  children: ReactNode;
}) {
  const current = useMatch({ path: props.to, end: !!props.end });
  if (props.currentOnly && !current) return null;
  return (
    <ListRow
      href={props.to}
      link={props.end ? exactLink : link}
      unread={props.unread}
      mention={props.mention}
      quiet={props.quiet}
      end={props.count}
    >
      {props.children}
    </ListRow>
  );
}
