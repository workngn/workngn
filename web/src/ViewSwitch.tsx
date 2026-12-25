import { useEffect, useRef } from "react";
import { NavLink, useLocation, useNavigationType } from "react-router";
import "./board.css";

/** The two ways to look at a project. "address" is the project's own, which shows the list. The filter stays. */
export function ViewSwitch({ address }: { address: string }) {
  const { search, state } = useLocation();
  const navigation = useNavigationType();
  const views = useRef<HTMLElement>(null);
  // Each page draws a new switch. Leave sidebar and history visits alone.
  useEffect(() => {
    if (navigation === "PUSH" && state?.fromViewSwitch)
      views.current
        ?.querySelector<HTMLAnchorElement>('a[aria-current="page"]')
        ?.focus();
  }, [navigation, state]);
  return (
    <nav ref={views} className="view-switch" aria-label="View">
      <NavLink
        to={`${address}/board${search}`}
        state={{ fromViewSwitch: true }}
      >
        Board
      </NavLink>
      <NavLink to={`${address}${search}`} state={{ fromViewSwitch: true }} end>
        List
      </NavLink>
    </nav>
  );
}
