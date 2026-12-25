import { connect } from "./api/client";
import type { components } from "./api/schema.gen";
import { failure, hasTexts, limit } from "./replies";

export type Skill = components["schemas"]["Skill"];
export type SkillStep = components["schemas"]["SkillStep"];
export type SkillVersion = components["schemas"]["SkillVersion"];
export type SkillContent = components["schemas"]["SkillContent"];
export type SkillFile = components["schemas"]["SkillFile"];
export type NewSkill = components["schemas"]["NewSkill"];
export type SkillEdit = components["schemas"]["SkillEdit"];
export type GivenSkill = components["schemas"]["GivenSkill"];
export type SkillUser = components["schemas"]["SkillUser"];
type Failure = { ok: false; message: string };
export type SkillList = { ok: true; skills: Skill[] } | Failure;
export type SkillResult = { ok: true; skill: Skill } | Failure;
export type SkillHistory =
  | { ok: true; skill: Skill; versions: SkillStep[]; agents: SkillUser[] }
  | Failure;
export type VersionResult = { ok: true; version: SkillVersion } | Failure;
export type FolderOnGitHub = components["schemas"]["FolderOnGitHub"];
export type GitHubResult = { ok: true; found: FolderOnGitHub } | Failure;
export type GivenList = { ok: true; skills: GivenSkill[] } | Failure;
export type Skills = ReturnType<typeof createSkills>;

const everyone = "/api/v1/workspaces/{workspaceId}/skills";
const one = `${everyone}/{skillId}` as const;
const ofAgent = "/api/v1/workspaces/{workspaceId}/agents/{agentId}/skills";
const given = `${ofAgent}/{skillId}` as const;
const versions = `${one}/versions` as const;

/** Everything the page can ask about the skills of one workspace. Nothing here throws. */
export function createSkills(
  baseUrl: string,
  workspaceId: string,
  accountId: string,
  onSignedOut: () => void,
  fetchFn: typeof fetch = fetch,
) {
  const client = connect(baseUrl, accountId, onSignedOut, fetchFn);
  const here = () => ({ params: { path: { workspaceId } }, ...limit() });
  const at = (skillId: string) => ({
    params: { path: { workspaceId, skillId } },
    ...limit(),
  });
  const about = (skillId: string, number: number) => ({
    params: { path: { workspaceId, skillId, number: String(number) } },
    ...limit(),
  });

  /** Every change is answered with the skill as it is now. */
  async function changed(
    reply: Promise<{ data?: unknown; error?: unknown }>,
  ): Promise<SkillResult> {
    try {
      const { data, error } = await reply;
      return isSkill(data) ? { ok: true, skill: data } : failure(error);
    } catch {
      return failure();
    }
  }

  const having = (agentId: string, skillId: string) => ({
    params: { path: { workspaceId, agentId, skillId } },
    ...limit(),
  });

  /** Each is answered with all skills that the agent has now. */
  async function agentsSkills(
    reply: Promise<{ data?: { skills?: unknown }; error?: unknown }>,
  ): Promise<GivenList> {
    try {
      const { data, error } = await reply;
      const skills = data?.skills;
      if (Array.isArray(skills) && skills.every(isGiven))
        return { ok: true, skills };
      return failure(error);
    } catch {
      return failure();
    }
  }

  return {
    async list(): Promise<SkillList> {
      try {
        const { data, error } = await client.GET(everyone, here());
        const skills: unknown = data?.skills;
        if (Array.isArray(skills) && skills.every(isSkill))
          return { ok: true, skills };
        return failure(error);
      } catch {
        return failure();
      }
    },
    async history(skillId: string): Promise<SkillHistory> {
      try {
        const { data, error } = await client.GET(one, at(skillId));
        if (
          isSkill(data?.skill) &&
          Array.isArray(data?.versions) &&
          data.versions.every(isStep) &&
          Array.isArray(data.agents) &&
          data.agents.every((one) =>
            hasTexts(one, ["agentId", "agentName", "ownerName"]),
          )
        )
          return { ok: true, ...data };
        return failure(error);
      } catch {
        return failure();
      }
    },
    async version(skillId: string, number: number): Promise<VersionResult> {
      try {
        const { data, error } = await client.GET(
          `${versions}/{number}`,
          about(skillId, number),
        );
        return isVersion(data) ? { ok: true, version: data } : failure(error);
      } catch {
        return failure();
      }
    },
    /** The server reads a folder of a public project. It saves nothing. */
    async fromGitHub(address: string): Promise<GitHubResult> {
      try {
        const { data, error } = await client.POST(
          "/api/v1/workspaces/{workspaceId}/skill-imports",
          {
            body: { address },
            params: { path: { workspaceId } },
            signal: AbortSignal.timeout(30_000), // the server itself gives up after 20 seconds
          },
        );
        return isFolder(data) ? { ok: true, found: data } : failure(error);
      } catch {
        return failure();
      }
    },
    create: (body: NewSkill) =>
      changed(client.POST(everyone, { body, ...here() })),
    edit: (skillId: string, body: SkillEdit) =>
      changed(client.POST(versions, { body, ...at(skillId) })),
    /** Makes a new version with the content of an earlier one. */
    restoreVersion: (skillId: string, number: number, from: number) =>
      changed(
        client.POST(`${versions}/{number}/restore`, {
          body: { from },
          ...about(skillId, number),
        }),
      ),
    archive: (skillId: string) =>
      changed(client.PUT(`${one}/archive`, at(skillId))),
    unarchive: (skillId: string) =>
      changed(client.DELETE(`${one}/archive`, at(skillId))),
    ofAgent: (agentId: string) =>
      agentsSkills(
        client.GET(ofAgent, {
          params: { path: { workspaceId, agentId } },
          ...limit(),
        }),
      ),
    /** Also accepts another version of a skill that the agent has. */
    give: (agentId: string, skillId: string, version: number) =>
      agentsSkills(
        client.PUT(given, { body: { version }, ...having(agentId, skillId) }),
      ),
    take: (agentId: string, skillId: string) =>
      agentsSkills(client.DELETE(given, having(agentId, skillId))),
  };
}

function isFolder(value: unknown): value is FolderOnGitHub {
  const { files, leftOut } = (value ?? {}) as Partial<FolderOnGitHub>;
  return (
    hasTexts(value, ["folder", "source"]) &&
    Array.isArray(files) &&
    files.every((file) => hasTexts(file, ["path", "text"])) &&
    Array.isArray(leftOut) &&
    leftOut.every((file) => hasTexts(file, ["path", "why"]))
  );
}

/** What is different in a newer version, in words such as "instructions" and "a.sh (new)". */
export function changedParts(old: SkillContent, now: SkillContent): string[] {
  const parts: string[] = [];
  if (old.description !== now.description) parts.push("when to use it");
  if (old.instructions !== now.instructions) parts.push("instructions");
  const before = new Map(old.files.map((file) => [file.path, file.text]));
  for (const { path, text } of now.files) {
    const was = before.get(path);
    if (was === undefined) parts.push(`${path} (new)`);
    else if (was !== text) parts.push(path);
    before.delete(path);
  }
  return [...parts, ...[...before.keys()].map((path) => `${path} (removed)`)];
}

function isGiven(value: unknown): value is GivenSkill {
  const { skill, accepted } = (value ?? {}) as Partial<GivenSkill>;
  return isSkill(skill) && typeof accepted === "number";
}

function isSkill(value: unknown): value is Skill {
  return (
    hasTexts(value, ["id", "name", "description", "authorName", "changedAt"]) &&
    typeof (value as Skill).version === "number" &&
    typeof (value as Skill).archived === "boolean"
  );
}

function isStep(value: unknown): value is SkillStep {
  return (
    hasTexts(value, ["authorName", "createdAt"]) &&
    typeof (value as SkillStep).number === "number"
  );
}

function isVersion(value: unknown): value is SkillVersion {
  const { step, content } = (value ?? {}) as Partial<SkillVersion>;
  return (
    isStep(step) &&
    hasTexts(content, ["description", "instructions"]) &&
    Array.isArray(content?.files) &&
    content.files.every((file) => hasTexts(file, ["path", "text"]))
  );
}
