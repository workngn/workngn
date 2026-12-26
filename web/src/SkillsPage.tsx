import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { timeOf } from "./computers";
import {
  Button,
  Card,
  ChoiceField,
  EmptyState,
  Field,
  ListRow,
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

const plain = (text: string) =>
  text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

export function matchingSkills(
  skills: Skill[],
  search: string,
  recent: boolean,
) {
  const part = plain(search.trim());
  return skills
    .filter(
      (skill) =>
        !part ||
        plain(skill.name).includes(part) ||
        plain(skill.description).includes(part),
    )
    .sort(
      (a, b) =>
        (recent && Date.parse(b.changedAt) - Date.parse(a.changedAt)) ||
        a.name.localeCompare(b.name),
    );
}

function matchCount(count: number, active: number) {
  if (!count) return "No skills match.";
  if (!active)
    return count === 1
      ? "Only 1 archived skill matches."
      : `Only ${count} archived skills match.`;
  return count === 1 ? "1 skill" : `${count} skills`;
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
  const field = useRef<HTMLInputElement>(null);
  const skills = result?.ok ? result.skills : [];
  const many = skills.length >= 10;
  const matches = many ? matchingSkills(skills, search, recent) : skills;
  const archived = matches.filter((skill) => skill.archived);
  const inUse = matches.filter((skill) => !skill.archived);
  const finding = many && !!search.trim();
  const count = matches.length;
  const message = matchCount(count, inUse.length);
  const [announced, setAnnounced] = useState("");
  useEffect(() => {
    if (!many) return;
    const timer = window.setTimeout(() => setAnnounced(message), 350);
    return () => window.clearTimeout(timer);
  }, [many, message]);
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
      <title>{`Skills of ${workspace.name} – Workngn`}</title>
      <div className="skills-head">
        <h1>Skills</h1>
        {(finding || inUse.length > 0) && actions}
      </div>
      {!result && <Loading />}
      {result && !result.ok && <SkillsProblem message={result.message} />}
      {many && (
        <>
          <div className="channel-filters">
            <Field
              label="Find a skill"
              ref={field}
              type="search"
              autoComplete="off"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <ChoiceField
              label="Sort by"
              value={recent ? "recent" : "name"}
              onChange={(e) => setRecent(e.target.value === "recent")}
            >
              <option value="name">Name</option>
              <option value="recent">Last changed</option>
            </ChoiceField>
          </div>
          <div role="status" className="quiet skills-count">
            {announced === message && message}
          </div>
          {count === 0 && (
            <div>
              <Button
                onClick={() => {
                  setSearch("");
                  field.current?.focus();
                }}
              >
                Clear search
              </Button>
            </div>
          )}
        </>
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
            <Button onClick={() => setShowArchived(!showArchived)}>
              {showArchived ? "Hide archived skills" : "Show archived skills"}
            </Button>
          </div>
          {showArchived && rows(archived)}
        </>
      )}
    </div>
  );
}
