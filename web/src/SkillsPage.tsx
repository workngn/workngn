import { useEffect, useState } from "react";
import { Link } from "react-router";
import { timeOf } from "./computers";
import {
  Button,
  Card,
  ChoiceField,
  EmptyState,
  FindRows,
  holdsWords,
  ListRow,
  nameInList,
  rowsToSearch,
  Scene,
} from "./design";
import type { Live } from "./live";
import { CantShow, Loading } from "./NotLoaded";
import { RowLink } from "./RowLink";
import type { SkillForms } from "./skillForms";
import type { Skill, SkillList, Skills } from "./skills";
import "./skills.css";
import { useAnswer } from "./useAnswer";
import { useReturnToRow, useSavedList } from "./useListPlace";
import type { Workspace } from "./workspaces";

export type SkillProps = {
  base: string; // the workspace's address
  workspace: Workspace;
  live: Live;
  api: Skills;
  forms: SkillForms;
};

const isProblem = (result: SkillList) => !result.ok;

/** Keeps the list of skills up to date. */
export function useSkills({ api, live }: Pick<SkillProps, "api" | "live">) {
  const [result, , reload] = useAnswer<SkillList>(api.list, isProblem);
  useEffect(
    () =>
      live.subscribe((news) => {
        if (["skills", "reload", "back"].includes(news.kind)) reload();
      }),
    [live, reload],
  );
  return { result, reload };
}

export function SkillsProblem({ message }: { message: string }) {
  return <CantShow title="The skills can't be shown" message={message} />;
}

export function matchingSkills(
  skills: Skill[],
  search: string,
  recent: boolean,
) {
  return skills
    .filter((skill) =>
      holdsWords(`${skill.name} ${skill.description}`, search.trim()),
    )
    .sort(
      (a, b) =>
        (recent && Date.parse(b.changedAt) - Date.parse(a.changedAt)) ||
        a.name.localeCompare(b.name),
    );
}

/** Shows all skills of the workspace. Everyone can write one. */
export function SkillsPage(props: SkillProps & { accountId: string }) {
  const { base, workspace } = props;
  const { result } = useSkills(props);
  const [place, keep] = useSavedList({
    accountId: props.accountId,
    workspaceId: workspace.id,
  });
  useReturnToRow(place, result?.ok === true);
  const [search, setSearch] = useState(place?.skills?.search ?? "");
  const [recent, setRecent] = useState(place?.skills?.recent ?? false);
  const [showArchived, setShowArchived] = useState(
    place?.skills?.showArchived ?? false,
  );
  const skills = result?.ok ? result.skills : [];
  const many = skills.length >= rowsToSearch;
  const matches = many ? matchingSkills(skills, search, recent) : skills;
  const archived = matches.filter((skill) => skill.archived);
  const inUse = matches.filter((skill) => !skill.archived);
  const finding = many && !!search.trim();
  const actions = (
    <div className="skills-actions">
      <Link className="w-button w-button-main" to={`${base}/skills/new`}>
        Write a skill
      </Link>
      <Link className="w-button" to={`${base}/skills/import`}>
        Import a skill
      </Link>
    </div>
  );
  const rows = (list: Skill[]) => (
    <Card>
      <ul className="skills-list">
        {list.map((skill) => (
          <li key={skill.id} data-list-row={skill.id}>
            <ListRow href={`${base}/skills/${skill.id}`} link={RowLink}>
              <span className="skills-row">
                <strong>{skill.name}</strong>
                <span>{skill.description}</span>
                <span className="skills-small quiet">
                  Version {skill.version}, by {skill.authorName},{" "}
                  {timeOf(skill.changedAt, new Date())}
                </span>
              </span>
            </ListRow>
          </li>
        ))}
      </ul>
    </Card>
  );

  return (
    <div
      className="stack"
      onClickCapture={keep({ skills: { search, recent, showArchived } })}
    >
      <title>{`Skills of ${nameInList(workspace.name)} – Workngn`}</title>
      <div className="w-page-head">
        <h1>Skills</h1>
        {(finding || inUse.length > 0) && actions}
      </div>
      {!result && <Loading />}
      {result && !result.ok && <SkillsProblem message={result.message} />}
      {many && (
        <FindRows
          label="Find a skill"
          value={search}
          onType={setSearch}
          count={matches.length}
          all={skills.length}
          words={["skill", "skills"]}
          onClear={search ? () => setSearch("") : undefined}
        >
          <ChoiceField
            label="Sort by"
            value={recent ? "recent" : "name"}
            onChange={(e) => setRecent(e.target.value === "recent")}
          >
            <option value="name">Name</option>
            <option value="recent">Last changed</option>
          </ChoiceField>
        </FindRows>
      )}
      {result?.ok && !finding && inUse.length === 0 && (
        <EmptyState
          align="left"
          title={archived.length > 0 ? "No skills in use" : "No skills yet"}
          picture={<Scene name="empty-shelf" size="small" />}
          action={actions}
        >
          A skill says once how your team does something, such as “how we write
          database changes”. An agent gets it when the agent's owner says so.
        </EmptyState>
      )}
      {inUse.length > 0 && rows(inUse)}
      {archived.length > 0 && (
        <>
          <div>
            <Button
              aria-expanded={showArchived}
              onClick={() => setShowArchived(!showArchived)}
            >
              {showArchived
                ? "Hide archived skills"
                : `Show archived skills (${archived.length})`}
            </Button>
          </div>
          {showArchived && rows(archived)}
        </>
      )}
    </div>
  );
}
