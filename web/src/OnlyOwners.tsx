import { useEffect } from "react";
import { Link } from "react-router";
import type { Live } from "./live";
import { askOwner, type MemberList, type Members } from "./members";
import { useAnswer } from "./useAnswer";
import type { Workspace } from "./workspaces";

const isProblem = (result: MemberList) => !result.ok;

/** Tells a member why there is nothing to change here, and whom to ask. "can" is such as "rename it". */
export function OnlyOwners(props: {
  workspace: Workspace;
  members: Members;
  live: Live;
  can: string;
}) {
  const { workspace, members, live, can } = props;
  const [result, , reload] = useAnswer<MemberList>(members.list, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["members", "reload"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  return (
    <p>
      Only owners of {workspace.name} can {can}.{" "}
      {result?.ok && askOwner(result.members)}{" "}
      <Link to={`/w/${workspace.id}/members`}>See all members</Link>
    </p>
  );
}
