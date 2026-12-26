import { type ReactNode, useState } from "react";
import { Icon, SideHeading } from "./design";
import { type Owner, remembered } from "./remembered";

type Group = "Channels" | "Direct messages" | "Projects" | "Workspace";
export type Fold = { folded: boolean; toggle: () => void };

export function useMenuGroups(owner: Owner) {
  const [closed, setClosed] = useState(() => remembered.list("folded", owner));
  return (name: Group): Fold => {
    const folded = closed.includes(name);
    return {
      folded,
      toggle() {
        const next = folded
          ? closed.filter((one) => one !== name)
          : [...closed, name];
        setClosed(next);
        remembered.saveList("folded", owner, next);
      },
    };
  };
}

export function MenuHeading({
  children,
  end,
  group,
}: {
  children: string;
  end?: ReactNode;
  group?: Fold;
}) {
  return (
    <SideHeading end={end}>
      <button
        type="button"
        className="fold"
        aria-expanded={!group?.folded}
        onClick={group?.toggle}
      >
        <Icon name="opens" size={12} />
        {children}
      </button>
    </SideHeading>
  );
}
