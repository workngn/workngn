import type { Computer } from "./computers";

const names = [
  { app: "Workngn", channel: undefined, program: "workbench-runner" },
  { app: "Workngn Beta", channel: "beta", program: "workbench-runner-beta" },
  {
    app: "Workngn Canary",
    channel: "canary",
    program: "workbench-runner-canary",
  },
  // The test build of a pull request. Nobody else has it, so no page offers its command.
  {
    app: "Workngn Pull Request",
    channel: "pull",
    program: "workbench-runner-pull",
  },
] as const;

/** What the runner is called on a computer, for a command that people can copy. An unknown one counts as the normal one. */
export function runnerName(
  of: { channel?: Computer["channel"] } | undefined,
): string {
  const found = names.find((one) => one.channel === of?.channel);
  return (found ?? names[0]).program;
}

/** The app that has this runner inside. Its menu has the same name. */
export function appName(
  of: { channel?: Computer["channel"] } | undefined,
): string {
  const found = names.find((one) => one.channel === of?.channel);
  return (found ?? names[0]).app;
}

/** The runner that belongs to a server's version, such as 0.1.0-beta.3, and those of the other apps that people can have. */
export function runnersFor(version: string | undefined) {
  const own =
    names.find((one) => one.channel && version?.includes(`-${one.channel}.`)) ??
    names[0];
  return {
    own: own.program,
    others: names.filter((one) => one !== own && one.channel !== "pull"),
  };
}
