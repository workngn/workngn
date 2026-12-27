import {
  type CodingTool,
  type Computer,
  type Folder,
  toolNames,
} from "./computers";
import type { StepState } from "./design";
import type { Project } from "./projects";
import {
  keyLine,
  notConnected,
  programLines,
  type ReadinessLine,
  toolOn,
} from "./readiness";
import { appName, runnerName } from "./runnerName";

export type StepBefore = {
  kind: "computer" | "online" | "programs" | "folder" | "key";
  name: string;
  state: StepState;
  /** What to do. Only the next step says it. */
  lines: ReadinessLine[];
  /** Where on our own pages it's done, if it isn't done on the computer. */
  page?: "agent" | "computers" | "projects";
};

/**
 * How to approve a folder on the computer, with a real project of this person: the first one that
 * has no folder there yet. Empty if every project has one. "projects" are those that people can work on, or undefined until we know.
 * Inside the desktop app, nobody needs a terminal, and the app doesn't install the command either.
 */
export function folderLines(
  projects: Project[] | undefined,
  folders: Folder[],
  on: Pick<Computer, "channel"> | undefined,
  inApp: boolean,
): ReadinessLine[] {
  if (!projects) return [{ text: "You approve it on the computer itself." }];
  const has = new Set(folders.map((one) => !one.removed && one.projectId));
  const open = projects.filter((one) => !has.has(one.id));
  const [project] = open;
  if (projects.length === 0) return [{ text: "Create a project first." }];
  if (!project) return [];
  const app = appName(on);
  const lines: ReadinessLine[] = [
    {
      text: `In the ${app} app on the computer, open the menu “${app}” and choose “This Computer…”, then “Folders for agents”. Choose the top folder of ${project.name}'s main Git copy there.`,
    },
  ];
  if (inApp) return lines;
  lines.push({
    text: "Without the app, open a terminal in that folder and run this command:",
    command: `${runnerName(on)} allow ${project.prefix} .`,
  });
  if (open.length > 1)
    lines.push({
      text: "For another project, use its prefix in the top folder of its main Git copy.",
    });
  return lines;
}

/**
 * What an agent still needs before it can work, in the order in which someone does it. Empty if
 * nothing is missing. "computer" is the agent's own, or undefined if it isn't connected any more.
 */
export function beforeWork(
  computer: Computer | undefined,
  folders: Folder[],
  projects: Project[] | undefined,
  tool: CodingTool = "claude",
  inApp = false,
): StepBefore[] {
  const runner = runnerName(computer);
  const connected = computer && computer.status !== "disconnected";
  const tools = connected ? computer.tools : undefined;
  const coding = toolOn(tools, tool);
  // If it's there and this version can't use it yet, there's nothing that the person could do.
  const programs = programLines(
    tools,
    tool === "claude" && coding?.state === "found",
    tool,
    runner,
  );
  const onlyConnect =
    programs.length === 1 &&
    coding?.state === "ready" &&
    notConnected(tools, tool) &&
    tools?.git === "ready";
  const key = keyLine(coding?.key, runner);
  const steps: (Omit<StepBefore, "state"> & { done: boolean })[] = [
    {
      kind: "computer",
      name: "Connect a computer",
      done: Boolean(connected),
      lines: [{ text: "This agent's computer was disconnected." }],
      page: "agent",
    },
    {
      kind: "online",
      name: "Bring the computer online",
      done: computer?.status === "online",
      lines: [
        {
          text: "Open the Workngn app there, or type this on it:",
          command: `${runner} run`,
        },
      ],
    },
    {
      kind: "programs",
      name: `${onlyConnect ? "Connect" : "Install Git and"} ${toolNames[tool]}`,
      done: Boolean(connected) && programs.length === 0,
      lines: programs,
      page: "computers",
    },
    {
      kind: "folder",
      name: "Approve a folder for a project",
      done: Boolean(connected) && folders.some((folder) => !folder.removed),
      lines: folderLines(projects, folders, computer, inApp),
      page: projects?.length === 0 ? "projects" : undefined,
    },
  ];
  // Some runners can't keep a key. Then there's nothing that the person could do.
  if (key || coding?.key === "there") {
    steps.push({
      kind: "key",
      name: `Save a key for ${toolNames[tool]}`,
      done: !key,
      lines: key ? [key] : [],
      page: "computers",
    });
  }
  const next = steps.findIndex((step) => !step.done);
  if (next < 0) return [];
  return steps.map(({ done, lines, page, ...step }, index) => {
    if (index === next) return { ...step, state: "next", lines, page };
    return { ...step, state: done ? "done" : "later", lines: [] };
  });
}
