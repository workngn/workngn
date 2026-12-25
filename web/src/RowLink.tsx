import { Link } from "react-router";
import type { RowLinkProps } from "./design";

/** The link of a ListRow in a page. It opens without loading everything again. */
export const RowLink = ({ href, ...rest }: RowLinkProps) => (
  <Link to={href} {...rest} />
);
