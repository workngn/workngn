import { useEffect, useRef } from "react";
import { NavLink, useLocation, useNavigationType } from "react-router";
import "./board.css";
import { type Owner, remembered } from "./remembered";

type Props = { address: string; owner: Owner; projectId: string };

/** Whether the person chose the board of this project last, in this browser. */
export const prefersBoard = (owner: Owner, projectId: string) =>
  remembered.list("boards", owner).includes(projectId);

/** The two ways to look at a project. "address" is the project's own, which shows the list. The filter stays. */
export function ViewSwitch({ address, owner, projectId }: Props) {
  const { search, state } = useLocation();
  const navigation = useNavigationType();
  const views = useRef<HTMLElement>(null);
  // Leave sidebar and history visits alone.
  useEffect(() => {
    if (navigation === "PUSH" && state?.fromViewSwitch)
      views.current
        ?.querySelector<HTMLAnchorElement>('a[aria-current="page"]')
        ?.focus();
  }, [navigation, state]);
  function choose(board: boolean) {
    const others = remembered
      .list("boards", owner)
      .filter((id) => id !== projectId);
    remembered.saveList("boards", owner, [
      ...others,
      ...(board ? [projectId] : []),
    ]);
  }
  return (
    <nav ref={views} className="view-switch" aria-label="View">
      <NavLink
        to={`${address}/board${search}`}
        state={{ fromViewSwitch: true }}
        onClick={() => choose(true)}
      >
        Board
      </NavLink>
      <NavLink
        to={`${address}${search}`}
        state={{ fromViewSwitch: true }}
        end
        onClick={() => choose(false)}
      >
        List
      </NavLink>
    </nav>
  );
}
